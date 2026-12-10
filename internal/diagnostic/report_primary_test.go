package diagnostic

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDiagnosticPrimaryRuleEvidence(t *testing.T) {
	for _, tc := range []struct{ proto, other, primary, failure, title string }{
		{ProtocolRTSP, "rtsp_no_rtp", "rtsp_capture_failed", "rtsp_auth_error", "认证未通过"},
		{ProtocolWHEP, "whep_no_media", "whep_dtls_failed", "", "DTLS"},
		{ProtocolRTMP, "no_media", "connection_rtmp_error", "", "RTMP"},
		{ProtocolHTTPFLV, "no_media", "connection_http_status", "", "HTTP"},
		{ProtocolDASH, "dash_timeline_gap", "dash_segment_http_error", "", "DASH 分片"},
		{ProtocolRTPTS, "rtp_sequence_gap", "ts_sync_loss", "", "传输包结构"},
		{ProtocolUDPTS, "ts_pcr_gap", "ts_continuity_error", "", "连续计数"},
		{ProtocolHTTPTS, "ts_pcr_gap", "future_code", "", "原始记录"},
	} {
		t.Run(tc.proto, func(t *testing.T) {
			r := Report{Manifest: Manifest{Protocol: tc.proto, Observation: Observation{FailureCode: tc.failure, HTTPStatus: 403}}, Findings: []Finding{{ID: "F017", Code: tc.other, Severity: "warn", Message: "DTLS 测试文本不是分类依据"}, {ID: "F909", Code: tc.primary, Severity: "error", Message: "原始记录", NextCheck: "复核原始记录"}}}
			if tc.proto == ProtocolWHEP {
				r.Findings[0].Severity = "error"
				r.Findings[1].Severity = "warn"
			} // Known prerequisite before downstream non-arrival.
			before, _ := json.Marshal(r)
			f := primaryForDisplay(r)
			if f.State != "problem" || f.Code != tc.primary || !strings.Contains(f.Title, tc.title) || (tc.primary != "future_code" && f.Evidence != r.Findings[1].Message) || f.Next == "" || len(f.FindingIDs) != 1 || f.FindingIDs[0] != "F909" {
				t.Fatalf("%+v", f)
			}
			if tc.proto == ProtocolHTTPFLV && !strings.Contains(f.Next, "凭据") {
				t.Fatal(f.Next)
			}
			var w bytes.Buffer
			if e := RenderHTML(&w, r, nil, ""); e != nil {
				t.Fatal(e)
			}
			for _, item := range []string{f.Title, `id="primary-focus"`, `href="#F909"`, `<details id="other-rules">`, `id="F017"`, `id="F909"`} {
				if !strings.Contains(w.String(), item) {
					t.Fatal("missing " + item)
				}
			}
			after, _ := json.Marshal(r)
			if !bytes.Equal(before, after) || bytes.Contains(after, []byte("primary_focus")) {
				t.Fatal("view mutated report")
			}
		})
	}
}

func TestDiagnosticPrimaryScope(t *testing.T) {
	r := Report{Manifest: Manifest{Protocol: ProtocolRTSPS, Observation: Observation{ElapsedMS: 1100, EndReason: "duration_limit"}}, RTSP: &RTSPMetrics{RTPPackets: 14}}
	if p := primaryForDisplay(r); p.Code != "received" || p.State != "observed" || !strings.Contains(p.Evidence, "14") {
		t.Fatal(p)
	}
	for _, reason := range []string{"eof", "size_limit", "timeline_limit", "rtsp_error", "canceled", "stopped", "", "future_end"} {
		r.Manifest.Observation.EndReason = reason
		if p := primaryForDisplay(r); p.State != "limited" || p.Evidence == "" {
			t.Fatal(reason, p)
		}
	}
	r.Manifest.Observation.EndReason = "duration_limit"
	r.Manifest.Observation.FailureCode = "rtsp_error"
	if p := primaryForDisplay(r); p.State != "limited" {
		t.Fatal(p)
	}
	r.Manifest.Observation.FailureCode = ""
	r.RTSP.RTPPackets = 0
	if p := primaryForDisplay(r); p.Code != "insufficient" {
		t.Fatal(p)
	}
	r.Findings = []Finding{{ID: "F017", Code: "rtsp_analysis_limited", Severity: "info", Message: "无法解析部分轨道"}}
	if p := primaryForDisplay(r); p.State != "limited" || p.FindingIDs[0] != "F017" {
		t.Fatal(p)
	}
	r.Manifest.Protocol = ProtocolHLS
	if p := primaryForDisplay(r); p != nil {
		t.Fatal("duplicate HLS conclusion", p)
	}
}

func TestDiagnosticPrimaryWHEPEndReasons(t *testing.T) {
	for _, reason := range []string{"http_error", "connect_error", "stopped", "stream_error"} {
		if protocolEndReasonText(ProtocolWHEP, reason) == "" || protocolEndReasonText(ProtocolRTSP, reason) != "" {
			t.Fatal(reason)
		}
	}
	if protocolEndReasonText(ProtocolWHEP, "unexpected_end") != "" {
		t.Fatal("unknown end reason accepted")
	}
}
