// Package capturefile decodes packets from offline PCAP and PCAPNG files.
// Both RTMP reassembly and the other stream analyzers must see the same link
// layer, including the per-interface link types of a mixed PCAPNG recording.
package capturefile

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"os"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcapgo"
)

type Reader struct {
	file   *os.File
	source gopacket.PacketDataSource
	link   layers.LinkType
}

func Open(path string) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	b := bufio.NewReader(f)
	magic, err := b.Peek(4)
	if err != nil {
		f.Close()
		return nil, err
	}
	r := &Reader{file: f}
	if bytes.Equal(magic, []byte{0x0a, 0x0d, 0x0d, 0x0a}) {
		opts := pcapgo.DefaultNgReaderOptions
		opts.WantMixedLinkType = true
		r.source, err = pcapgo.NewNgReader(b, opts)
	} else {
		var pc *pcapgo.Reader
		pc, err = pcapgo.NewReader(b)
		if err == nil {
			r.source, r.link = pc, pc.LinkType()
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return r, nil
}

func (r *Reader) Close() error { return r.file.Close() }

func (r *Reader) Next(ctx context.Context) (gopacket.Packet, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, ci, err := r.source.ReadPacketData()
	if err != nil {
		return nil, err
	}
	link := r.link
	if len(ci.AncillaryData) > 0 {
		if t, ok := ci.AncillaryData[0].(layers.LinkType); ok {
			link = t
		}
	}
	var decoder gopacket.Decoder = link
	switch link {
	case layers.LinkTypeIPv4:
		decoder = layers.LayerTypeIPv4
	case layers.LinkTypeIPv6:
		decoder = layers.LayerTypeIPv6
	case 276 % 256:
		// gopacket v1 exposes LINKTYPE_LINUX_SLL2 (276) in its uint8
		// LinkType. The cooked header carries its own network protocol.
		if len(data) < 20 {
			// A packet cut short by the capture snap length is not a truncated file.
			decoder = gopacket.LayerTypePayload
			break
		}
		decoder = layers.EthernetType(binary.BigEndian.Uint16(data[:2]))
		data = data[20:]
	}
	packet := gopacket.NewPacket(data, decoder, gopacket.DecodeOptions{Lazy: true, NoCopy: true})
	meta := packet.Metadata()
	meta.CaptureInfo = ci
	meta.Truncated = ci.CaptureLength < ci.Length
	return packet, nil
}
