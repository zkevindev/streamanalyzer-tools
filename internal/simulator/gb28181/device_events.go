package gb28181

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"

	"streamanalyzer/internal/simulator/mediafile"
	"streamanalyzer/internal/simulator/testpattern"

	"github.com/emiago/sipgo/sip"
)

type DeviceEvent struct {
	ID          uint64    `json:"id"`
	Time        time.Time `json:"time"`
	Kind        string    `json:"kind"`
	ChannelID   string    `json:"channel_id"`
	Description string    `json:"description,omitempty"`
	Longitude   float64   `json:"longitude,omitempty"`
	Latitude    float64   `json:"latitude,omitempty"`
	Speed       float64   `json:"speed,omitempty"`
}

type DeviceEventInput struct {
	DeviceID    string  `json:"device_id"`
	ChannelID   string  `json:"channel_id"`
	Kind        string  `json:"kind"`
	Description string  `json:"description,omitempty"`
	Longitude   float64 `json:"longitude,omitempty"`
	Latitude    float64 `json:"latitude,omitempty"`
	Speed       float64 `json:"speed,omitempty"`
}

func (d *device) publishEvent(input DeviceEventInput) (DeviceEvent, error) {
	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if kind != "alarm" && kind != "position" {
		return DeviceEvent{}, errors.New("事件类型应为 alarm 或 position")
	}
	if kind == "position" && (math.IsNaN(input.Longitude) || math.IsNaN(input.Latitude) || math.IsNaN(input.Speed) || math.Abs(input.Longitude) > 180 || math.Abs(input.Latitude) > 90 || input.Speed < 0) {
		return DeviceEvent{}, errors.New("位置经纬度或速度无效")
	}
	if len(input.Description) > 512 || strings.ContainsAny(input.Description, "\x00\r\n") {
		return DeviceEvent{}, errors.New("告警描述格式无效")
	}
	d.mu.Lock()
	if !d.hasChannel(input.ChannelID) {
		d.mu.Unlock()
		return DeviceEvent{}, ErrChannelNotFound
	}
	event := DeviceEvent{ID: eventID.Add(1), Time: time.Now(), Kind: kind, ChannelID: input.ChannelID, Description: input.Description, Longitude: input.Longitude, Latitude: input.Latitude, Speed: input.Speed}
	d.status.DeviceEvents = append(d.status.DeviceEvents, event)
	if len(d.status.DeviceEvents) > 50 {
		d.status.DeviceEvents = d.status.DeviceEvents[len(d.status.DeviceEvents)-50:]
	}
	if d.flow != nil {
		for _, sub := range d.flow.catalog {
			if !strings.EqualFold(strings.Split(sub.event, ";")[0], kind) || !sub.includes(d.cfg.DeviceID, event.ChannelID) {
				continue
			}
			body := d.deviceEventXML(event)
			request := d.catalogNotify(d.flow, sub, "active", body)
			if len(d.flow.catalogJobs) >= cap(d.flow.catalogJobs) {
				d.mu.Unlock()
				return event, ErrCatalogBusy
			}
			d.flow.catalogJobs <- catalogJob{requests: []*sip.Request{request}}
		}
	}
	d.mu.Unlock()
	d.log("system", "设备事件 "+kind+" "+event.ChannelID, "")
	return event, nil
}

func (d *device) deviceEventXML(event DeviceEvent) []byte {
	switch event.Kind {
	case "alarm":
		return fmt.Appendf(nil, `%s<Notify><CmdType>Alarm</CmdType><SN>%d</SN><DeviceID>%s</DeviceID><AlarmPriority>1</AlarmPriority><AlarmMethod>5</AlarmMethod><AlarmTime>%s</AlarmTime><AlarmDescription>%s</AlarmDescription></Notify>`,
			xml.Header, event.ID, event.ChannelID, event.Time.Format(time.RFC3339), xmlText(event.Description))
	default:
		return fmt.Appendf(nil, `%s<Notify><CmdType>MobilePosition</CmdType><SN>%d</SN><DeviceID>%s</DeviceID><Time>%s</Time><Longitude>%.7f</Longitude><Latitude>%.7f</Latitude><Speed>%.2f</Speed></Notify>`,
			xml.Header, event.ID, event.ChannelID, event.Time.Format(time.RFC3339), event.Longitude, event.Latitude, event.Speed)
	}
}

func (d *device) latestEventXML(kind string) []byte {
	for i := len(d.status.DeviceEvents) - 1; i >= 0; i-- {
		if d.status.DeviceEvents[i].Kind == strings.ToLower(kind) {
			return d.deviceEventXML(d.status.DeviceEvents[i])
		}
	}
	return nil
}

func parseDeviceEvent(body []byte) (DeviceEvent, bool) {
	var notify struct {
		XMLName     xml.Name
		Command     string  `xml:"CmdType"`
		ChannelID   string  `xml:"DeviceID"`
		Description string  `xml:"AlarmDescription"`
		At          string  `xml:"AlarmTime"`
		Time        string  `xml:"Time"`
		Longitude   float64 `xml:"Longitude"`
		Latitude    float64 `xml:"Latitude"`
		Speed       float64 `xml:"Speed"`
	}
	if xml.Unmarshal(body, &notify) != nil || notify.XMLName.Local != "Notify" {
		return DeviceEvent{}, false
	}
	kind := ""
	switch notify.Command {
	case "Alarm":
		kind = "alarm"
	case "MobilePosition":
		kind = "position"
	default:
		return DeviceEvent{}, false
	}
	at := notify.At
	if at == "" {
		at = notify.Time
	}
	timestamp, _ := time.Parse(time.RFC3339, at)
	return DeviceEvent{Time: timestamp, Kind: kind, ChannelID: notify.ChannelID, Description: notify.Description, Longitude: notify.Longitude, Latitude: notify.Latitude, Speed: notify.Speed}, true
}

func (m *Manager) PublishEvent(input DeviceEventInput) (Status, error) {
	if fleet := m.currentFleet(); fleet != nil {
		for _, d := range fleet.devices {
			if d.cfg.DeviceID == input.DeviceID {
				if _, err := d.publishEvent(input); err != nil {
					return Status{}, err
				}
				status, _ := m.StatusFor(input.DeviceID, input.ChannelID)
				return status, nil
			}
		}
	}
	return Status{}, ErrChannelNotFound
}

func (m *Manager) Snapshot(parent context.Context, deviceID, channelID string) ([]byte, error) {
	if fleet := m.currentFleet(); fleet != nil {
		for _, d := range fleet.devices {
			if d.cfg.DeviceID != deviceID || !d.hasChannel(channelID) {
				continue
			}
			ffmpeg, err := mediafile.FindTool("ffmpeg", "")
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(parent, 8*time.Second)
			defer cancel()
			args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-frames:v", "1", "-f", "image2pipe", "-c:v", "mjpeg"}
			var input []byte
			if d.file == nil {
				input = testpattern.AccessUnit(0)
				args = append([]string{"-f", "h264", "-i", "pipe:0"}, args...)
			} else {
				if d.file.live {
					args = append([]string{"-protocol_whitelist", "tcp,udp,rtp,rtsp,rtmp,rtmps,srt,tls,http,https"}, args...)
				} else {
					args = append([]string{"-protocol_whitelist", "file"}, args...)
				}
				args = append([]string{"-i", d.file.path}, args...)
			}
			args = append(args, "pipe:1")
			command := exec.CommandContext(ctx, ffmpeg, args...)
			command.Stdin = bytes.NewReader(input)
			output, err := command.Output()
			if err != nil {
				return nil, errors.New("无法生成 JPEG 抓拍")
			}
			d.mu.Lock()
			d.status.Snapshots++
			d.status.LastSnapshot = time.Now()
			d.mu.Unlock()
			return output, nil
		}
	}
	return nil, ErrChannelNotFound
}

func xmlText(value string) string {
	var output strings.Builder
	_ = xml.EscapeText(&output, []byte(value))
	return output.String()
}
