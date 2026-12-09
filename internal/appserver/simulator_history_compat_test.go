package appserver

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"streamanalyzer/internal/simulator/history"
)

// This is the on-disk schema used by earlier builds. Loading and extending
// it via the same HTTP API used by the desktop must require no migration.
func TestSimulatorHistoryRestartHTTP(t *testing.T) {
	dir := t.TempDir()
	const legacy = `[{"id":"111111111111111111111111","preset":{"version":1,"name":"old","scenario":"rtsp"},"started_at":"2025-01-02T03:04:05Z","passed":false,"detail":"old result","elapsed_ms":10,"evidence":{"kind":"legacy"}}]`
	if err := os.WriteFile(filepath.Join(dir, "simulator-runs.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	const path = "/api/simulators/runs"
	first := testDiagnosticServer(t, dir)
	old := decodeDiagnostic[[]history.Record](t, diagnosticRequest(t, first, http.MethodGet, path, http.StatusOK, nil))
	if len(old) != 1 || old[0].ID != "111111111111111111111111" || len(old[0].Evidence) == 0 {
		t.Fatalf("lost existing history: %+v", old)
	}
	const payload = `{"preset":{"version":1,"name":" new ","scenario":"hls"},"started_at":"2026-01-02T11:04:05+08:00","passed":true,"detail":"first result","elapsed_ms":42,"evidence":{"kind":"sample"}}`
	saved := decodeDiagnostic[history.Record](t, diagnosticRequest(t, first, http.MethodPost, path, http.StatusOK, []byte(payload)))
	retry := decodeDiagnostic[history.Record](t, diagnosticRequest(t, first, http.MethodPost, path, http.StatusOK, []byte(strings.Replace(payload, "first result", "unsaved retry", 1))))
	if saved.ID == "" || saved.ID != retry.ID || saved.Preset.Name != "new" || retry.Detail != saved.Detail {
		t.Fatalf("retry returned an unstored value: saved=%+v retry=%+v", saved, retry)
	}
	if err := first.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	next := testDiagnosticServer(t, dir)
	summaries := decodeDiagnostic[[]history.Record](t, diagnosticRequest(t, next, http.MethodGet, path+"?summary=1", http.StatusOK, nil))
	if len(summaries) != 2 || summaries[0].ID != saved.ID || summaries[1].ID != old[0].ID || len(summaries[0].Evidence) != 0 || len(summaries[1].Evidence) != 0 {
		t.Fatalf("unexpected summaries after restart: %+v", summaries)
	}
	full := decodeDiagnostic[[]history.Record](t, diagnosticRequest(t, next, http.MethodGet, path, http.StatusOK, nil))
	if len(full) != 2 || len(full[0].Evidence) == 0 || len(full[1].Evidence) == 0 || full[0].Detail != saved.Detail {
		t.Fatalf("summary mutated disk: %+v", full)
	}
}
