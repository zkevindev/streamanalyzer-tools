package gb28181

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type PTZStatus struct {
	Pan      float64 `json:"pan"`
	Tilt     float64 `json:"tilt"`
	Zoom     float64 `json:"zoom"`
	Presets  []int   `json:"presets,omitempty"`
	Commands uint64  `json:"commands"`
	Moving   string  `json:"moving,omitempty"`
}

type ptzPosition struct {
	pan, tilt, zoom float64
}

type ptzState struct {
	mu       sync.Mutex
	position ptzPosition
	presets  map[uint16]ptzPosition
	commands uint64
	moving   string
}

func clampPTZ(value float64) float64 {
	return min(1, max(-1, value))
}

func (p *ptzState) snapshot() PTZStatus {
	p.mu.Lock()
	defer p.mu.Unlock()
	result := PTZStatus{Pan: p.position.pan, Tilt: p.position.tilt, Zoom: p.position.zoom, Commands: p.commands, Moving: p.moving}
	for id := range p.presets {
		result.Presets = append(result.Presets, int(id))
	}
	slices.Sort(result.Presets)
	return result
}

func (p *ptzState) applyCommand(action string, speed int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if speed == 0 {
		speed = 64
	}
	if speed < 1 || speed > 255 {
		return errors.New("云台速度应为 1–255")
	}
	amount := float64(speed) / 255
	p.commands++
	p.moving = action
	switch action {
	case "left":
		p.position.pan = clampPTZ(p.position.pan - amount)
	case "right":
		p.position.pan = clampPTZ(p.position.pan + amount)
	case "up":
		p.position.tilt = clampPTZ(p.position.tilt + amount)
	case "down":
		p.position.tilt = clampPTZ(p.position.tilt - amount)
	case "zoom_in":
		p.position.zoom = clampPTZ(p.position.zoom + amount)
	case "zoom_out":
		p.position.zoom = clampPTZ(p.position.zoom - amount)
	case "stop":
		p.moving = ""
	default:
		return errors.New("未知云台动作")
	}
	return nil
}

func (p *ptzState) preset(action string, id int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id < 1 || id > 255 {
		return errors.New("预置位应为 1–255")
	}
	if p.presets == nil {
		p.presets = make(map[uint16]ptzPosition)
	}
	p.commands++
	switch action {
	case "set":
		if len(p.presets) >= 16 && p.presets[uint16(id)] == (ptzPosition{}) {
			return errors.New("预置位最多保存 16 个")
		}
		p.presets[uint16(id)] = p.position
	case "goto":
		position, ok := p.presets[uint16(id)]
		if !ok {
			return errors.New("预置位不存在")
		}
		p.position = position
	case "delete":
		delete(p.presets, uint16(id))
	default:
		return errors.New("未知预置位操作")
	}
	return nil
}

func ptzCommand(action string, speed int) (string, error) {
	if speed == 0 {
		speed = 64
	}
	if speed < 1 || speed > 255 {
		return "", errors.New("云台速度应为 1–255")
	}
	commands := map[string]byte{"left": 0x02, "right": 0x01, "up": 0x08, "down": 0x04, "zoom_in": 0x10, "zoom_out": 0x20, "stop": 0}
	command, ok := commands[action]
	if !ok {
		return "", errors.New("未知云台动作")
	}
	packet := []byte{0xa5, 0x01, command, byte(speed), byte(speed), byte(speed), 0}
	for _, value := range packet[:6] {
		packet[6] += value
	}
	return strings.ToUpper(hex.EncodeToString(packet)), nil
}

func (p *ptzState) applyHex(raw string) error {
	packet, err := hex.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(packet) != 7 {
		return errors.New("PTZCmd 应为 7 字节十六进制命令")
	}
	checksum := byte(0)
	for _, value := range packet[:6] {
		checksum += value
	}
	if checksum != packet[6] {
		return errors.New("PTZCmd 校验和无效")
	}
	bits := packet[2]
	speed := int(packet[3])
	if speed == 0 {
		speed = 64
	}
	actions := []struct {
		bit    byte
		action string
	}{{0x02, "left"}, {0x01, "right"}, {0x04, "down"}, {0x08, "up"}, {0x10, "zoom_in"}, {0x20, "zoom_out"}}
	for _, item := range actions {
		if bits&item.bit != 0 {
			return p.applyCommand(item.action, speed)
		}
	}
	return p.applyCommand("stop", speed)
}

type PTZControl struct {
	DeviceID  string `json:"device_id"`
	ChannelID string `json:"channel_id"`
	Action    string `json:"action"`
	Speed     int    `json:"speed,omitempty"`
	Preset    int    `json:"preset,omitempty"`
}

func (m *Manager) ControlPTZ(control PTZControl) (Status, error) {
	fleet := m.currentFleet()
	if fleet != nil {
		for _, d := range fleet.devices {
			if d.cfg.DeviceID != control.DeviceID || !d.hasChannel(control.ChannelID) {
				continue
			}
			var err error
			if control.Preset > 0 {
				err = d.ptz.preset(control.Action, control.Preset)
			} else {
				var command string
				command, err = ptzCommand(control.Action, control.Speed)
				if err == nil {
					err = d.ptz.applyHex(command)
				}
			}
			if err != nil {
				return Status{}, err
			}
			d.log("system", "云台控制 "+control.Action+" "+control.ChannelID, "")
			status, _ := m.StatusFor(control.DeviceID, control.ChannelID)
			return status, nil
		}
	}
	return Status{}, ErrChannelNotFound
}

func (p *ptzState) applyPreset(raw string) error {
	if value, err := strconv.ParseUint(strings.TrimSpace(raw), 0, 32); err == nil {
		command, id := value>>16, int(value&0xffff)
		switch command {
		case 1:
			return p.preset("set", id)
		case 2:
			return p.preset("goto", id)
		case 3:
			return p.preset("delete", id)
		}
	}
	parts := strings.Split(strings.ToLower(strings.TrimSpace(raw)), ":")
	if len(parts) == 2 {
		id, err := strconv.Atoi(parts[1])
		if err == nil {
			return p.preset(parts[0], id)
		}
	}
	return fmt.Errorf("预置位命令无效")
}
