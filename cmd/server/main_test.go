package main

import (
	"context"
	"net/http"
	"testing"
	"time"

	"streamanalyzer/internal/appserver"
)

func TestHeadlessLifecycleStopsOnCancellation(t *testing.T) {
	cfg := &appserver.Config{}
	cfg.Server.DataDir = t.TempDir()
	server, err := appserver.Start(context.Background(), "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown(t.Context()) })
	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(server.URL() + "/diagnostics")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("workbench status: %d", response.StatusCode)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := stopOnSignal(ctx, server); err != nil {
		t.Fatal(err)
	}
	if response, err := client.Get(server.URL()); err == nil {
		response.Body.Close()
		t.Fatal("server still accepted requests after shutdown")
	}
}

func TestHeadlessArgumentParsing(t *testing.T) {
	if err := run(t.Context(), []string{"-help"}); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"unsupported"}); err == nil {
		t.Fatal("unexpected argument accepted")
	}
}
