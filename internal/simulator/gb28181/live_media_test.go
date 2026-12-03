package gb28181

import (
	"net/netip"
	"testing"
	"time"

	"streamanalyzer/internal/simulator/mediasource"
)

func TestLiveMediaRejectsUnsupportedScheme(t *testing.T) {
	if _, err := prepareLiveMedia(t.Context(), "file:///tmp/input.mp4", "none"); err == nil {
		t.Fatal("unsupported live source scheme was accepted")
	}
}

func TestLiveRTSPToGB28181(t *testing.T) {
	const platformID = "34020000002000000001"
	const deviceID = "34020000001320000001"
	const channel = "34020000001320000002"
	live := &mediasource.RTSPManager{}
	t.Cleanup(live.Close)
	source, err := live.Start(mediasource.RTSPConfig{Fault: "normal"})
	if err != nil {
		t.Fatal(err)
	}
	platform := &PlatformManager{}
	t.Cleanup(platform.Close)
	if err := platform.Start(PlatformConfig{PlatformID: platformID, DeviceID: deviceID}); err != nil {
		t.Fatal(err)
	}
	addr := netip.MustParseAddrPort(platform.Status().Address)
	devices := &Manager{}
	t.Cleanup(devices.Close)
	if err := devices.StartLive(t.Context(), Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, AudioCodec: "none"}, source.URL); err != nil {
		t.Fatal(err)
	}
	if devices.Status().MediaSource.StreamURL != source.URL {
		t.Fatalf("unexpected live source: %+v", devices.Status().MediaSource)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, WindowMS: 2500}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		preview := platform.Status().Preview
		if preview != nil && preview.Media.Packets > 0 && preview.Media.Keyframes > 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("live source did not produce GB28181 media: preview=%+v device=%+v", platform.Status().Preview, devices.Status())
}
