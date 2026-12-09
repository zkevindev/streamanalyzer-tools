package appserver

import (
	"context"
	"errors"
	"net/http"

	"streamanalyzer/internal/diagnostic"
	"streamanalyzer/internal/handler"
	"streamanalyzer/internal/offline"
	"streamanalyzer/internal/onvifdiscovery"
	"streamanalyzer/internal/simulator"
	"streamanalyzer/internal/simulator/history"
)

// application owns the services behind a single desktop or headless session.
// The HTTP lifecycle stays in server.go; Gin route definitions stay in handler.
type application struct {
	diagnostics *diagnostic.Service
	offline     *offline.Manager
	discovery   onvifdiscovery.Manager
	simulators  simulator.Suite
}

func newServer(cfg *Config, model diagnostic.Explainer) (*Server, error) {
	ApplyDefaults(cfg)
	if err := ValidateConfig(cfg); err != nil {
		return nil, err
	}
	dir := cfg.Server.DataDir
	diagnostics, err := diagnostic.OpenWithCaptureLimit(dir, model, int64(*cfg.Server.MaxDumpMB)<<20)
	if err != nil {
		return nil, err
	}
	a := &application{diagnostics: diagnostics, offline: offline.NewManager(dir)}
	a.offline.LoadExisting()
	router := handler.NewRouter(handler.Services{
		Offline: a.offline, Diagnostics: a.diagnostics, Discovery: &a.discovery,
		Simulators: &a.simulators, History: history.NewFileStore(dir),
	})
	return &Server{services: a, httpServer: &http.Server{Handler: router}, closing: make(chan struct{})}, nil
}

// Active FLV replay handlers must be unblocked before http.Server.Shutdown can drain.
func (a *application) beforeDrain() { a.diagnostics.StopFLVReplays() }

func (a *application) close(ctx context.Context) error {
	offlineErr := a.offline.Close(ctx)
	simulatorErr := a.simulators.Close()
	a.discovery.Close()
	return errors.Join(offlineErr, simulatorErr, a.diagnostics.Close())
}
