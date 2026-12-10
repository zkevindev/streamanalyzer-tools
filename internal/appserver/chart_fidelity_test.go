package appserver

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	"streamanalyzer/internal/diagnostic"
	"streamanalyzer/internal/simulator/hlsorigin"
	"streamanalyzer/internal/simulator/mediasource"
)

func TestDiagnosticChartFidelityChromium(t *testing.T) {
	if os.Getenv("STREAMANALYZER_CHART_UI") != "1" {
		t.Skip("set STREAMANALYZER_CHART_UI=1 to run Chromium against local sources")
	}
	app := testDiagnosticServer(t, t.TempDir())
	root := "/api/diagnostics/runs"
	cases := map[string]string{}
	capture := func(key, proto, url string, seconds int) diagnostic.Detail {
		data, _ := json.Marshal(diagnostic.SampleRequest{Protocol: proto, URL: url, Seconds: seconds})
		run := decodeDiagnostic[diagnostic.Run](t, diagnosticRequest(t, app, "POST", root, http.StatusAccepted, data))
		path := root + "/" + run.ID
		if seconds > 5 {
			time.Sleep(time.Duration(seconds-4) * time.Second)
		}
		d := waitDiagnostic(t, app, path)
		if d.Report == nil || d.ThroughputSplit == nil {
			t.Fatalf("%s: no report/view", key)
		}
		zip := diagnosticRequest(t, app, "GET", path+"/evidence.zip", 200, nil)
		replay := decodeDiagnostic[diagnostic.Run](t, diagnosticRequest(t, app, "POST", "/api/diagnostics/import", 201, zip))
		rd := waitDiagnostic(t, app, root+"/"+replay.ID)
		if rd.Report == nil || !reflect.DeepEqual(d.ThroughputSplit, rd.ThroughputSplit) || !reflect.DeepEqual(d.Report.Throughput, rd.Report.Throughput) || !reflect.DeepEqual(d.Report.RTSPPackets, rd.Report.RTSPPackets) {
			t.Fatal(key + ": changed after offline import")
		}
		cases[key] = replay.ID
		return d
	}
	rs := decodeDiagnostic[mediasource.RTSPStatus](t, diagnosticRequest(t, app, "POST", "/api/simulators/rtsp/start", 201, []byte(`{"fault":"rtp_drop","drop_every":13}`)))
	rt := capture("rtsp", "rtsp", rs.URL, 7)
	if p := rt.Report.RTSPPackets; p == nil || p.Truncated < 1 || len(p.Tracks) < 2 {
		t.Fatalf("RTSP fixture did not retain a bounded, multi-track packet sample")
	}
	diagnosticRequest(t, app, "POST", "/api/simulators/rtsp/stop", 200, nil)
	for _, tc := range []struct{ key, cfg string }{{"mux", `{"mode":"delay","segment":3,"delay_ms":600}`}, {"separate", `{"mode":"audio"}`}} {
		hs := decodeDiagnostic[hlsorigin.Status](t, diagnosticRequest(t, app, "POST", "/api/simulators/hls/start", 201, []byte(tc.cfg)))
		d := capture(tc.key, "hls", app.URL()+hs.Playlist, 2)
		if !d.ThroughputSplit.FirstObserved || d.ThroughputSplit.SecondObserved != (tc.key == "separate") {
			t.Fatalf("%s: wrong rendition availability: %+v", tc.key, d.ThroughputSplit)
		}
		diagnosticRequest(t, app, "POST", "/api/simulators/hls/stop", 200, nil)
	}
	ts := decodeDiagnostic[mediasource.Status](t, diagnosticRequest(t, app, "POST", "/api/simulators/media/start", 201, []byte(`{"protocol":"http-ts","fault":"normal"}`)))
	capture("ts", "http-ts", app.URL()+ts.URL, 2)
	diagnosticRequest(t, app, "POST", "/api/simulators/media/stop", 200, nil)
	keys, _ := json.Marshal(cases)
	b, e := exec.CommandContext(t.Context(), "node", "testdata/chart_fidelity.cjs", app.URL(), string(keys)).CombinedOutput()
	if e != nil {
		t.Fatalf("%v: %s", e, b)
	}
	t.Log(string(b))
}
