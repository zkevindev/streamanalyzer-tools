package gb28181

import (
	"net/netip"
	"testing"
	"time"
)

func TestPTZCommandAndPresets(t *testing.T) {
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: "34020000002000000001", DeviceID: deviceID}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	devices := &Manager{}
	t.Cleanup(devices.Close)
	if err := devices.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: "34020000002000000001", DeviceID: deviceID, ChannelID: channel}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	left, err := ptzCommand("left", 64)
	if err != nil {
		t.Fatal(err)
	}
	var state ptzState
	if err := state.applyHex(left); err != nil {
		t.Fatal(err)
	}
	if state.snapshot().Pan >= 0 {
		t.Fatal("left PTZ command did not update pan")
	}
	if err := state.preset("set", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.ControlPTZ(PTZControl{DeviceID: deviceID, ChannelID: channel, Action: "right", Speed: 64}); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.ControlPTZ(PTZControl{DeviceID: deviceID, ChannelID: channel, Action: "set", Preset: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.ControlPTZ(PTZControl{DeviceID: deviceID, ChannelID: channel, Action: "goto", Preset: 2}); err != nil {
		t.Fatal(err)
	}
	status := devices.Status()
	if status.PTZ == nil || status.PTZ.Commands < 3 || len(status.PTZ.Presets) != 1 || status.PTZ.Presets[0] != 2 {
		t.Fatalf("unexpected PTZ status: %+v", status.PTZ)
	}
	left = left[:len(left)-1] + "00"
	if err := state.applyHex(left); err == nil {
		t.Fatal("invalid PTZ checksum was accepted")
	}
}
