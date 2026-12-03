package gb28181

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/pion/rtcp"
)

func TestRTCPReportsAndPictureLoss(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	keyRequests := make(chan struct{}, 1)
	device := startRTCP(ctx, left, 42, true, keyRequests)
	platform := startRTCP(ctx, right, 43, true, make(chan struct{}, 1))
	device.sent(10, 1200)
	device.rtpTime.Store(9000)
	now := ntpNow()
	device.lastSR.Store(now)
	if err := device.write(&rtcp.SenderReport{SSRC: 42, NTPTime: now, RTPTime: 9000, PacketCount: 10, OctetCount: 1200}); err != nil {
		t.Fatal(err)
	}
	waitFor := func(match func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if match() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("RTCP feedback timed out")
	}
	waitFor(func() bool { return platform.lastSR.Load() == now })
	if err := platform.write(&rtcp.ReceiverReport{SSRC: 43, Reports: []rtcp.ReceptionReport{{
		SSRC: 42, TotalLost: 3, Jitter: 180, LastSenderReport: uint32(now >> 16),
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := platform.write(&rtcp.PictureLossIndication{SenderSSRC: 43, MediaSSRC: 42}); err != nil {
		t.Fatal(err)
	}
	waitFor(func() bool {
		status := device.snapshot()
		return status.ReceiverReports == 1 && status.Lost == 3 && status.PictureLoss == 1 && status.JitterMS == 2 && len(keyRequests) == 1
	})
	select {
	case <-keyRequests:
	case <-time.After(time.Second):
		t.Fatal("missing keyframe request")
	}
}

func TestPlatformRTCPFeedback(t *testing.T) {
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
	if err := devices.Start(Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, WindowMS: 2600, RequestPLI: true}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		preview := platform.Status().Preview
		status := devices.Status().RTCP
		if preview != nil && preview.RTCP != nil && status != nil && preview.RTCP.ReceiverReports > 0 && preview.RTCP.PictureLoss > 0 && status.ReceiverReports > 0 && status.PictureLoss > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("RTCP feedback incomplete: platform=%+v device=%+v", platform.Status().Preview, devices.Status().RTCP)
}
