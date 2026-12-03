package gb28181

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

type platformRTCP struct {
	platform        *platform
	report          *PlatformPreview
	session         *rtcpSession
	firstSeq        uint32
	highestSeq      uint32
	received        uint32
	jitter          float64
	previousTransit int64
	lastReport      time.Time
	cancel          context.CancelFunc
}

func newPlatformRTCP(parent context.Context, p *platform, cfg PreviewConfig, report *PlatformPreview, media previewMedia, conn net.Conn, source string) (*platformRTCP, error) {
	feedback := &platformRTCP{platform: p, report: report}
	if cfg.MediaTransport != mediaUDP {
		feedback.session = &rtcpSession{conn: conn, ssrc: report.SSRC, tcp: true, keyRequests: make(chan struct{}, 1)}
		return feedback, nil
	}
	remote, err := netip.ParseAddrPort(source)
	if err != nil || remote.Port() == 65535 {
		return nil, errors.New("RTP 来源端口无法用于 RTCP")
	}
	local := media.udp.LocalAddr().(*net.UDPAddr)
	localRTCP := &net.UDPAddr{IP: local.IP, Port: local.Port + 1}
	remoteRTCP := &net.UDPAddr{IP: remote.Addr().AsSlice(), Port: int(remote.Port()) + 1}
	feedback.session = &rtcpSession{ssrc: report.SSRC, keyRequests: make(chan struct{}, 1)}
	network := "udp4"
	if remote.Addr().Is6() {
		network = "udp6"
	}
	feedback.session.conn, err = net.DialUDP(network, localRTCP, remoteRTCP)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	feedback.cancel = cancel
	go feedback.session.read(ctx)
	return feedback, nil
}

func (f *platformRTCP) close() {
	if f.cancel != nil {
		f.cancel()
	}
	if f.session != nil {
		_ = f.session.conn.Close()
	}
}

func (f *platformRTCP) publish() {
	status := f.session.snapshot()
	f.platform.mu.Lock()
	f.report.RTCP = &status
	f.platform.mu.Unlock()
}

func (f *platformRTCP) requestKeyframe() error {
	packet := &rtcp.PictureLossIndication{SenderSSRC: f.report.SSRC ^ 1, MediaSSRC: f.report.SSRC}
	if err := f.session.write(packet); err != nil {
		return err
	}
	f.session.mu.Lock()
	f.session.status.PictureLoss++
	f.session.mu.Unlock()
	f.platform.mark(f.report, "rtcp_pli", "")
	f.publish()
	return nil
}

func (f *platformRTCP) observe(packet rtp.Packet, now time.Time) error {
	if f.received == 0 {
		f.firstSeq, f.highestSeq = uint32(packet.SequenceNumber), uint32(packet.SequenceNumber)
	} else {
		f.highestSeq = uint32(packet.SequenceNumber)
	}
	f.received++
	transit := now.UnixNano()/int64(time.Millisecond)*90 - int64(packet.Timestamp)
	if f.previousTransit != 0 {
		delta := transit - f.previousTransit
		if delta < 0 {
			delta = -delta
		}
		f.jitter += (float64(delta) - f.jitter) / 16
	}
	f.previousTransit = transit
	if f.received > 1 && now.Sub(f.lastReport) < rtcpReportInterval {
		return nil
	}
	f.lastReport = now
	expected := f.highestSeq - f.firstSeq + 1
	lost := uint32(0)
	if expected > f.received {
		lost = expected - f.received
	}
	lastSR := f.session.lastSR.Load()
	report := rtcp.ReceptionReport{SSRC: f.report.SSRC, TotalLost: lost, LastSequenceNumber: f.highestSeq, Jitter: uint32(f.jitter)}
	if lastSR != 0 {
		report.LastSenderReport = uint32(lastSR >> 16)
		report.Delay = uint32((ntpNow() - lastSR) >> 16)
	}
	feedback := &rtcp.ReceiverReport{SSRC: f.report.SSRC ^ 1, Reports: []rtcp.ReceptionReport{report}}
	if err := f.session.write(feedback); err != nil {
		return err
	}
	f.session.mu.Lock()
	f.session.status.ReceiverReports++
	f.session.status.Lost = lost
	f.session.status.JitterMS = f.jitter / 90
	f.session.mu.Unlock()
	f.platform.mark(f.report, "rtcp_rr", "")
	f.publish()
	return nil
}
