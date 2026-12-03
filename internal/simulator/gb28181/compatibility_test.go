package gb28181

import (
	"net/netip"
	"testing"
	"time"
)

func TestLegacyOfferCompatibility(t *testing.T) {
	body := []byte("v=0\r\ns=Play\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=video 10000 RTP/AVP/TCP 33\r\na=setup:actpass\r\ny=0000000042\r\n")
	if _, err := parseOfferWithProfile(body, "generic"); err == nil {
		t.Fatal("generic profile accepted legacy TCP alias and static payload")
	}
	offer, err := parseOfferWithProfile(body, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if offer.transport != mediaTCPPassive || offer.payload != 33 || offer.ssrc != 42 {
		t.Fatalf("unexpected legacy offer: %+v", offer)
	}
}

func TestLegacyStaticPSMedia(t *testing.T) {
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
	if err := devices.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, CompatibilityProfile: "legacy"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, CompatibilityProfile: "legacy", WindowMS: 1600}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		preview := platform.Status().Preview
		if preview != nil && preview.PayloadType == 33 && preview.Media.Packets > 0 && preview.Media.Keyframes > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("legacy static PS media failed: %+v", platform.Status().Preview)
}
