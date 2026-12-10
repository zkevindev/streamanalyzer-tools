package appserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"streamanalyzer/internal/diagnostic"
	"streamanalyzer/internal/simulator/hlsorigin"
)

// Exercise the application API, not just a view populated with invented metrics.
// The origin serves authored playlists and the simulator's real 2-second H.264/AAC TS.
func TestHLSFocusWorkbench(t *testing.T) {
	app := testDiagnosticServer(t, t.TempDir())
	const simulator = "/api/simulators/hls"
	source := decodeDiagnostic[hlsorigin.Status](t, diagnosticRequest(t, app, "POST", simulator+"/start", 201, []byte(`{"mode":"normal"}`)))
	clip := diagnosticRequest(t, app, "GET", strings.Replace(source.Playlist, "playlist.m3u8", "segment-01.ts", 1), 200, nil)
	var updates atomic.Int32
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		if strings.HasSuffix(key, ".ts") {
			if strings.HasSuffix(key, "absent.ts") {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write(clip)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		header := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n"
		switch key {
		case "movie", "missing":
			end := "two.ts"
			if key == "missing" {
				end = "absent.ts"
			}
			fmt.Fprintf(w, "%s#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:0\n#EXTINF:2,\none.ts\n#EXTINF:2,\n%s\n#EXT-X-ENDLIST\n", header, end)
		case "live", "short", "frozen":
			start := 10
			if key == "live" {
				start += int(updates.Add(1)) - 1
			}
			fmt.Fprintf(w, "%s#EXT-X-MEDIA-SEQUENCE:%d\n", header, start)
			for idx := start; idx < start+3; idx++ {
				fmt.Fprintf(w, "#EXTINF:2,\n%d.ts\n", idx)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer origin.Close()
	const api = "/api/diagnostics"
	ids := map[string]string{}
	for _, tc := range []struct {
		path, mode, code, state string
		seconds                 int
	}{
		{"movie", "vod", "complete", "observed", 2}, {"missing", "vod", "segment", "problem", 2}, {"gone", "unknown", "playlist", "problem", 1},
		{"live", "live", "advancing", "observed", 3}, {"short", "live", "short_window", "limited", 1}, {"frozen", "live", "publication", "problem", 8},
	} {
		body, _ := json.Marshal(diagnostic.SampleRequest{Protocol: "hls", URL: origin.URL + "/" + tc.path, Seconds: tc.seconds})
		j := decodeDiagnostic[diagnostic.Run](t, diagnosticRequest(t, app, "POST", api+"/runs", 202, body))
		if tc.seconds > 5 {
			time.Sleep(time.Duration(tc.seconds-4) * time.Second)
		}
		path := api + "/runs/" + j.ID
		detail := waitDiagnostic(t, app, path)
		if detail.Report == nil || detail.Report.HLSFocus == nil {
			t.Fatalf("%s: no focus: %+v", tc.path, detail)
		}
		f := detail.Report.HLSFocus
		if f.Window.Mode != tc.mode || f.Primary.Code != tc.code || f.Primary.State != tc.state || f.Primary.Next == "" || f.Primary.Evidence == "" {
			t.Fatalf("%s got %+v", tc.path, f)
		}
		if tc.path == "missing" && (f.Window.FirstUnavailable == nil || f.Window.FirstUnavailable.StartMS != 2000 || f.Window.FirstUnavailable.EndMS != 4000 || f.Window.FirstUnavailable.Sequence != 1 || len(f.Primary.FindingIDs) != 1 || !strings.Contains(f.Primary.Next, "已发布或已清理")) {
			t.Fatalf("missing incorrect seek interval/ID: %+v", f)
		}
		if tc.path == "movie" && (f.Window.DurationMS == nil || *f.Window.DurationMS != 4000 || f.Window.FirstEdge == nil || *f.Window.FirstEdge != 1) {
			t.Fatalf("incorrect VOD coverage: %+v", f)
		}
		r := decodeDiagnostic[diagnostic.Report](t, diagnosticRequest(t, app, "GET", path+"/report.json", 200, nil))
		html := string(diagnosticRequest(t, app, "GET", path+"/report.html", 200, nil))
		if !reflect.DeepEqual(r.HLSFocus, f) || !strings.Contains(html, `<details id="hls-raw"><summary>`) || !strings.Contains(html, f.Primary.Title) || strings.Index(html, f.Primary.Title) > strings.Index(html, "采样概况") {
			t.Fatalf("HTML/JSON disagrees on %s", tc.path)
		}
		if tc.path == "missing" {
			b := diagnosticRequest(t, app, "GET", path+"/evidence.zip", 200, nil)
			imported := decodeDiagnostic[diagnostic.Run](t, diagnosticRequest(t, app, "POST", api+"/import", 201, b))
			replay := waitDiagnostic(t, app, api+"/runs/"+imported.ID)
			if replay.Report == nil || !reflect.DeepEqual(f, replay.Report.HLSFocus) {
				t.Fatal("archive did not reproduce the triage")
			}
		}
		ids[tc.path] = j.ID
	}
	if os.Getenv("STREAMANALYZER_HLS_UI") == "1" {
		args, _ := json.Marshal(ids)
		cmd := exec.CommandContext(t.Context(), "node", "testdata/hls_focus_ui.cjs", app.URL(), string(args))
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Chrome: %v\n%s", err, data)
		} else {
			t.Log(string(data))
		}
	}
}
