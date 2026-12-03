package gb28181

import (
	"net/netip"
	"testing"
	"time"
)

func TestPlatformCascadeCatalogEventsAndMedia(t *testing.T) {
	const upperID = "34020000002000000001"
	const lowerID = "34020000002000000002"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	upper := &PlatformManager{}
	t.Cleanup(upper.Close)
	if err := upper.Start(PlatformConfig{PlatformID: upperID, DeviceID: lowerID, AuthPassword: "cascade-secret"}); err != nil {
		t.Fatal(err)
	}
	lower := &PlatformManager{}
	t.Cleanup(lower.Close)
	if err := lower.Start(PlatformConfig{PlatformID: lowerID, DeviceID: deviceID}); err != nil {
		t.Fatal(err)
	}
	devices := &Manager{}
	t.Cleanup(devices.Close)
	lowerAddress := netip.MustParseAddrPort(lower.Status().Address)
	if err := devices.Start(Config{PlatformHost: lowerAddress.Addr().String(), PlatformPort: int(lowerAddress.Port()), PlatformID: lowerID, DeviceID: deviceID, ChannelID: channel}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if devices.Status().State != "registered" {
		t.Fatalf("lower device registration failed: %+v", devices.Status())
	}
	upperAddress := netip.MustParseAddrPort(upper.Status().Address)
	if err := lower.StartCascade(CascadeConfig{UpperHost: upperAddress.Addr().String(), UpperPort: int(upperAddress.Port()), UpperPlatformID: upperID, Password: "cascade-secret",
		Channels: []CascadeChannel{{DeviceID: deviceID, ChannelID: channel}}}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		if status := lower.Status(); status.Cascade != nil && status.Cascade.Registered {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status := lower.Status(); status.Cascade == nil || !status.Cascade.Registered {
		t.Fatalf("cascade registration failed: %+v", status.Cascade)
	}
	catalog, err := upper.QueryCatalog(lowerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Devices[0].Catalog) != 1 || catalog.Devices[0].Catalog[0].DeviceID != channel {
		t.Fatalf("cascade catalog was not synchronized: %+v", catalog.Devices[0].Catalog)
	}
	if _, err := upper.Subscribe(lowerID, channel, "alarm"); err != nil {
		t.Fatal(err)
	}
	if _, err := devices.PublishEvent(DeviceEventInput{DeviceID: deviceID, ChannelID: channel, Kind: "alarm", Description: "Cascade alarm"}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) && len(upper.Status().Notifications) == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	notifications := upper.Status().Notifications
	if len(notifications) == 0 || notifications[len(notifications)-1].Description != "Cascade alarm" {
		t.Fatalf("cascade event did not reach upper platform: %+v", notifications)
	}
	if err := upper.Preview(PreviewConfig{DeviceID: lowerID, ChannelID: channel, WindowMS: 1500}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		preview := upper.Status().Devices[0].Preview
		if preview != nil && preview.Media.Keyframes > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	preview := upper.Status().Devices[0].Preview
	if preview == nil || preview.Media.Keyframes == 0 {
		t.Fatalf("cascade RTP relay failed: %+v", preview)
	}
	for time.Now().Before(deadline) && preview.State != "passed" {
		time.Sleep(20 * time.Millisecond)
		preview = upper.Status().Devices[0].Preview
	}
	if preview.State != "passed" {
		t.Fatalf("cascade preview did not finish cleanly: %+v", preview)
	}
	if lower.Status().Cascade.RelayedRTP == 0 {
		t.Fatal("cascade relay counters are empty")
	}
	if err := upper.Preview(PreviewConfig{DeviceID: lowerID, ChannelID: channel, WindowMS: 2000}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		if preview := upper.Status().Devices[0].Preview; preview != nil && preview.Media.Keyframes > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	lower.StopCascade()
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) && (upper.Status().Devices[0].Busy || lower.Status().Devices[0].Busy) {
		time.Sleep(20 * time.Millisecond)
	}
	if upper.Status().Devices[0].Busy || lower.Status().Devices[0].Busy {
		t.Fatalf("stopping cascade left a media session active: upper=%+v lower=%+v", upper.Status().Devices[0], lower.Status().Devices[0])
	}
	if lower.Status().Cascade != nil {
		t.Fatal("cascade status remained after stop")
	}
}
