package gb28181

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo/sip"
	"github.com/pion/rtp"
)

type CascadeChannel struct {
	DeviceID  string `json:"device_id"`
	ChannelID string `json:"channel_id"`
}

type CascadeConfig struct {
	TLSCAPEM        string           `json:"tls_ca_pem,omitempty"`
	TLSServerName   string           `json:"tls_server_name,omitempty"`
	TLSInsecure     bool             `json:"tls_insecure,omitempty"`
	UpperHost       string           `json:"upper_host"`
	UpperPort       int              `json:"upper_port"`
	UpperPlatformID string           `json:"upper_platform_id"`
	SIPTransport    string           `json:"sip_transport,omitempty"`
	Username        string           `json:"username,omitempty"`
	Password        string           `json:"password,omitempty"`
	Channels        []CascadeChannel `json:"channels"`
}

type CascadeStatus struct {
	Started         time.Time `json:"started,omitzero"`
	Active          bool      `json:"active"`
	Registered      bool      `json:"registered"`
	State           string    `json:"state"`
	Upper           string    `json:"upper,omitempty"`
	UpperPlatformID string    `json:"upper_platform_id,omitempty"`
	Channels        int       `json:"channels"`
	RelayedRTP      uint64    `json:"relayed_rtp"`
	Events          uint64    `json:"events"`
	Error           string    `json:"error,omitempty"`
}

type cascadeLink struct {
	upperID  string
	lower    *PlatformManager
	uplink   Manager
	channels map[string]CascadeChannel
	started  time.Time
	events   atomic.Uint64
}

func (m *PlatformManager) StartCascade(cfg CascadeConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	p := m.run
	if p == nil || p.ctx.Err() != nil || m.cascade != nil {
		return ErrActive
	}
	cfg.UpperHost = strings.TrimSpace(cfg.UpperHost)
	cfg.UpperPlatformID = strings.TrimSpace(cfg.UpperPlatformID)
	if len(cfg.Channels) < 1 || len(cfg.Channels) > maxChannelsPerDevice {
		return fmt.Errorf("%w，级联需要 1–%d 个下级通道", ErrPlatformConfig, maxChannelsPerDevice)
	}
	channels := make([]string, len(cfg.Channels))
	mapped := make(map[string]CascadeChannel, len(cfg.Channels))
	for i, channel := range cfg.Channels {
		channel.DeviceID, channel.ChannelID = strings.TrimSpace(channel.DeviceID), strings.TrimSpace(channel.ChannelID)
		if p.devices[channel.DeviceID] == nil || !digits20.MatchString(channel.ChannelID) || mapped[channel.ChannelID].ChannelID != "" {
			return fmt.Errorf("%w，级联通道必须属于已配置的下级设备且编号不重复", ErrPlatformConfig)
		}
		channels[i], mapped[channel.ChannelID] = channel.ChannelID, channel
	}
	deviceConfig := Config{
		TLSCAPEM: cfg.TLSCAPEM, TLSServerName: cfg.TLSServerName, TLSInsecure: cfg.TLSInsecure,
		PlatformHost: cfg.UpperHost, PlatformPort: cfg.UpperPort, PlatformID: cfg.UpperPlatformID,
		DeviceID: p.cfg.PlatformID, ChannelID: channels[0], Username: cfg.Username, Password: cfg.Password,
		LocalIP: p.cfg.IP, SIPTransport: cfg.SIPTransport,
	}
	if err := deviceConfig.validate(); err != nil {
		return fmt.Errorf("%w：%v", ErrPlatformConfig, err)
	}
	if deviceConfig.Username == "" {
		deviceConfig.Username = deviceConfig.DeviceID
	}
	link := &cascadeLink{lower: m, upperID: cfg.UpperPlatformID, channels: mapped, started: time.Now()}
	if err := link.uplink.available(); err != nil {
		return err
	}
	link.uplink.start([]deviceSpec{{config: deviceConfig, channels: channels}}, nil, link)
	m.cascade = link
	p.mu.Lock()
	for _, device := range p.devices {
		device.cascade = link
	}
	p.mu.Unlock()
	return nil
}

func (m *PlatformManager) StopCascade() {
	m.mu.Lock()
	link := m.cascade
	m.cascade = nil
	m.mu.Unlock()
	if link != nil {
		link.close()
	}
}

func (c *cascadeLink) close() {
	c.uplink.Close()
}

func (c *cascadeLink) status() CascadeStatus {
	status := c.uplink.Status()
	return CascadeStatus{Started: c.started, Active: status.Active, Registered: status.State == "registered",
		State: status.State, Upper: status.Platform, UpperPlatformID: c.upperID,
		Channels: len(c.channels), RelayedRTP: status.RTPPackets, Events: c.events.Load(), Error: status.Error}
}

func (c *cascadeLink) forwardEvent(event DeviceEvent) {
	c.events.Add(1)
	_, _ = c.uplink.PublishEvent(DeviceEventInput{DeviceID: c.uplink.Status().DeviceID, ChannelID: event.ChannelID,
		Kind: event.Kind, Description: event.Description, Longitude: event.Longitude, Latitude: event.Latitude, Speed: event.Speed})
}

func (c *cascadeLink) subscribe(channel, event string) error {
	mapped := c.channels[channel]
	if mapped.ChannelID == "" {
		return ErrChannelNotFound
	}
	_, err := c.lower.Subscribe(mapped.DeviceID, channel, strings.ToLower(event))
	return err
}

func (d *device) streamCascade(session *mediaSession, conn net.Conn) error {
	relay := make(chan []byte, 256)
	mapped := d.cascade.channels[session.channelID]
	err := d.cascade.lower.Preview(PreviewConfig{DeviceID: mapped.DeviceID, ChannelID: session.channelID,
		MediaTransport: session.offer.transport, sessionContext: session.ctx, relay: relay})
	if err != nil {
		return fmt.Errorf("下级点播失败：%w", err)
	}
	sequence := uint16(rand.Uint32())
	var framed [2]byte
	for raw := range relay {
		var packet rtp.Packet
		if packet.Unmarshal(raw) != nil {
			continue
		}
		raw[1] = raw[1]&0x80 | session.offer.payload
		binary.BigEndian.PutUint16(raw[2:4], sequence)
		binary.BigEndian.PutUint32(raw[8:12], session.offer.ssrc)
		sequence++
		if session.offer.transport != mediaUDP {
			binary.BigEndian.PutUint16(framed[:], uint16(len(raw)))
			raw = append(framed[:], raw...)
		}
		if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
			return err
		}
		if _, err := conn.Write(raw); err != nil {
			if session.ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("级联 RTP 发送失败：%w", err)
		}
		if session.rtcp != nil {
			session.rtcp.rtpTime.Store(packet.Timestamp)
			session.rtcp.sent(1, len(packet.Payload))
		}
		d.mu.Lock()
		if d.media[session.channelID] == session {
			session.status.RTPPackets++
			session.status.MediaState = "streaming"
			if session.rtcp != nil {
				status := session.rtcp.snapshot()
				session.status.RTCP, session.evidence.RTCP = &status, &status
			}
		}
		d.mu.Unlock()
	}
	if session.ctx.Err() != nil {
		return nil
	}
	return errors.New("下级点播已结束")
}

type CatalogItem struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name,omitempty"`
	ParentID string `json:"parent_id,omitempty"`
	Status   string `json:"status"`
}

func (p *platform) rememberCatalog(body []byte) {
	var message struct {
		XMLName xml.Name
		Command string        `xml:"CmdType"`
		Items   []CatalogItem `xml:"DeviceList>Item"`
	}
	if xml.Unmarshal(body, &message) != nil || message.Command != "Catalog" ||
		(message.XMLName.Local != "Response" && message.XMLName.Local != "Notify") {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, item := range message.Items {
		index := slices.IndexFunc(p.catalogItems, func(existing CatalogItem) bool { return existing.DeviceID == item.DeviceID })
		if index < 0 {
			p.catalogItems = append(p.catalogItems, item)
		} else {
			p.catalogItems[index] = item
		}
	}
	slices.SortFunc(p.catalogItems, func(a, b CatalogItem) int { return strings.Compare(a.DeviceID, b.DeviceID) })
}

func (m *PlatformManager) QueryCatalog(deviceID string) (PlatformStatus, error) {
	m.mu.Lock()
	p := m.run
	m.mu.Unlock()
	if p == nil {
		return PlatformStatus{}, ErrPlatformPeer
	}
	p = p.device(deviceID)
	if p == nil {
		return PlatformStatus{}, fmt.Errorf("%w，未配置该设备编号", ErrPlatformConfig)
	}
	p.mu.Lock()
	if p.ctx.Err() != nil || !time.Now().Before(p.expires) || p.catalog != nil {
		p.mu.Unlock()
		return PlatformStatus{}, ErrPlatformPeer
	}
	peer := p.peer
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(p.ctx, 4*time.Second)
	defer cancel()
	query := &recoveryCatalog{sn: uint32(time.Now().UnixMilli() % 99999999), done: make(chan struct{}, 1)}
	p.mu.Lock()
	p.catalog = query
	p.mu.Unlock()
	defer func() { p.mu.Lock(); p.catalog = nil; p.mu.Unlock() }()
	remote := sip.Uri{Scheme: "sip", User: p.cfg.DeviceID, Host: peer.Addr().String(), Port: int(peer.Port())}
	req := sip.NewRequest(sip.MESSAGE, remote)
	req.SetTransport(strings.ToUpper(p.cfg.SIPTransport))
	req.SetDestination(peer.String())
	from := &sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: p.cfg.PlatformID, Host: p.cfg.PlatformID[:10]}}
	from.Params.Add("tag", sip.GenerateTagN(16))
	req.AppendHeader(from)
	req.AppendHeader(sip.NewHeader("Content-Type", manscdp))
	req.SetBody(fmt.Appendf(nil, "%s<Query><CmdType>Catalog</CmdType><SN>%d</SN><DeviceID>%s</DeviceID></Query>", xml.Header, query.sn, p.cfg.DeviceID))
	response, err := p.client.Do(ctx, req)
	if err != nil || response == nil || !response.IsSuccess() {
		return PlatformStatus{}, errors.New("Catalog 请求未获成功应答")
	}
	select {
	case <-ctx.Done():
		return PlatformStatus{}, errors.New("未收到匹配的 Catalog 应答")
	case <-query.done:
		return m.Status(), nil
	}
}
