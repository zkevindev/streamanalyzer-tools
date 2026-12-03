package gb28181

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
)

const rtcpReportInterval = time.Second

type RTCPStatus struct {
	SenderReports   uint64  `json:"sender_reports,omitempty"`
	ReceiverReports uint64  `json:"receiver_reports,omitempty"`
	PictureLoss     uint64  `json:"picture_loss,omitempty"`
	Lost            uint32  `json:"lost,omitempty"`
	JitterMS        float64 `json:"jitter_ms,omitempty"`
	RoundTripMS     float64 `json:"round_trip_ms,omitempty"`
}

type rtcpSession struct {
	conn        net.Conn
	ssrc        uint32
	tcp         bool
	packets     atomic.Uint32
	octets      atomic.Uint32
	rtpTime     atomic.Uint32
	lastSR      atomic.Uint64
	mu          sync.Mutex
	status      RTCPStatus
	keyRequests chan struct{}
}

func ntpNow() uint64 {
	now := time.Now()
	seconds := uint64(now.Unix() + 2208988800)
	fraction := uint64(now.Nanosecond()) * (1 << 32) / 1_000_000_000
	return seconds<<32 | fraction
}

func openRTCP(ctx context.Context, rtpConn net.Conn, ssrc uint32, tcp bool, keyRequests chan struct{}) (*rtcpSession, error) {
	if tcp {
		return startRTCP(ctx, rtpConn, ssrc, true, keyRequests), nil
	}
	local, localOK := rtpConn.LocalAddr().(*net.UDPAddr)
	remote, remoteOK := rtpConn.RemoteAddr().(*net.UDPAddr)
	if !localOK || !remoteOK || remote.Port == 65535 {
		return nil, errors.New("RTCP 地址不可用")
	}
	localRTCP := &net.UDPAddr{IP: local.IP, Port: local.Port + 1}
	remoteRTCP := &net.UDPAddr{IP: remote.IP, Port: remote.Port + 1}
	network := "udp4"
	if remote.IP.To4() == nil {
		network = "udp6"
	}
	conn, err := net.DialUDP(network, localRTCP, remoteRTCP)
	if err != nil {
		return nil, err
	}
	session := startRTCP(ctx, conn, ssrc, false, keyRequests)
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	return session, nil
}

func startRTCP(ctx context.Context, conn net.Conn, ssrc uint32, tcp bool, keyRequests chan struct{}) *rtcpSession {
	s := &rtcpSession{conn: conn, ssrc: ssrc, tcp: tcp, keyRequests: keyRequests}
	go s.read(ctx)
	go s.report(ctx)
	return s
}

func (s *rtcpSession) sent(packets uint64, bytes int) {
	s.packets.Add(uint32(packets))
	s.octets.Add(uint32(max(0, bytes)))
}

func (s *rtcpSession) snapshot() RTCPStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *rtcpSession) write(packet rtcp.Packet) error {
	payload, err := packet.Marshal()
	if err != nil {
		return err
	}
	if s.tcp {
		frame := make([]byte, len(payload)+2)
		binary.BigEndian.PutUint16(frame[:2], uint16(len(payload)))
		copy(frame[2:], payload)
		payload = frame
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = s.conn.Write(payload)
	return err
}

func (s *rtcpSession) report(ctx context.Context) {
	ticker := time.NewTicker(rtcpReportInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := ntpNow()
			s.lastSR.Store(now)
			packet := &rtcp.SenderReport{SSRC: s.ssrc, NTPTime: now, RTPTime: s.rtpTime.Load(), PacketCount: s.packets.Load(), OctetCount: s.octets.Load()}
			if s.write(packet) == nil {
				s.mu.Lock()
				s.status.SenderReports++
				s.mu.Unlock()
			}
		}
	}
}

func (s *rtcpSession) read(ctx context.Context) {
	buffer := make([]byte, 65535)
	for {
		if ctx.Err() != nil {
			return
		}
		_ = s.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		var n int
		var err error
		if s.tcp {
			var header [2]byte
			if _, err = io.ReadFull(s.conn, header[:]); err == nil {
				n, err = io.ReadFull(s.conn, buffer[:binary.BigEndian.Uint16(header[:])])
			}
		} else {
			n, err = s.conn.Read(buffer)
		}
		if err != nil {
			var network net.Error
			if errors.As(err, &network) && network.Timeout() {
				continue
			}
			return
		}
		packets, err := rtcp.Unmarshal(buffer[:n])
		if err != nil {
			continue
		}
		for _, raw := range packets {
			switch packet := raw.(type) {
			case *rtcp.SenderReport:
				s.lastSR.Store(packet.NTPTime)
				s.mu.Lock()
				s.status.SenderReports++
				s.mu.Unlock()
			case *rtcp.ReceiverReport:
				s.mu.Lock()
				s.status.ReceiverReports++
				for _, report := range packet.Reports {
					if report.SSRC != s.ssrc {
						continue
					}
					s.status.Lost = report.TotalLost
					s.status.JitterMS = float64(report.Jitter) / 90
					last := s.lastSR.Load()
					if last != 0 && report.LastSenderReport == uint32(last>>16) {
						delay := uint32(ntpNow()>>16) - report.LastSenderReport - report.Delay
						s.status.RoundTripMS = float64(delay) * 1000 / 65536
					}
				}
				s.mu.Unlock()
			case *rtcp.PictureLossIndication:
				if packet.MediaSSRC != 0 && packet.MediaSSRC != s.ssrc {
					continue
				}
				s.mu.Lock()
				s.status.PictureLoss++
				s.mu.Unlock()
				select {
				case s.keyRequests <- struct{}{}:
				default:
				}
			}
		}
	}
}
