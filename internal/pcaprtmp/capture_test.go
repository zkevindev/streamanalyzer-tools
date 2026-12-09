package pcaprtmp

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcapgo"
)

func TestOfflineCaptureTCPReassembly(t *testing.T) {
	for _, ext := range []string{"pcap", "pcapng"} {
		t.Run(ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "media."+ext)
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var writer interface {
				WritePacket(gopacket.CaptureInfo, []byte) error
			}
			flush := func() error { return nil }
			if ext == "pcap" {
				w := pcapgo.NewWriter(f)
				if err := w.WriteFileHeader(65535, layers.LinkTypeEthernet); err != nil {
					t.Fatal(err)
				}
				writer = w
			} else {
				w, err := pcapgo.NewNgWriter(f, layers.LinkTypeEthernet)
				if err != nil {
					t.Fatal(err)
				}
				writer, flush = w, w.Flush
			}
			client, server := net.IPv4(192, 0, 2, 5), net.IPv4(192, 0, 2, 9)
			for i, packet := range []struct {
				from, to net.IP
				src, dst layers.TCPPort
				seq      uint32
				syn      bool
				payload  string
			}{
				{client, server, 5000, 1935, 100, true, ""},
				{client, server, 5000, 1935, 105, false, "ish"},
				{client, server, 5000, 1935, 101, false, "publ"},
				{server, client, 1935, 5000, 300, false, "reply"},
			} {
				ethernet := &layers.Ethernet{SrcMAC: net.HardwareAddr{2, 0, 0, 0, 0, 1}, DstMAC: net.HardwareAddr{2, 0, 0, 0, 0, 2}, EthernetType: layers.EthernetTypeIPv4}
				ip := &layers.IPv4{Version: 4, TOS: 0xb8, TTL: 64, Protocol: layers.IPProtocolTCP, SrcIP: packet.from, DstIP: packet.to}
				tcp := &layers.TCP{SrcPort: packet.src, DstPort: packet.dst, Seq: packet.seq, SYN: packet.syn}
				if err := tcp.SetNetworkLayerForChecksum(ip); err != nil {
					t.Fatal(err)
				}
				buf := gopacket.NewSerializeBuffer()
				if err := gopacket.SerializeLayers(buf, gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}, ethernet, ip, tcp, gopacket.Payload(packet.payload)); err != nil {
					t.Fatal(err)
				}
				payload := buf.Bytes()
				ci := gopacket.CaptureInfo{Timestamp: time.Unix(int64(i+1), 0), CaptureLength: len(payload), Length: len(payload)}
				if err := writer.WritePacket(ci, payload); err != nil {
					t.Fatal(err)
				}
			}
			if err := flush(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			flows, err := ExtractFlowsFromPCAP(path, DefaultOptions(1935))
			if err != nil || len(flows) != 1 {
				t.Fatalf("flows = %+v, error = %v", flows, err)
			}
			if got := flows[0]; !got.Meta.HasSYN || string(got.ClientToServer) != "publish" || string(got.ServerToClient) != "reply" {
				t.Fatalf("unexpected reassembly: %+v", got)
			}
		})
	}
}
