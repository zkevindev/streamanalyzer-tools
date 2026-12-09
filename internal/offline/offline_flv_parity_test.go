package offline

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"streamanalyzer/internal/models"
	"streamanalyzer/internal/rtmpraw"
)

// A local H.264/AAC FLV can be supplied for experiments; the default is an in-tree simulator recording.
func flvFixture() string {
	if name := os.Getenv("STREAMANALYZER_BENCH_FLV"); name != "" {
		return name
	}
	return filepath.Join("..", "simulator", "mediasource", "fixtures", "regular.flv")
}

func BenchmarkOfflineFLV(b *testing.B) {
	file := flvFixture()
	st, err := os.Stat(file)
	if err != nil {
		b.Fatal(err)
	}
	dir := b.TempDir()
	m := NewManager(dir)
	b.SetBytes(st.Size())
	b.ReportAllocs()
	for b.Loop() {
		s := &models.OfflineSummary{}
		if err := m.runFLV(&models.OfflineTask{InputPath: file}, dir, s); err != nil {
			b.Fatal(err)
		}
		if len(s.Flows) != 1 || s.Flows[0].Error != "" || s.Flows[0].Profile == nil || s.Flows[0].Profile.VideoFrames == 0 || s.Flows[0].AudioPath == "" {
			b.Fatal("missing media report")
		}
	}
}

// Rewrap the existing audio/video messages in a short local FLV as RTMP type-0 messages.
// No server or handshake. All fixture media timestamps fit in 24 bits.
func remuxTestFLV(t *testing.T, media []byte) []byte {
	t.Helper()
	if len(media) < 13 || string(media[:3]) != "FLV" {
		t.Fatal("fixture is not FLV")
	}
	pos := int(binary.BigEndian.Uint32(media[5:9])) + 4
	var out bytes.Buffer
	for pos < len(media) {
		if len(media)-pos < 15 {
			t.Fatal("incomplete fixture tag")
		}
		h := media[pos : pos+11]
		size := int(h[1])<<16 | int(h[2])<<8 | int(h[3])
		pos += 11
		if len(media)-pos < size+4 || h[7] != 0 || h[4] == 0xff && h[5] == 0xff && h[6] == 0xff {
			t.Fatal("unsupported fixture tag length/timestamp")
		}
		data := media[pos : pos+size]
		pos += size + 4
		if h[0] != 8 && h[0] != 9 {
			continue
		}
		out.Write([]byte{4, h[4], h[5], h[6], h[1], h[2], h[3], h[0], 1, 0, 0, 0})
		for len(data) > 0 {
			n := min(128, len(data))
			out.Write(data[:n])
			data = data[n:]
			if len(data) > 0 {
				out.WriteByte(0xc4)
			}
		}
	}
	return out.Bytes()
}

func TestOfflineFLVParity(t *testing.T) {
	src := flvFixture()
	dir := t.TempDir()
	s := &models.OfflineSummary{}
	if err := NewManager(dir).runFLV(&models.OfflineTask{InputPath: src}, dir, s); err != nil {
		t.Fatal(err)
	}
	if len(s.Flows) != 1 || s.Flows[0].Profile == nil {
		t.Fatal("missing FLV report")
	}
	flow := &s.Flows[0]
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	source, v, a := read(src), read(flow.VideoPath), read(flow.AudioPath)
	if len(v) == 0 || len(a) == 0 || flow.PayloadBytes != len(v)+len(a) {
		t.Fatalf("reported %d bytes, exported %d + %d", flow.PayloadBytes, len(v), len(a))
	}
	var video, audio bytes.Buffer
	frames := 0
	r, err := rtmpraw.ParseRTMPRaw(bytes.NewReader(remuxTestFLV(t, source)), rtmpraw.Options{}, rtmpraw.Output{
		VideoWriter: &video, AudioWriter: &audio, OnFrame: func(f rtmpraw.FrameInfo) {
			if frames < len(flow.FrameDetails) {
				g := flow.FrameDetails[frames]
				if g.MediaType != f.MediaType || g.DTS != f.DTS || g.PTS != f.PTS || g.CTS != f.CTS || g.StreamOffset != f.StreamOffset || g.StreamLen != f.StreamLen {
					t.Fatalf("FLV and RTMP timing/offset differ at frame %d", frames)
				}
			}
			frames++
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if frames != flow.Profile.FrameTotal || r.VideoCodec != flow.VideoCodec || r.AudioCodec != flow.AudioCodec || !bytes.Equal(video.Bytes(), v) || !bytes.Equal(audio.Bytes(), a) {
		t.Fatal("RTMP and FLV extracted different frames, codecs or bytes")
	}
	flow.RawPath = filepath.Base(flow.RawPath)
	flow.VideoPath = filepath.Base(flow.VideoPath)
	flow.AudioPath = filepath.Base(flow.AudioPath)
	report, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("SHA256 report=%x video=%x audio=%x", sha256.Sum256(report), sha256.Sum256(v), sha256.Sum256(a))

	t.Run("ffprobe", func(t *testing.T) {
		probe, err := exec.LookPath("ffprobe")
		if err != nil {
			t.Skip("ffprobe not installed")
		}
		out, err := exec.CommandContext(t.Context(), probe, "-v", "error", "-protocol_whitelist", "file", "-show_entries", "stream=time_base:packet=codec_type,dts,pts", "-of", "json", src).Output()
		if err != nil {
			t.Fatal(err)
		}
		var p struct {
			Streams []struct {
				TimeBase string `json:"time_base"`
			}
			Packets []struct {
				Media    string `json:"codec_type"`
				DTS, PTS int64
			}
		}
		if err := json.Unmarshal(out, &p); err != nil {
			t.Fatal(err)
		}
		for _, stream := range p.Streams {
			if stream.TimeBase != "1/1000" {
				t.Fatalf("fixture time base %q", stream.TimeBase)
			}
		}
		if len(p.Packets) != frames || len(flow.FrameDetails) != min(frames, maxStoredFrames) {
			t.Fatalf("%d probe packets, %d total frames, %d retained details", len(p.Packets), frames, len(flow.FrameDetails))
		}
		for i, g := range flow.FrameDetails {
			q := p.Packets[i]
			if q.Media != g.MediaType || q.DTS != g.DTS || q.PTS != g.PTS || q.PTS-q.DTS != g.CTS {
				t.Fatalf("frame %d: probe=%+v, report=%+v", i, q, g)
			}
		}
	})
}
