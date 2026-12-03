package gb28181

import (
	"context"
	"crypto/subtle"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	"github.com/emiago/sipgo/sip"
	"github.com/icholy/digest"
)

var (
	ErrPlatformConfig = errors.New("平台配置无效")
	ErrPlatformPeer   = errors.New("设备尚未注册或注册已过期")
)

type PlatformConfig struct {
	TLSCertificatePEM string   `json:"tls_certificate_pem,omitempty"`
	TLSKeyPEM         string   `json:"tls_key_pem,omitempty"`
	AllowNATRebind    bool     `json:"allow_nat_rebind,omitempty"`
	AuthUsername      string   `json:"auth_username,omitempty"`
	AuthPassword      string   `json:"auth_password,omitempty"`
	ChallengeDelayMS  int      `json:"challenge_delay_ms,omitempty"`
	DropRegister      int      `json:"drop_register,omitempty"`
	DeviceIDs         []string `json:"device_ids,omitempty"`
	SIPTransport      string   `json:"sip_transport,omitempty"`
	IP                string   `json:"ip"`
	Port              int      `json:"port"`
	PlatformID        string   `json:"platform_id"`
	DeviceID          string   `json:"device_id"`
}

type PreviewConfig struct {
	relay                chan []byte
	sessionContext       context.Context
	DownloadOffset       float64 `json:"download_offset,omitempty"`
	Download             bool    `json:"download,omitempty"`
	RecordType           string  `json:"record_type,omitempty"`
	CompatibilityProfile string  `json:"compatibility_profile,omitempty"`
	RequestPLI           bool    `json:"request_pli,omitempty"`
	DeviceID             string  `json:"device_id,omitempty"`
	watchMedia           bool
	Recording            *PlaybackRange `json:"recording,omitempty"`
	Recovery             string         `json:"recovery,omitempty"`
	MediaTransport       mediaTransport `json:"media_transport,omitempty"`
	SkipConnect          bool           `json:"skip_connect,omitempty"`
	ChannelID            string         `json:"channel_id"`
	WindowMS             int            `json:"window_ms"`
	SkipACK              bool           `json:"skip_ack"`
}

type PlatformMedia struct {
	Packets      int `json:"packets"`
	PSUnits      int `json:"ps_units"`
	PartialUnits int `json:"partial_units"`
	VideoUnits   int `json:"video_units"`
	Keyframes    int `json:"keyframes"`
}

type DownloadStatus struct {
	Bytes         uint64  `json:"bytes"`
	SHA256        string  `json:"sha256,omitempty"`
	OffsetSeconds float64 `json:"offset_seconds,omitempty"`
	Complete      bool    `json:"complete"`
}

type PlatformPreview struct {
	Download       *DownloadStatus    `json:"download,omitempty"`
	PayloadType    byte               `json:"payload_type,omitempty"`
	RTCP           *RTCPStatus        `json:"rtcp,omitempty"`
	Recording      *PlatformRecording `json:"recording,omitempty"`
	MediaTransport mediaTransport     `json:"media_transport"`
	ChannelID      string             `json:"channel_id"`
	CallID         string             `json:"call_id"`
	SSRC           uint32             `json:"ssrc"`
	State          string             `json:"state"`
	SIPCode        int                `json:"sip_code,omitempty"`
	Start          time.Time          `json:"start"`
	WindowMS       int                `json:"window_ms"`
	RTPAddress     string             `json:"rtp_address"`
	Media          PlatformMedia      `json:"media"`
	Timeline       []SessionMark      `json:"timeline"`
	Error          string             `json:"error,omitempty"`
}

type PlatformStatus struct {
	Cascade       *CascadeStatus `json:"cascade,omitempty"`
	Notifications []DeviceEvent  `json:"notifications,omitempty"`
	Subscriptions int            `json:"subscriptions,omitempty"`
	PlatformDeviceStatus
	Devices      []PlatformDeviceStatus `json:"devices,omitempty"`
	SIPTransport string                 `json:"sip_transport,omitempty"`
	Active       bool                   `json:"active"`
	Address      string                 `json:"address,omitempty"`
	PlatformID   string                 `json:"platform_id,omitempty"`
}

type PlatformDeviceStatus struct {
	Catalog       []CatalogItem     `json:"catalog,omitempty"`
	DeviceID      string            `json:"device_id,omitempty"`
	Peer          string            `json:"peer,omitempty"`
	Busy          bool              `json:"busy"`
	Preview       *PlatformPreview  `json:"preview,omitempty"`
	Recovery      *PlatformRecovery `json:"recovery,omitempty"`
	DeviceSession *SessionReport    `json:"device_session,omitempty"`
}

type PlatformManager struct {
	mu      sync.Mutex
	run     *platform
	cascade *cascadeLink
	closed  bool
}

type platform struct {
	cascade       *cascadeLink
	catalogItems  []CatalogItem
	notifications []DeviceEvent
	subscriptions int
	authMu        sync.Mutex
	challenge     digest.Challenge
	registerDrops int
	// The listener and workers are shared; all device/dialog state is per peer.
	devices       map[string]*platform
	peers         map[netip.AddrPort]*platform
	registrations uint64
	playback      *platformPlayback
	interrupt     func(netip.AddrPort) bool
	recovery      *PlatformRecovery
	catalog       *recoveryCatalog
	ignoredSN     map[uint32]struct{}
	cfg           PlatformConfig
	local         netip.AddrPort
	client        *sipgo.Client
	ctx           context.Context
	cancel        context.CancelFunc
	done          chan struct{}
	mu            *sync.Mutex
	peer          netip.AddrPort
	expires       time.Time
	preview       *PlatformPreview
	busy          bool
	workers       *sync.WaitGroup
}

func (m *PlatformManager) Start(cfg PlatformConfig) error {
	cfg.IP, cfg.PlatformID, cfg.DeviceID = strings.TrimSpace(cfg.IP), strings.TrimSpace(cfg.PlatformID), strings.TrimSpace(cfg.DeviceID)
	cfg.SIPTransport = strings.ToLower(strings.TrimSpace(cfg.SIPTransport))
	if cfg.SIPTransport == "" {
		cfg.SIPTransport = "udp"
	}
	if cfg.SIPTransport != "udp" && cfg.SIPTransport != "tcp" && cfg.SIPTransport != "tls" {
		return fmt.Errorf("%w，SIP 传输需为 UDP、TCP 或 TLS", ErrPlatformConfig)
	}
	if len(cfg.AuthUsername) > 128 || len(cfg.AuthPassword) > 1024 || cfg.ChallengeDelayMS < 0 || cfg.ChallengeDelayMS > 30000 || cfg.DropRegister < 0 || cfg.DropRegister > 16 {
		return fmt.Errorf("%w，鉴权或注册故障参数超出范围", ErrPlatformConfig)
	}
	if cfg.IP == "" {
		cfg.IP = "127.0.0.1"
	}
	if !unicastIP(net.ParseIP(cfg.IP)) || cfg.Port < 0 || cfg.Port > 65535 ||
		!digits20.MatchString(cfg.PlatformID) {
		return fmt.Errorf("%w，填写本机 IPv4/IPv6、端口及不同的 20 位平台和设备编号", ErrPlatformConfig)
	}
	ids := slices.Clone(cfg.DeviceIDs)
	for i := range ids {
		ids[i] = strings.TrimSpace(ids[i])
	}
	if cfg.DeviceID != "" {
		if index := slices.Index(ids, cfg.DeviceID); index > 0 {
			ids = append([]string{cfg.DeviceID}, slices.Delete(ids, index, index+1)...)
		} else if index < 0 {
			ids = append([]string{cfg.DeviceID}, ids...)
		}
	}
	if len(ids) < 1 || len(ids) > maxDevices {
		return fmt.Errorf("%w，需要 1–%d 个设备编号", ErrPlatformConfig, maxDevices)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] || !digits20.MatchString(id) || id == cfg.PlatformID {
			return fmt.Errorf("%w，设备编号必须为不同的 20 位数字", ErrPlatformConfig)
		}
		seen[id] = true
	}
	cfg.DeviceID, cfg.DeviceIDs = ids[0], ids
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	if m.cascade != nil || m.run != nil && m.run.ctx.Err() == nil {
		return ErrActive
	}
	if m.run != nil {
		select {
		case <-m.run.done:
		default:
			return ErrActive
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &platform{cfg: cfg, ctx: ctx, cancel: cancel, done: make(chan struct{}), mu: &sync.Mutex{}, workers: &sync.WaitGroup{}, peers: make(map[netip.AddrPort]*platform), registerDrops: cfg.DropRegister}
	listener, addr, err := p.listen()
	if err != nil {
		cancel()
		return fmt.Errorf("无法监听平台 SIP %s 端口：%w", strings.ToUpper(cfg.SIPTransport), err)
	}
	p.local, p.interrupt = addr, listener.interrupt
	var opts []sipgo.UserAgentOption
	if cfg.SIPTransport == "tcp" {
		opts = append(opts, sipgo.WithUserAgentTransactionLayerOptions(sip.WithTransactionLayerTerminateOnConnClose()),
			sipgo.WithUserAgentTransportLayerOptions(sip.WithTransportLayerTransports(sip.TransportsConfig{TCP: &sip.TransportTCP{
				WriteTimeout: 3 * time.Second,
				DialerCreate: func(net.Addr) net.Dialer { return net.Dialer{Control: refuseSIPRedial} },
			}})))
	}
	ua, err := sipgo.NewUA(opts...)
	if err != nil {
		cancel()
		listener.Close()
		return err
	}
	p.client, err = sipgo.NewClient(ua, sipgo.WithClientAddr(p.local.String()), sipgo.WithClientConnectionAddr(p.local.String()), sipgo.WithClientNAT())
	if err != nil {
		cancel()
		listener.Close()
		ua.Close()
		return err
	}
	server, err := sipgo.NewServer(ua)
	if err != nil {
		cancel()
		listener.Close()
		ua.Close()
		return err
	}
	p.devices = make(map[string]*platform, len(ids))
	p.devices[cfg.DeviceID] = p
	for _, id := range ids[1:] {
		child := cfg
		child.DeviceID = id
		p.devices[id] = &platform{cfg: child, local: p.local, client: p.client, ctx: p.ctx, interrupt: p.interrupt, mu: p.mu, workers: p.workers, peers: p.peers}
	}
	server.OnRegister(p.registerDevice)
	server.OnMessage(p.requestDevice)
	server.OnBye(p.requestDevice)
	server.OnNotify(p.requestDevice)
	server.OnOptions(p.requestDevice)
	m.run = p
	served := make(chan struct{})
	go func() {
		_ = listener.serve(server)
		close(served)
		p.cancel()
	}()
	go func() {
		defer close(p.done)
		<-p.ctx.Done()
		p.mu.Lock()
		p.mu.Unlock()
		p.workers.Wait()
		listener.Close()
		<-served
		ua.Close()
	}()
	return nil
}

func (p *platform) device(id string) *platform {
	if id == "" {
		return p
	}
	return p.devices[id]
}

func (p *platform) forget(peer netip.AddrPort) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if device := p.peers[peer]; device != nil {
		device.peer, device.expires = netip.AddrPort{}, time.Time{}
		delete(p.peers, peer)
	}
}

func (p *platform) registerDevice(req *sip.Request, tx sip.ServerTransaction) {
	if to := req.To(); to != nil && to.Address.User != "" {
		if device := p.device(to.Address.User); device != nil {
			device.register(req, tx)
			return
		}
	}
	_ = tx.Respond(sip.NewResponseFromRequest(req, 404, "Not Found", nil))
}

func (p *platform) requestDevice(req *sip.Request, tx sip.ServerTransaction) {
	peer, _ := netip.ParseAddrPort(req.Source())
	p.mu.Lock()
	device := p.peers[peer]
	p.mu.Unlock()
	if device != nil {
		device.peerRequest(req, tx)
		return
	}
	_ = tx.Respond(sip.NewResponseFromRequest(req, 403, "Forbidden", nil))
}

func (p *platform) authenticate(req *sip.Request, tx sip.ServerTransaction) bool {
	p.authMu.Lock()
	defer p.authMu.Unlock()
	if p.registerDrops > 0 {
		p.registerDrops--
		return false
	}
	if p.cfg.ChallengeDelayMS > 0 {
		timer := time.NewTimer(time.Duration(p.cfg.ChallengeDelayMS) * time.Millisecond)
		select {
		case <-timer.C:
		case <-p.ctx.Done():
			timer.Stop()
			return false
		}
	}
	if p.cfg.AuthPassword == "" {
		return true
	}
	unauthorized := func() bool {
		response := sip.NewResponseFromRequest(req, 401, "Unauthorized", nil)
		response.AppendHeader(sip.NewHeader("WWW-Authenticate", p.challenge.String()))
		_ = tx.Respond(response)
		return false
	}
	header := req.GetHeader("Authorization")
	if header == nil {
		p.challenge = digest.Challenge{Realm: p.cfg.PlatformID, Nonce: sip.GenerateTagN(32), Opaque: "stream-analyzer", Algorithm: "MD5"}
		return unauthorized()
	}
	credentials, err := digest.ParseCredentials(header.Value())
	if err != nil {
		return unauthorized()
	}
	username := p.cfg.AuthUsername
	if username == "" {
		username = p.cfg.DeviceID
	}
	if credentials.Username != username {
		return unauthorized()
	}
	expected, err := digest.Digest(&p.challenge, digest.Options{Method: "REGISTER", URI: credentials.URI, Username: username, Password: p.cfg.AuthPassword})
	if err != nil || subtle.ConstantTimeCompare([]byte(credentials.Response), []byte(expected.Response)) != 1 {
		return unauthorized()
	}
	return true
}

func (p *platform) register(req *sip.Request, tx sip.ServerTransaction) {
	peer, err := netip.ParseAddrPort(req.Source())
	if err != nil {
		return
	}
	if !p.authenticate(req, tx) {
		return
	}
	expires := defaultExpires
	raw := ""
	if h := req.GetHeader("Expires"); h != nil {
		raw = h.Value()
	}
	if contact := req.Contact(); contact != nil {
		if value, ok := contact.Params.Get("expires"); ok {
			raw = value
		}
	}
	if raw != "" {
		expires, err = strconv.Atoi(raw)
		if err != nil || expires < 0 {
			_ = tx.Respond(sip.NewResponseFromRequest(req, 400, "Bad Request", nil))
			return
		}
	}
	expires = min(expires, defaultExpires)
	p.mu.Lock()
	owner := p.peers[peer]
	now := time.Now()
	if !p.cfg.AllowNATRebind && ((owner != nil && owner != p && now.Before(owner.expires)) ||
		(p.peer.IsValid() && now.Before(p.expires) && p.peer != peer)) {
		p.mu.Unlock()
		_ = tx.Respond(sip.NewResponseFromRequest(req, 403, "Forbidden", nil))
		return
	}
	registeredAt := now
	if p.peers[p.peer] == p {
		delete(p.peers, p.peer)
	}
	p.peer, p.expires = netip.AddrPort{}, time.Time{}
	if expires > 0 {
		p.peer, p.expires = peer, registeredAt.Add(time.Duration(expires)*time.Second)
		p.peers[peer] = p
	}
	p.mu.Unlock()
	res := sip.NewResponseFromRequest(req, 200, "OK", nil)
	res.AppendHeader(sip.NewHeader("Expires", strconv.Itoa(expires)))
	if contact := req.Contact(); contact != nil {
		res.AppendHeader(sip.HeaderClone(contact))
	}
	if tx.Respond(res) == nil && expires > 0 {
		p.mu.Lock()
		p.registrations++
		if r := p.recovery; r != nil && r.Mode != recoveryMedia && r.State == "interrupted" && r.RegisteredAt.IsZero() &&
			!registeredAt.Before(r.InterruptedAt) && (r.Mode != recoveryUDP || r.IgnoredKeepalives >= 3) {
			r.RegisteredAt = time.Now()
			r.State = "registered"
		}
		p.mu.Unlock()
	}
}

func (p *platform) peerRequest(req *sip.Request, tx sip.ServerTransaction) {
	p.mu.Lock()
	valid := p.peer.String() == req.Source() && time.Now().Before(p.expires)
	var ignored bool
	var catalog *recoveryCatalog
	var heartbeat *PlatformRecovery
	if valid {
		ignored, catalog, heartbeat = p.recoveryPeerMessage(req)
		p.recordingPeerMessage(req)
	}
	p.mu.Unlock()
	if req.Method == sip.MESSAGE || req.Method == sip.NOTIFY {
		p.rememberCatalog(req.Body())
	}
	if req.Method == sip.NOTIFY {
		if event, ok := parseDeviceEvent(req.Body()); ok {
			p.mu.Lock()
			p.notifications = append(p.notifications, event)
			if len(p.notifications) > 100 {
				p.notifications = p.notifications[len(p.notifications)-100:]
			}
			link := p.cascade
			p.mu.Unlock()
			if link != nil {
				link.forwardEvent(event)
			}
		}
	}
	if !valid {
		_ = tx.Respond(sip.NewResponseFromRequest(req, 403, "Forbidden", nil))
		return
	}
	if ignored {
		return
	}
	if tx.Respond(sip.NewResponseFromRequest(req, 200, "OK", nil)) != nil {
		return
	}
	if heartbeat != nil {
		p.mu.Lock()
		if heartbeat.State == "waiting_media" {
			heartbeat.KeepaliveAt = time.Now()
		}
		p.mu.Unlock()
	}
	if catalog != nil {
		select {
		case catalog.done <- struct{}{}:
		default:
		}
	}
}

func (m *PlatformManager) Status() PlatformStatus {
	m.mu.Lock()
	p := m.run
	link := m.cascade
	m.mu.Unlock()
	if p == nil {
		return PlatformStatus{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	result := PlatformStatus{SIPTransport: p.cfg.SIPTransport, Active: p.ctx.Err() == nil, Address: p.local.String(), PlatformID: p.cfg.PlatformID}
	if link != nil {
		cascade := link.status()
		result.Cascade = &cascade
	}
	now := time.Now()
	for _, id := range p.cfg.DeviceIDs {
		result.Devices = append(result.Devices, p.devices[id].snapshotDevice(now, result.Active))
	}
	result.PlatformDeviceStatus = result.Devices[0]
	result.Notifications = append([]DeviceEvent{}, p.notifications...)
	for _, device := range p.devices {
		result.Subscriptions += device.subscriptions
	}
	return result
}

func (m *PlatformManager) Subscribe(deviceID, channelID, event string) (PlatformStatus, error) {
	event = strings.ToLower(strings.TrimSpace(event))
	if event != "alarm" && event != "position" || !digits20.MatchString(channelID) {
		return PlatformStatus{}, fmt.Errorf("%w，事件应为 alarm 或 position，通道编号应为 20 位数字", ErrPlatformConfig)
	}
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
	if p.ctx.Err() != nil || !time.Now().Before(p.expires) {
		p.mu.Unlock()
		return PlatformStatus{}, ErrPlatformPeer
	}
	peer := p.peer
	recipient := sip.Uri{Scheme: "sip", User: channelID, Host: peer.Addr().String(), Port: int(peer.Port())}
	request := sip.NewRequest(sip.SUBSCRIBE, recipient)
	transport := strings.ToUpper(p.cfg.SIPTransport)
	request.SetTransport(transport)
	request.SetDestination(peer.String())
	from := &sip.FromHeader{Address: sip.Uri{Scheme: "sip", User: p.cfg.PlatformID, Host: p.cfg.PlatformID[:10]}}
	from.Params.Add("tag", sip.GenerateTagN(16))
	request.AppendHeader(from)
	request.AppendHeader(&sip.ToHeader{Address: sip.Uri{Scheme: "sip", User: channelID, Host: p.cfg.PlatformID[:10]}})
	callID := sip.CallIDHeader(sip.GenerateTagN(24))
	request.AppendHeader(&callID)
	request.AppendHeader(&sip.CSeqHeader{SeqNo: 1, MethodName: sip.SUBSCRIBE})
	request.AppendHeader(sip.NewHeader("Event", event))
	request.AppendHeader(sip.NewHeader("Expires", "600"))
	request.AppendHeader(sip.NewHeader("Contact", fmt.Sprintf("<sip:%s@%s>", p.cfg.PlatformID, p.local)))
	request.SetBody(fmt.Appendf(nil, "%s<Query><CmdType>%s</CmdType><SN>1</SN><DeviceID>%s</DeviceID></Query>", xml.Header, strings.ToUpper(event[:1])+event[1:], channelID))
	request.AppendHeader(sip.NewHeader("Content-Type", manscdp))
	ctx, cancel := context.WithTimeout(p.ctx, 4*time.Second)
	response, err := p.client.Do(ctx, request)
	cancel()
	if err != nil || response == nil || !response.IsSuccess() {
		p.mu.Unlock()
		if response != nil {
			return PlatformStatus{}, fmt.Errorf("%w：事件订阅返回 SIP %d", ErrPlatformPeer, response.StatusCode)
		}
		return PlatformStatus{}, fmt.Errorf("%w：事件订阅未成功：%v", ErrPlatformPeer, err)
	}
	p.subscriptions++
	p.mu.Unlock()
	return m.Status(), nil
}

func (p *platform) snapshotDevice(now time.Time, active bool) PlatformDeviceStatus {
	device := PlatformDeviceStatus{DeviceID: p.cfg.DeviceID, Busy: p.busy, Catalog: slices.Clone(p.catalogItems)}
	if active && now.Before(p.expires) {
		device.Peer = p.peer.String()
	}
	if p.preview != nil {
		device.Preview = clonePlatformPreview(p.preview)
	}
	if p.recovery != nil {
		device.Recovery = p.recovery.snapshot()
	}
	return device
}

func (m *PlatformManager) stop(closeManager bool) {
	m.mu.Lock()
	if closeManager {
		m.closed = true
	}
	p := m.run
	link := m.cascade
	m.cascade = nil
	if p != nil {
		p.cancel()
	}
	m.mu.Unlock()
	if link != nil {
		link.close()
	}
	if closeManager && p != nil {
		<-p.done
	}
}

func (m *PlatformManager) Stop()  { m.stop(false) }
func (m *PlatformManager) Close() { m.stop(true) }
