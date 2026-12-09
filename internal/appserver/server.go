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
)

type Server struct {
	httpServer *http.Server
	services   *application
	closing    chan struct{}
	addr       string
	close      sync.Once
	closeErr   error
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
	s.services.diagnostics.SetModel(model)
}

func (s *Server) ExplainWithLocalAgent(ctx context.Context, id string, refresh bool) (diagnostic.Explanation, error) {
	return s.services.diagnostics.ExplainWithLocalAgent(ctx, id, refresh)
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
		s.services.beforeDrain()
		httpErr := s.httpServer.Shutdown(ctx)
		if httpErr != nil {
			_ = s.httpServer.Close()
		}
		s.closeErr = errors.Join(httpErr, s.services.close(ctx))
	})
	return s.closeErr
}
