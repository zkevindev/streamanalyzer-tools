package gb28181

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestPlatformDigestAuthentication(t *testing.T) {
	const platformID = "34020000002000000001"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: platformID, DeviceID: deviceID, AuthPassword: "secret"}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	wrong := &Manager{}
	if err := wrong.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, Password: "wrong", RegisterTimeoutMS: 1000}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && wrong.Status().State != "failed" {
		time.Sleep(20 * time.Millisecond)
	}
	if wrong.Status().State != "failed" {
		wrong.Close()
		t.Fatalf("wrong password unexpectedly registered: %+v", wrong.Status())
	}
	wrong.Close()
	correct := &Manager{}
	t.Cleanup(correct.Close)
	if err := correct.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, Username: deviceID, Password: "secret"}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && correct.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if correct.Status().State != "registered" {
		t.Fatalf("digest authentication failed: %+v", correct.Status())
	}
}

func TestNATSourcePortSwitchRejected(t *testing.T) {
	const platformID = "34020000002000000001"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: platformID, DeviceID: deviceID}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	devices := &Manager{}
	t.Cleanup(devices.Close)
	if err := devices.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, NATSwitchMS: 150}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && platform.Status().Peer == "" {
		time.Sleep(20 * time.Millisecond)
	}
	initial := platform.Status().Peer
	for time.Now().Before(deadline) {
		failed := false
		for _, event := range devices.Status().Events {
			if event.Summary != "" && event.Direction == "system" && len(event.Summary) >= 6 && strings.Contains(event.Summary, "NAT 切换后注册失败") {
				failed = true
			}
		}
		if failed && platform.Status().Peer == initial {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("default NAT policy did not reject the changed source")
}

func TestNATSourcePortSwitchReRegistration(t *testing.T) {
	const platformID = "34020000002000000001"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: platformID, DeviceID: deviceID, AllowNATRebind: true}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	devices := &Manager{}
	t.Cleanup(devices.Close)
	if err := devices.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, NATSwitchMS: 150}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && platform.Status().Peer == "" {
		time.Sleep(20 * time.Millisecond)
	}
	initial := platform.Status().Peer
	if initial == "" {
		t.Fatal("device did not register before NAT switch")
	}
	for time.Now().Before(deadline) {
		status := platform.Status()
		if status.Peer != initial && devices.Status().State == "registered" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("NAT mapping did not re-register: before=%s after=%+v device=%+v", initial, platform.Status(), devices.Status())
}
