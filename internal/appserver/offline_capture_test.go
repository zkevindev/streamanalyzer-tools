package appserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcapgo"

	"streamanalyzer/internal/models"
)

func TestOfflineMixedCaptureHTTPAndShutdown(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dual-interface.pcapng")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w, err := pcapgo.NewNgWriter(f, layers.LinkTypeEthernet)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := w.AddInterface(pcapgo.NgInterface{Name: "raw-ip", LinkType: layers.LinkTypeRaw, SnapLength: 65535})
	if err != nil {
		t.Fatal(err)
	}
	// Small RTMP command chunk with an AMF0 "publish" string.
	msg := []byte{3, 0, 0, 0, 0, 0, 10, 20, 1, 0, 0, 0, 2, 0, 7, 'p', 'u', 'b', 'l', 'i', 's', 'h'}
	write := func(idx int, ip gopacket.NetworkLayer, stack ...gopacket.SerializableLayer) {
		t.Helper()
		tcp := &layers.TCP{SrcPort: 5000, DstPort: 1935, Seq: 12345, SYN: true}
		if err := tcp.SetNetworkLayerForChecksum(ip); err != nil {
			t.Fatal(err)
		}
		stack = append(stack, tcp, gopacket.Payload(msg))
		buf := gopacket.NewSerializeBuffer()
		if err := gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, stack...); err != nil {
			t.Fatal(err)
		}
		n := len(buf.Bytes())
		if err := w.WritePacket(gopacket.CaptureInfo{InterfaceIndex: idx, Timestamp: time.Unix(1, 0), CaptureLength: n, Length: n}, buf.Bytes()); err != nil {
			t.Fatal(err)
		}
	}
	v4 := &layers.IPv4{Version: 4, TOS: 0xb8, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: net.ParseIP("192.0.2.1"), DstIP: net.ParseIP("192.0.2.2")}
	eth := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
	v6 := &layers.IPv6{Version: 6, HopLimit: 64, NextHeader: layers.IPProtocolTCP, SrcIP: net.ParseIP("2001:db8::1"), DstIP: net.ParseIP("2001:db8::2")}
	write(0, v4, eth, v4)
	write(raw, v6, v6)
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	s := testDiagnosticServer(t, dir)
	body, err := json.Marshal(map[string]any{"path": path, "mode": "auto", "skip_bytes": 0})
	if err != nil {
		t.Fatal(err)
	}
	created := decodeDiagnostic[models.OfflineTask](t, diagnosticRequest(t, s, http.MethodPost, "/api/offline/tasks/local", http.StatusOK, body))
	var result struct {
		Task    models.OfflineTask
		Summary models.OfflineSummary
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		b := diagnosticRequest(t, s, http.MethodGet, "/api/offline/tasks/"+created.ID, http.StatusOK, nil)
		if err := json.Unmarshal(b, &result); err != nil {
			t.Fatal(err)
		}
		if result.Task.Status != models.OfflineStatusRunning && result.Task.Status != models.OfflineStatusPending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("task did not terminate")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if result.Task.Status != models.OfflineStatusDone || len(result.Summary.Flows) != 2 {
		t.Fatalf("unexpected task/flows: %+v", result)
	}
	want := map[string]bool{"192.0.2.1": true, "2001:db8::1": true}
	for _, flow := range result.Summary.Flows {
		if !want[flow.ClientIP] || flow.Protocol != "rtmp" || flow.DumpRawDir != "client->server" {
			t.Fatalf("unexpected flow: %+v", flow)
		}
		delete(want, flow.ClientIP)
		if strings.ContainsAny(filepath.Base(flow.RawPath), `<>:"/\|?*`) {
			t.Fatalf("invalid Windows filename: %s", flow.RawPath)
		}
		data, err := os.ReadFile(flow.RawPath)
		if err != nil || !bytes.Equal(data, msg) {
			t.Fatalf("raw content %x, error %v", data, err)
		}
	}
	if err := s.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.services.offline.ReparseTask(created.ID); err == nil {
		t.Fatal("offline manager accepted work after shutdown")
	}
}
