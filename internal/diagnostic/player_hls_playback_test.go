package diagnostic

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func playbackPtr[T any](v T) *T { return &v }

func playbackFixture() PlayerRecording {
	return PlayerRecording{Version: 5, Engine: "hlsjs", Source: "independent_pull", StartedAt: time.Now().UTC(), ElapsedMS: 2000,
		HLSPlayback: &HLSPlayback{Library: "1.7.5", Loads: []HLSPlaybackLoad{{Track: "main", SN: 10, Part: playbackPtr(0), Level: 1, StartMS: 200, FirstMS: playbackPtr(int64(450)), EndMS: 700, Bytes: 800}}, Samples: []HLSPlaybackPoint{{AtMS: 100, Mode: "live", PlayingLevel: playbackPtr(0), TargetMS: playbackPtr(int64(1500))}}}}
}

func TestHLSPlaybackRecordingBoundsAndMeaning(t *testing.T) {
	r := playbackFixture()
	if err := validatePlayerRecording(r, r.StartedAt); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*PlayerRecording){
		"native":      func(r *PlayerRecording) { r.Engine = "native-hls" },
		"old":         func(r *PlayerRecording) { r.Version = 4 },
		"capture":     func(r *PlayerRecording) { r.Source = "same_capture" },
		"vod_latency": func(r *PlayerRecording) { r.HLSPlayback.Samples[0].Mode = "vod" },
		"sentinel":    func(r *PlayerRecording) { r.HLSPlayback.Samples[0].TargetMS = playbackPtr(int64(0)) },
		"declared_without_level": func(r *PlayerRecording) {
			s := &r.HLSPlayback.Samples[0]
			s.PlayingLevel = nil
			s.VariantBPS = playbackPtr(int64(40))
		},
		"unordered": func(r *PlayerRecording) {
			r.HLSPlayback.Samples = append(r.HLSPlayback.Samples, r.HLSPlayback.Samples[0])
		},
		"time":          func(r *PlayerRecording) { r.HLSPlayback.Loads[0].FirstMS = playbackPtr(int64(800)) },
		"pipeline":      func(r *PlayerRecording) { r.HLSPlayback.Loads[0].Pipeline = &HLSPipeline{BufferEnd: 4000} },
		"rows":          func(r *PlayerRecording) { r.HLSPlayback.Loads = make([]HLSPlaybackLoad, 193) },
		"channel":       func(r *PlayerRecording) { r.HLSPlayback.Loads[0].Track = "subtitle" },
		"library":       func(r *PlayerRecording) { r.HLSPlayback.Library = "unknown" },
		"negative_part": func(r *PlayerRecording) { r.HLSPlayback.Loads[0].Part = playbackPtr(-1) },
	} {
		t.Run(name, func(t *testing.T) {
			r := playbackFixture()
			change(&r)
			if !errors.Is(validatePlayerRecording(r, r.StartedAt), ErrInvalid) {
				t.Fatal("accepted invalid playback telemetry")
			}
		})
	}
	r.HLSPlayback = nil
	r.Engine = "native-hls"
	r.Version = 4
	if err := validatePlayerRecording(r, r.StartedAt); err != nil || analyzePlayer(r, Observation{StartedAt: r.StartedAt}).HLSPlayback != nil {
		t.Fatalf("legacy/native manufactured telemetry: %v", err)
	}
}

func TestHLSPlaybackHeartbeatImmutableExceptBufferCompletion(t *testing.T) {
	old := playbackFixture()
	old.Events = []PlayerEvent{{AtMS: 100, Kind: "level_switch", Level: playbackPtr(0), Bandwidth: playbackPtr(int64(1400000))}}
	b, e := json.Marshal(old)
	if e != nil {
		t.Fatal(e)
	}
	var next PlayerRecording
	if e = json.Unmarshal(b, &next); e != nil {
		t.Fatal(e)
	}
	if !equalPlayerEvents(old.Events, next.Events) || !hlsPlaybackExtends(old.HLSPlayback, next.HLSPlayback) {
		t.Fatal("decoded optional pointers changed event identity")
	}
	next.HLSPlayback.Loads[0].Pipeline = &HLSPipeline{BufferEnd: 900}
	if !hlsPlaybackExtends(old.HLSPlayback, next.HLSPlayback) || hlsPlaybackExtends(next.HLSPlayback, old.HLSPlayback) {
		t.Fatal("buffer completion must extend, never erase")
	}
	*next.HLSPlayback.Loads[0].FirstMS++
	if hlsPlaybackExtends(old.HLSPlayback, next.HLSPlayback) {
		t.Fatal("earlier first byte changed")
	}
	*next.Events[0].Level = 1
	if equalPlayerEvents(old.Events, next.Events) {
		t.Fatal("earlier level changed")
	}
}
func TestHLSPlaybackHTMLVODAndOfflineBounds(t *testing.T) {
	r := playbackFixture()
	s := &r.HLSPlayback.Samples[0]
	s.Mode = "vod"
	s.TargetMS = nil
	var out bytes.Buffer
	if e := RenderHTML(&out, Report{Player: analyzePlayer(r, Observation{StartedAt: r.StartedAt}), Manifest: Manifest{Protocol: ProtocolHLS}}, nil, ""); e != nil {
		t.Fatal(e)
	}
	if strings.Contains(out.String(), "距直播边缘当前 / 目标延时") || !strings.Contains(out.String(), "P0") || !strings.Contains(out.String(), "hls.js 1.7.5") {
		t.Fatal("offline VOD part or latency misrepresented")
	}
	p := r.HLSPlayback
	l := p.Loads[0]
	l.Pipeline = &HLSPipeline{ParseStart: playbackPtr(int64(100000)), ParseEnd: playbackPtr(int64(100000)), BufferStart: playbackPtr(int64(100000)), BufferEnd: 325000}
	p.Loads = make([]HLSPlaybackLoad, 192)
	for i := range p.Loads {
		p.Loads[i] = l
	}
	p.Samples = make([]HLSPlaybackPoint, 180)
	for i := range p.Samples {
		p.Samples[i] = *s
	}
	data, _ := json.Marshal(p)
	if len(data) > 96<<10 {
		t.Fatalf("telemetry alone takes %d bytes of the existing 512KiB limit", len(data))
	}
}

func TestHLSPlaybackMaximaPreservedOnlyInsidePlayer(t *testing.T) {
	r := playbackFixture()
	got := analyzePlayer(r, Observation{StartedAt: r.StartedAt.Add(-300 * time.Millisecond)})
	if got.StartOffsetMS != 300 || !reflect.DeepEqual(got.HLSPlayback, r.HLSPlayback) {
		t.Fatal("player-relative clock converted twice")
	}
}

func TestPlayerRecordingV5RequiresHLSPlaybackEvidence(t *testing.T) {
	if validHLSPlayback(nil, PlayerRecording{Version: 5}) {
		t.Fatal("V5 unexpectedly accepted without HLS playback evidence")
	}
	if !validHLSPlayback(nil, PlayerRecording{Version: 4}) {
		t.Fatal("legacy recording without HLS playback evidence should remain valid")
	}
}
