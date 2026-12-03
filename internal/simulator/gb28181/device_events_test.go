package gb28181

import (
	"net/netip"
	"os/exec"
	"testing"
	"time"
)

func TestDeviceEventSubscriptionsAndSnapshot(t *testing.T) {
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
	if err := devices.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	for _, event := range []string{"alarm", "position"} {
		if _, err := platform.Subscribe(deviceID, channel, event); err != nil {
			t.Fatal(err)
		}
	}
	if devices.Status().EventSubscriptions != 2 {
		t.Fatalf("device event subscriptions missing: %+v", devices.Status())
	}
	if _, err := devices.PublishEvent(DeviceEventInput{DeviceID: deviceID, ChannelID: channel, Kind: "alarm", Description: "Motion detected"}); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.PublishEvent(DeviceEventInput{DeviceID: deviceID, ChannelID: channel, Kind: "position", Longitude: 116.397128, Latitude: 39.916527, Speed: 2.5}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) && len(platform.Status().Notifications) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	notifications := platform.Status().Notifications
	if len(notifications) != 2 || notifications[0].Kind != "alarm" || notifications[1].Kind != "position" || notifications[1].Longitude != 116.397128 {
		t.Fatalf("unexpected platform notifications: %+v", notifications)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("snapshot needs FFmpeg")
	}
	image, err := devices.Snapshot(t.Context(), deviceID, channel)
	if err != nil {
		t.Fatal(err)
	}
	if len(image) < 4 || image[0] != 0xff || image[1] != 0xd8 {
		t.Fatal("snapshot is not a JPEG image")
	}
	if devices.Status().Snapshots != 1 || devices.Status().LastSnapshot.IsZero() {
		t.Fatal("snapshot count was not recorded")
	}
}
