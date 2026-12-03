package gb28181

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"
)

type natProxy struct {
	platform *net.UDPAddr
	front    *net.UDPConn
	device   *net.UDPAddr
	upstream *net.UDPConn
	switched chan struct{}
	mu       sync.Mutex
	cancel   context.CancelFunc
}

func startNATProxy(parent context.Context, platform netip.AddrPort, switchAfter time.Duration) (*natProxy, error) {
	front, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	p := &natProxy{front: front, platform: net.UDPAddrFromAddrPort(platform), switched: make(chan struct{}), cancel: cancel}
	if err := p.openUpstream(); err != nil {
		front.Close()
		cancel()
		return nil, err
	}
	go p.fromDevice(ctx)
	go p.fromPlatform(ctx, p.upstream)
	if switchAfter > 0 {
		time.AfterFunc(switchAfter, func() {
			if ctx.Err() != nil {
				return
			}
			if err := p.openUpstream(); err == nil {
				close(p.switched)
				go p.fromPlatform(ctx, p.upstream)
			}
		})
	}
	return p, nil
}

func (p *natProxy) address() netip.AddrPort {
	return p.front.LocalAddr().(*net.UDPAddr).AddrPort()
}

func (p *natProxy) close() {
	p.cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.front.Close()
	if p.upstream != nil {
		_ = p.upstream.Close()
	}
}

func (p *natProxy) openUpstream() error {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		return err
	}
	p.mu.Lock()
	previous := p.upstream
	p.upstream = conn
	p.mu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
	return nil
}

func (p *natProxy) fromDevice(ctx context.Context) {
	buffer := make([]byte, 65535)
	for {
		n, addr, err := p.front.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		p.mu.Lock()
		p.device = addr
		upstream := p.upstream
		p.mu.Unlock()
		if upstream == nil {
			continue
		}
		_, _ = upstream.WriteToUDP(buffer[:n], p.platform)
	}
}

func (p *natProxy) fromPlatform(ctx context.Context, conn *net.UDPConn) {
	buffer := make([]byte, 65535)
	for {
		n, _, err := conn.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		p.mu.Lock()
		device := p.device
		p.mu.Unlock()
		if device != nil {
			_, _ = p.front.WriteToUDP(buffer[:n], device)
		}
	}
}

func (d *device) startNAT(ctx context.Context) (*natProxy, error) {
	if d.cfg.NATSwitchMS == 0 {
		return nil, nil
	}
	if d.cfg.SIPTransport != "udp" {
		return nil, errors.New("NAT 源端口切换仅支持 SIP UDP")
	}
	proxy, err := startNATProxy(ctx, d.platform, time.Duration(d.cfg.NATSwitchMS)*time.Millisecond)
	if err != nil {
		return nil, err
	}
	d.platform = proxy.address()
	return proxy, nil
}

func (d *device) reRegisterOnNATSwitch(proxy *natProxy, flow *sipFlow) {
	if proxy == nil {
		return
	}
	select {
	case <-proxy.switched:
		d.log("system", "NAT 映射已切换源端口，重新注册", "")
		if _, err := d.register(flow.ctx, flow, d.registrationExpires()); err != nil && flow.ctx.Err() == nil {
			d.log("system", "NAT 切换后注册失败："+err.Error(), "")
		}
	case <-flow.ctx.Done():
	}
}
