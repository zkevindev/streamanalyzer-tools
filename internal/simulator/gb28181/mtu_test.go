package gb28181

import (
	"fmt"
	"testing"
	"time"
)

func TestUDPXMLMTUGrouping256Channels(t *testing.T) {
	channels := make([]string, 256)
	for i := range channels {
		channels[i] = fmt.Sprintf("3402000000132%07d", i)
	}
	device := &device{cfg: Config{SIPTransport: "udp", DeviceID: "34020000001320000001"}, channels: channels, offline: make(map[string]bool)}
	catalog := device.catalogReplies(simulatorQuery{Command: "Catalog", DeviceID: device.cfg.DeviceID})
	if len(catalog) == 0 || len(catalog) >= len(channels) {
		t.Fatalf("catalog was not packed by MTU: %d replies", len(catalog))
	}
	for _, reply := range catalog {
		if len(reply) > 1200 {
			t.Fatalf("catalog reply exceeds XML budget: %d", len(reply))
		}
	}
	recordings := make([]RecordingInfo, len(channels))
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range recordings {
		recordings[i] = RecordingInfo{Type: "time", Start: start.Add(time.Duration(i) * time.Minute), End: start.Add(time.Duration(i+1) * time.Minute)}
	}
	device.file = &localMedia{recordings: recordings}
	records, err := device.recordInfo(simulatorQuery{Command: "RecordInfo", DeviceID: device.cfg.DeviceID, Type: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if len(records) == 0 || len(records) >= len(recordings) {
		t.Fatalf("recordings were not packed by MTU: %d replies", len(records))
	}
	for _, reply := range records {
		if len(reply) > 1200 {
			t.Fatalf("record reply exceeds XML budget: %d", len(reply))
		}
	}
}
