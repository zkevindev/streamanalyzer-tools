package diagnostic

import "reflect"

// Offsets are relative to the player session's monotonic start, not the media PTS,
// wall clock or independent Go capture. Only categorical and numeric data is stored.
type HLSPlayback struct {
	Library string             `json:"library"`
	Loads   []HLSPlaybackLoad  `json:"loads"`
	Samples []HLSPlaybackPoint `json:"samples"`
	Dropped int                `json:"dropped"`
}

type HLSPlaybackLoad struct {
	Track    string       `json:"track"`
	SN       int64        `json:"sn"`
	Level    int          `json:"level"`
	Part     *int         `json:"part,omitempty"`
	StartMS  int64        `json:"start_ms"`
	FirstMS  *int64       `json:"first_ms,omitempty"`
	EndMS    int64        `json:"end_ms"`
	Bytes    int64        `json:"bytes"`
	Pipeline *HLSPipeline `json:"pipeline,omitempty"`
}

type HLSPipeline struct {
	ParseStart  *int64 `json:"parse_start_ms,omitempty"`
	ParseEnd    *int64 `json:"parse_end_ms,omitempty"`
	BufferStart *int64 `json:"buffer_start_ms,omitempty"`
	BufferEnd   int64  `json:"buffer_end_ms"`
}

type HLSPlaybackPoint struct {
	AtMS         int64  `json:"at_ms"`
	Mode         string `json:"mode"`
	PlayingLevel *int   `json:"playing_level,omitempty"`
	VariantBPS   *int64 `json:"variant_bps,omitempty"`
	EstimateBPS  *int64 `json:"estimate_bps,omitempty"`
	LatencyMS    *int64 `json:"latency_ms,omitempty"`
	TargetMS     *int64 `json:"target_ms,omitempty"`
}

func validHLSPlayback(p *HLSPlayback, r PlayerRecording) bool {
	if p == nil {
		// V5 identifies the HLS playback evidence envelope. A generic player
		// recording without that evidence retains its original V1–V4 schema.
		return r.Version < 5
	}
	if r.Version != 5 || r.Engine != "hlsjs" || r.Source != "independent_pull" || p.Library != "1.7.5" || len(p.Loads) > 192 || len(p.Samples) > 180 || p.Dropped < 0 || p.Dropped > 1000000000 {
		return false
	}
	between := func(v *int64, lo, hi int64) bool { return v == nil || (*v >= lo && *v <= hi) }
	for _, l := range p.Loads {
		if (l.Track != "main" && l.Track != "audio") || l.SN < 0 || l.SN > 1<<53-1 || l.Level < 0 || l.Level > 65535 || (l.Part != nil && (*l.Part < 0 || *l.Part > 65535)) || l.StartMS < 0 || l.EndMS < l.StartMS || l.EndMS > r.ElapsedMS || !between(l.FirstMS, l.StartMS, l.EndMS) || l.Bytes <= 0 || l.Bytes > 1<<40 {
			return false
		}
		if t := l.Pipeline; t != nil {
			if t.BufferEnd < l.StartMS || t.BufferEnd > r.ElapsedMS || !between(t.ParseStart, l.StartMS, t.BufferEnd) || !between(t.ParseEnd, l.StartMS, t.BufferEnd) || !between(t.BufferStart, l.StartMS, t.BufferEnd) || (t.ParseStart != nil && t.ParseEnd != nil && *t.ParseStart > *t.ParseEnd) {
				return false
			}
		}
	}
	last := int64(-1)
	for _, s := range p.Samples {
		if s.AtMS <= last || s.AtMS > r.ElapsedMS || (s.Mode != "live" && s.Mode != "vod") || (s.PlayingLevel != nil && (*s.PlayingLevel < 0 || *s.PlayingLevel > 65535)) || (s.VariantBPS != nil && s.PlayingLevel == nil) || !between(s.VariantBPS, 1, 1<<44) || !between(s.EstimateBPS, 1, 1<<44) || !between(s.LatencyMS, 1, 1<<43) || !between(s.TargetMS, 1, 1<<43) || (s.Mode != "live" && (s.LatencyMS != nil || s.TargetMS != nil)) {
			return false
		}
		last = s.AtMS
	}
	return true
}

// Load identity and download metrics are immutable. Buffer completion can arrive
// in a later heartbeat. Compare values, not decoded pointer identities.
func hlsPlaybackExtends(old, next *HLSPlayback) bool {
	if old == nil {
		return true
	}
	if next == nil || old.Library != next.Library || next.Dropped < old.Dropped || len(next.Loads) < len(old.Loads) || len(next.Samples) < len(old.Samples) {
		return false
	}
	for i, a := range old.Loads {
		b := next.Loads[i]
		if a.Pipeline == nil {
			b.Pipeline = nil
		}
		if !reflect.DeepEqual(a, b) {
			return false
		}
	}
	for i, a := range old.Samples {
		if !reflect.DeepEqual(a, next.Samples[i]) {
			return false
		}
	}
	return true
}
