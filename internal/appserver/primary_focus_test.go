package appserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"streamanalyzer/internal/diagnostic"
	"streamanalyzer/internal/simulator/mediasource"
	"streamanalyzer/internal/simulator/whep"
)

func TestDiagnosticPrimaryWorkbench(t *testing.T) {
	app := testDiagnosticServer(t, t.TempDir())
	const root = "/api/diagnostics/runs"
	var ids []string
	capture := func(proto, url, code string) {
		t.Helper()
		body, _ := json.Marshal(diagnostic.SampleRequest{Protocol: proto, URL: url, Seconds: 2})
		j := decodeDiagnostic[diagnostic.Run](t, diagnosticRequest(t, app, "POST", root, 202, body))
		path := root + "/" + j.ID
		d := waitDiagnostic(t, app, path)
		if d.Report == nil || d.PrimaryFocus == nil || d.PrimaryFocus.Code != code || d.PrimaryFocus.State != "problem" || len(d.PrimaryFocus.FindingIDs) != 1 {
			t.Fatalf("%s want %s, got %+v; report=%v", proto, code, d.PrimaryFocus, d.Report != nil)
		}
		found := false
		for _, f := range d.Report.Findings {
			if f.ID == d.PrimaryFocus.FindingIDs[0] && f.Code == code {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s missing evidence link", proto)
		}
		raw := diagnosticRequest(t, app, "GET", path+"/report.json", 200, nil)
		if bytes.Contains(raw, []byte("primary_focus")) {
			t.Fatal("persisted view field")
		}
		html := string(diagnosticRequest(t, app, "GET", path+"/report.html", 200, nil))
		if !strings.Contains(html, `href="#`+d.PrimaryFocus.FindingIDs[0]+`"`) || !strings.Contains(html, d.PrimaryFocus.Title) {
			t.Fatal(proto + " HTML doesn't link the primary")
		}
		for _, f := range d.Report.Findings {
			if !strings.Contains(html, `id="`+f.ID+`"`) {
				t.Fatal("lost " + f.ID)
			}
		}
		b := diagnosticRequest(t, app, "GET", path+"/evidence.zip", 200, nil)
		id := decodeDiagnostic[diagnostic.Run](t, diagnosticRequest(t, app, "POST", "/api/diagnostics/import", 201, b)).ID
		replay := waitDiagnostic(t, app, root+"/"+id)
		if replay.Report == nil || !reflect.DeepEqual(d.PrimaryFocus, replay.PrimaryFocus) || !reflect.DeepEqual(d.Report.Findings, replay.Report.Findings) {
			t.Fatalf("%s differed on replay: %+v -> %+v", proto, d.PrimaryFocus, replay.PrimaryFocus)
		}
		ids = append(ids, id)
	}
	rs := decodeDiagnostic[mediasource.RTSPStatus](t, diagnosticRequest(t, app, "POST", "/api/simulators/rtsp/start", 201, []byte(`{"fault":"rtp_drop","drop_every":5}`)))
	capture("rtsp", rs.URL, "rtsp_sequence_gap")
	diagnosticRequest(t, app, "POST", "/api/simulators/rtsp/stop", 200, nil)
	ws := decodeDiagnostic[whep.Status](t, diagnosticRequest(t, app, "POST", "/api/simulators/whep/start", 201, []byte(`{"mode":"auth_401"}`)))
	capture("whep", app.URL()+ws.Endpoint, "whep_signaling_failed")
	diagnosticRequest(t, app, "POST", "/api/simulators/whep/stop", 200, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("/denied.flv", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	mux.HandleFunc("/index.mpd", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/dash+xml")
		fmt.Fprint(w, `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static" mediaPresentationDuration="PT3S" minBufferTime="PT1S"><Period><AdaptationSet mimeType="video/mp4" contentType="video"><SegmentTemplate timescale="1" media="gone-$Number$.m4s" startNumber="1"><SegmentTimeline><S t="0" d="1"/><S t="2" d="1"/></SegmentTimeline></SegmentTemplate><Representation id="v" bandwidth="50000" codecs="avc1.4d401f"/></AdaptationSet></Period></MPD>`)
	})
	f := httptest.NewServer(mux)
	defer f.Close()
	capture("dash", f.URL+"/index.mpd", "dash_segment_http_error")
	capture("http-flv", f.URL+"/denied.flv", "http_status")
	if os.Getenv("STREAMANALYZER_PRIMARY_UI") == "1" {
		j, _ := json.Marshal(ids)
		b, e := exec.CommandContext(t.Context(), "node", "testdata/primary_focus.cjs", app.URL(), string(j)).CombinedOutput()
		if e != nil {
			t.Fatalf("Chromium: %v: %s", e, b)
		}
		t.Log(string(b))
	}
}
