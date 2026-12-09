package appserver

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"streamanalyzer/internal/diagnostic"
	"streamanalyzer/internal/handler"
	"streamanalyzer/internal/offline"
	"streamanalyzer/internal/onvifdiscovery"
	"streamanalyzer/internal/simulator/gb28181"
	"streamanalyzer/internal/simulator/hlsorigin"
	"streamanalyzer/internal/simulator/mediasource"
	"streamanalyzer/internal/simulator/onvif"
	"streamanalyzer/internal/simulator/pusher"
	"streamanalyzer/internal/simulator/sipphone"
	"streamanalyzer/internal/simulator/whep"

	"github.com/gin-gonic/gin"
)

type simulators struct {
	pusher     pusher.Manager
	whep       whep.Manager
	rtmp       mediasource.RTMPManager
	rtsp       mediasource.RTSPManager
	media      mediasource.Manager
	gb28181    gb28181.Manager
	gbPlatform gb28181.PlatformManager
	onvif      onvif.Manager
	hls        hlsorigin.Manager
	sip        sipphone.Manager
	discovery  onvifdiscovery.Manager
}

func (s *simulators) Close() {
	s.pusher.Close()
	s.whep.Close()
	s.rtmp.Close()
	s.rtsp.Close()
	s.media.Close()
	s.discovery.Close()
	s.hls.Close()
	s.sip.Close()
	s.onvif.Close()
	s.gb28181.Close()
	s.gbPlatform.Close()
}

type Server struct {
	httpServer  *http.Server
	diagnostics *diagnostic.Service
	simulators  *simulators
	offline     *offline.Manager
	closing     chan struct{}
	addr        string
	close       sync.Once
	closeErr    error
}

func newServer(cfg *Config, model diagnostic.Explainer) (*Server, error) {
	sim := &simulators{}
	ApplyDefaults(cfg)
	if err := ValidateConfig(cfg); err != nil {
		return nil, err
	}

	diagnostics, err := diagnostic.OpenWithCaptureLimit(cfg.Server.DataDir, model, int64(*cfg.Server.MaxDumpMB)<<20)
	if err != nil {
		return nil, err
	}

	offlineMgr := offline.NewManager(cfg.Server.DataDir)
	offlineMgr.LoadExisting()
	h := handler.NewHandler(offlineMgr)

	r := gin.Default()
	h.RegisterRoutes(r)
	handler.RegisterDiagnosticRoutes(r, diagnostics)
	handler.RegisterONVIFDiscoveryRoutes(r, &sim.discovery)
	handler.RegisterSimulatorHistoryRoutes(r, cfg.Server.DataDir)
	handler.RegisterSimulatorRoutes(r, &sim.gb28181, &sim.onvif, &sim.sip, &sim.hls, &sim.gbPlatform, &sim.media, &sim.rtmp, &sim.whep, &sim.pusher)
	handler.RegisterRTSPSimulatorRoutes(r, &sim.rtsp)
	return &Server{httpServer: &http.Server{Handler: r}, diagnostics: diagnostics, offline: offlineMgr, simulators: sim, closing: make(chan struct{})}, nil
}

func Run(addr string, cfg *Config) error {
	model, err := diagnosticModel()
	if err != nil {
		return err
	}
	s, err := newServer(cfg, model)
	if err != nil {
		return err
	}
	defer s.Shutdown(context.Background())
	s.httpServer.Addr = addr
	log.Printf("Server starting on %s", addr)
	return s.httpServer.ListenAndServe()
}

func Start(ctx context.Context, addr string, cfg *Config) (*Server, error) {
	model, err := diagnosticModel()
	if err != nil {
		return nil, err
	}
	return StartWithModel(ctx, addr, cfg, model)
}

func StartWithModel(ctx context.Context, addr string, cfg *Config, model diagnostic.Explainer) (*Server, error) {
	s, err := newServer(cfg, model)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_ = s.Shutdown(context.Background())
		return nil, err
	}
	s.addr = ln.Addr().String()
	if ctx.Done() != nil {
		go func() {
			select {
			case <-ctx.Done():
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = s.Shutdown(shutdownCtx)
			case <-s.closing:
			}
		}()
	}

	go func() {
		log.Printf("Server starting on %s", s.addr)
		if err := s.httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("Server failed: %v", err)
		}
	}()

	return s, nil
}

func (s *Server) SetDiagnosticModel(model diagnostic.Explainer) {
	s.diagnostics.SetModel(model)
}

func (s *Server) ExplainWithLocalAgent(ctx context.Context, id string, refresh bool) (diagnostic.Explanation, error) {
	return s.diagnostics.ExplainWithLocalAgent(ctx, id, refresh)
}

func (s *Server) URL() string {
	if s == nil || s.addr == "" {
		return ""
	}
	return fmt.Sprintf("http://%s", s.addr)
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.close.Do(func() {
		close(s.closing)
		s.diagnostics.StopFLVReplays()
		httpErr := s.httpServer.Shutdown(ctx)
		if httpErr != nil {
			_ = s.httpServer.Close()
		}
		offlineErr := s.offline.Close(ctx)
		s.simulators.Close()
		s.closeErr = errors.Join(httpErr, offlineErr, s.diagnostics.Close())
	})
	return s.closeErr
}
