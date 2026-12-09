package diagnostic

import (
	"slices"
	"strings"
	"testing"

	"streamanalyzer/internal/hlsdelivery/m3u8"
)

func focusPlaylist(t *testing.T, body string) *m3u8.Playlist {
	t.Helper()
	pl, err := m3u8.Parse("#EXTM3U\n#EXT-X-TARGETDURATION:2\n" + body)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func TestHLSFocusModeAndCaptureBoundaries(t *testing.T) {
	report := Report{HLSFocus: &HLSFocus{}, HLS: &HLSMetrics{SegmentsCaptured: 1}, Manifest: Manifest{Observation: Observation{EndReason: "duration_limit"}}}
	read := func(body string) { report.HLSFocus.Window.observe(focusPlaylist(t, body)); refreshHLSFocus(&report) }
	want := func(code, mode string) {
		t.Helper()
		f := report.HLSFocus
		if f.Primary.Code != code || f.Window.Mode != mode {
			t.Fatalf("want %s/%s, got %+v", code, mode, *f)
		}
	}
	read("#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:2,\na.ts\n")
	want("short_window", "event")
	read("#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:2,\na.ts\n#EXTINF:2,\nb.ts\n#EXT-X-ENDLIST\n")
	want("ended", "event")
	report.HLSFocus = &HLSFocus{}
	read("#EXT-X-MEDIA-SEQUENCE:10\n#EXTINF:2,\na.ts\n")
	read("#EXT-X-MEDIA-SEQUENCE:14\n#EXTINF:2,\nb.ts\n")
	want("window_jump", "live")
	read("#EXT-X-MEDIA-SEQUENCE:12\n#EXTINF:2,\nc.ts\n")
	want("regression", "live")
	if report.HLSFocus.Window.Regressions != 1 || report.HLSFocus.Window.UnobservedWindows != 1 {
		t.Fatal(report.HLSFocus.Window)
	}
	report.HLSFocus = &HLSFocus{}
	read("#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:2,\na.ts\n#EXTINF:2,\nb.ts\n#EXT-X-ENDLIST\n")
	want("partial", "vod")
	if report.HLSFocus.Primary.State != "limited" || report.HLSFocus.Window.FirstUnavailable != nil {
		t.Fatal("budget cutoff must not invent an unavailable segment")
	}
}

func TestHLSFocusGroupsBySymptomNotFindingOrder(t *testing.T) {
	r := Report{HLS: &HLSMetrics{SegmentsCaptured: 4, AudioSegmentsCaptured: 2}, HLSFocus: &HLSFocus{Window: HLSWindow{Mode: "vod", Ended: true, Snapshots: 1, Segments: 2}},
		Findings: []Finding{
			{Code: "player_stall", ID: "F001", Message: "播放卡顿"},
			{Code: "hls_segment_fetch_failed", ID: "F002", Message: "分片没有取回", Evidence: []Event{{Rendition: hlsAudio}}},
			{Code: "hls_segment_fetch_failed", ID: "F003", Message: "分片没有取回", Evidence: []Event{{Rendition: hlsMain}}},
			{Code: "hls_no_media", ID: "F004", Message: "没有完整分片"},
		}}
	refreshHLSFocus(&r)
	f := r.HLSFocus
	if f.Primary.Code != "segment" || !slices.Equal(f.Primary.FindingIDs, []string{"F002", "F003"}) || len(f.Other) != 1 || f.Other[0].Code != "playback" || !strings.Contains(f.Scope, "2 / 2") {
		t.Fatalf("duplicate or out-of-scope finding: %+v", f)
	}
	r.Findings = nil
	r.PlayerNetwork = &PlayerNetworkReport{Requests: []PlayerNetworkRequest{
		{Number: 1, Kind: "key", Outcome: "canceled"},
		{Number: 2, Kind: "key", Outcome: "http_error", HTTPStatus: 403},
		{Number: 3, Kind: "key", Outcome: "complete", HTTPStatus: 200},
	}}
	refreshHLSFocus(&r)
	if f.Primary.Code != "playback_request" || !strings.Contains(f.Primary.Evidence, "#2") || !strings.Contains(f.Primary.Evidence, "HTTP 403") {
		t.Fatalf("actual playback request was masked by independent capture: %+v", f)
	}
}
