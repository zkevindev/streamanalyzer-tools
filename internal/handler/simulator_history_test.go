package handler

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"streamanalyzer/internal/simulator/history"
)

func TestSimulatorHistoryPersistsAndReturnsSummaries(t *testing.T) {
	dir := t.TempDir()
	open := func() *gin.Engine {
		r := gin.New()
		RegisterSimulatorHistoryRoutes(r, history.NewFileStore(dir))
		return r
	}
	r := open()
	call := func(method, query, body string, status int, output any) {
		t.Helper()
		request := httptest.NewRequest(method, "http://127.0.0.1/api/simulators/runs"+query, strings.NewReader(body))
		request.RemoteAddr = "127.0.0.1:45456"
		response := httptest.NewRecorder()
		r.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, query, response.Code, response.Body)
		}
		if output != nil {
			if err := json.Unmarshal(response.Body.Bytes(), output); err != nil {
				t.Fatal(err)
			}
		}
	}
	const early = `{"preset":{"version":1,"name":"UDP 源端口","scenario":"rtsp-source_port"},"started_at":"2026-11-20T00:00:00.000Z","passed":true,"detail":"通过","elapsed_ms":95,"evidence":{"udp":{"id":"22222222222222222222222222222222"}}}`
	const later = `{"preset":{"version":1,"name":"HLS 逾时","scenario":"hls-delay"},"started_at":"2026-11-20T00:10:00.000Z","passed":false,"detail":"读取逾时","elapsed_ms":1000}`
	var first, again history.Record
	call("POST", "", early, 200, &first)
	call("POST", "", later, 200, nil)
	call("POST", "", early, 200, &again)
	if first.ID == "" || first.ID != again.ID {
		t.Fatal("replaying a saved browser record must be idempotent")
	}
	call("POST", "", `{"preset":{"version":2}}`, 400, nil)

	r = open()
	var stored []history.Record
	call("GET", "", "", 200, &stored)
	if len(stored) != 2 || stored[0].Preset.Name != "HLS 逾时" || stored[1].ID != first.ID || len(stored[1].Evidence) == 0 {
		t.Fatalf("unexpected stored records: %+v", stored)
	}
	var summaries []history.Record
	call("GET", "?summary=1", "", 200, &summaries)
	if len(summaries) != 2 || summaries[1].ID != first.ID || len(summaries[1].Evidence) != 0 {
		t.Fatalf("unexpected summary records: %+v", summaries)
	}
}

// Injecting a broken store verifies transport errors without permission tricks
// or touching a real file. In particular, decode failures never reach Save.
type unavailableHistory struct{ saves int }

func (*unavailableHistory) List(bool) ([]history.Record, error) { return nil, io.ErrClosedPipe }
func (s *unavailableHistory) Save(r history.Record) (history.Record, error) {
	s.saves++
	if r.Detail == "" {
		return history.Record{}, history.ErrInvalidRecord
	}
	return history.Record{}, io.ErrClosedPipe
}
func TestSimulatorHistoryTransportErrors(t *testing.T) {
	r := gin.New()
	store := &unavailableHistory{}
	RegisterSimulatorHistoryRoutes(r, store)
	for _, tc := range []struct {
		m, body       string
		status, saves int
	}{
		{"GET", "", 500, 0}, {"POST", `{"unknown":1}`, 400, 0}, {"POST", `{}{}`, 400, 0}, {"POST", `{}`, 400, 1}, {"POST", `{"detail":"io error"}`, 500, 2},
	} {
		req := httptest.NewRequest(tc.m, "http://127.0.0.1/api/simulators/runs", strings.NewReader(tc.body))
		req.RemoteAddr = "127.0.0.1:54321"
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)
		if resp.Code != tc.status || store.saves != tc.saves {
			t.Errorf("%s %q: got status %d / %d calls, want %d / %d", tc.m, tc.body, resp.Code, store.saves, tc.status, tc.saves)
		}
	}
}
