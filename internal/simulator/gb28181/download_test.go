package gb28181

import (
	"bytes"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordingTypeFilterAndDownload(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("download needs FFmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("download needs ffprobe")
	}
	path := filepath.Join(t.TempDir(), "recording.mp4")
	if output, err := exec.CommandContext(t.Context(), ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=160x96:rate=20", "-t", "2", "-c:v", "libx264", "-g", "10", "-bf", "0", path).CombinedOutput(); err != nil {
		t.Fatalf("generate recording: %v %s", err, output)
	}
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
	start := time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)
	if err := devices.StartFile(t.Context(), Config{PlatformHost: addr.Addr().String(), PlatformPort: int(addr.Port()), PlatformID: platformID, DeviceID: deviceID, ChannelID: channel, RecordingType: "alarm", RecordingStart: start.Format(time.RFC3339)}, "recording.mp4", mustReadFile(t, path)); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) && devices.Status().State != "registered" {
		time.Sleep(20 * time.Millisecond)
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, RecordType: "time", Recording: &PlaybackRange{Start: start, End: start.Add(2 * time.Second)}, WindowMS: 1000}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) && platform.Status().Busy {
		time.Sleep(20 * time.Millisecond)
	}
	if platform.Status().Preview.State != "no_recordings" {
		t.Fatalf("record type filter returned unexpected recordings: %+v", platform.Status().Preview)
	}
	if err := platform.Preview(PreviewConfig{ChannelID: channel, RecordType: "alarm", Download: true, DownloadOffset: 0.25, Recording: &PlaybackRange{Start: start, End: start.Add(2 * time.Second)}, WindowMS: 5000}); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) && platform.Status().Busy {
		time.Sleep(20 * time.Millisecond)
	}
	preview := platform.Status().Preview
	if preview.State != "download_complete" || preview.Download == nil || !preview.Download.Complete || preview.Download.Bytes == 0 || len(preview.Download.SHA256) != 64 || preview.Download.OffsetSeconds != 0.25 {
		t.Fatalf("unexpected download result: %+v, recordings=%+v", preview, devices.Status().Recordings)
	}
}

func mustReadFile(t *testing.T, path string) *bytes.Reader {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(data)
}
