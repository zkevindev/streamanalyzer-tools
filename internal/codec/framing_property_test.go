package codec

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestADTSFrameLengthDomain(t *testing.T) {
	// AAC-LC, 44.1 kHz stereo. ADTS includes the 7-byte header in its 13-bit length.
	for n := 1; n <= 8191-7; n++ {
		h, err := BuildADTSHeader([]byte{0x12, 0x10}, n)
		if err != nil {
			t.Fatal(err)
		}
		if len(h) != 7 {
			t.Fatalf("payload %d: header length %d", n, len(h))
		}
		got := int(h[3]&3)<<11 | int(h[4])<<3 | int(h[5]>>5)
		if got != n+7 {
			t.Fatalf("payload %d: ADTS frame length %d", n, got)
		}
	}
}

func FuzzNALFraming(f *testing.F) {
	f.Add(uint8(0), []byte{0, 1, 2})
	f.Add(uint8(1), []byte{2, 1, 2, 1})
	f.Add(uint8(2), []byte{1})
	f.Add(uint8(0), []byte{})
	f.Fuzz(func(t *testing.T, index uint8, picks []byte) {
		// Fuzz the sequence, not the underlying media: construct valid length prefixes
		// and use a fixed alphabet of non-empty H.264 NALs. Widths 1/2/4 are AVC's.
		units := [][]byte{{0x09, 0xf0}, {0x41, 0x9a, 0, 1}, {0x65, 0x88, 0x84, 0x21}}
		width := []int{1, 2, 4}[int(index)%3]
		if len(picks) > 64 {
			picks = picks[:64]
		}
		var in, want bytes.Buffer
		wantIDR := false
		for _, p := range picks {
			i := int(p) % len(units)
			nal := units[i]
			wantIDR = wantIDR || i == 2
			var size [4]byte
			binary.BigEndian.PutUint32(size[:], uint32(len(nal)))
			in.Write(size[4-width:])
			in.Write(nal)
			want.Write([]byte{0, 0, 0, 1})
			want.Write(nal)
		}
		avc, idr, err := AVCToAnnexB(in.Bytes(), width)
		if err != nil || idr != wantIDR || !bytes.Equal(avc, want.Bytes()) {
			t.Fatalf("AVC width=%d, picks=%v, IDR=%t, err=%v", width, picks, idr, err)
		}
		generic, err := LengthPrefixedNALToAnnexB(in.Bytes(), width)
		if err != nil || !bytes.Equal(generic, want.Bytes()) {
			t.Fatalf("generic width=%d, picks=%v: %v", width, picks, err)
		}
	})
}

// Cross every length-prefix byte boundary that fits in a small valid test input.
func TestAnnexBLengthWidths(t *testing.T) {
	for _, size := range []int{254, 255, 256, 65535, 65536} {
		// H.264 filler_data_rbsp: one header, filler bytes, then rbsp_stop_one_bit.
		nal := bytes.Repeat([]byte{0xff}, size)
		nal[0] = 0x0c
		nal[size-1] = 0x80
		for _, width := range []int{1, 2, 4} {
			if uint64(size) >= uint64(1)<<(8*width) {
				continue
			}
			var length [4]byte
			binary.BigEndian.PutUint32(length[:], uint32(size))
			in := append(append([]byte{}, length[4-width:]...), nal...)
			out, idr, err := AVCToAnnexB(in, width)
			if err != nil || idr || len(out) != 4+size || !bytes.Equal(out[:4], []byte{0, 0, 0, 1}) || !bytes.Equal(out[4:], nal) {
				t.Fatalf("width=%d, size=%d, err=%v", width, size, err)
			}
		}
	}
}
