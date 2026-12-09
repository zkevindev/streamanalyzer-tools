// Package desktop owns a desktop workbench session without depending on the
// native GUI toolkit. A host supplies dialogs, updates, and relaunch behavior.
package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"streamanalyzer/internal/appserver"
	"streamanalyzer/internal/diagnostic"
)

type appState struct {
	server             *appserver.Server
	startupError       string
	modelSettings      *modelSettings
	modelSettingsToken string
	updates            *desktopUpdates
	updateToken        string
}

// Options contains the platform operations needed by the desktop shell. A nil
// update checker disables in-app updates; a host can omit either file dialog.
type Options struct {
	DataDirectory   string
	Executable      string
	Version         string
	CheckUpdate     func(context.Context) (*Release, error)
	Relaunch        func(...string)
	SaveFile        func(context.Context, string) (string, error)
	ChooseAgentFile func(context.Context) (string, error)
}

// Session owns the loopback workbench, shell handler, and update worker.
type Session struct {
	handler http.Handler
	close   func() error
}

// Start initializes all services before publishing the shell. Startup errors
// are shown in the shell, so the desktop window can explain why it is offline.
func Start(opts Options) *Session {
	return startSession(opts, openModelSettings)
}

type modelSettingsOpener func(string, diagnostic.ModelConfig) (*modelSettings, diagnostic.Explainer, error)

func startSession(opts Options, openSettings modelSettingsOpener) *Session {
	a := &appState{}
	ctx, cancel := context.WithCancel(context.Background())
	version := opts.Version
	if version == "" {
		version = "dev"
	}
	customDir := opts.DataDirectory
	if customDir == "" && opts.Executable != "" {
		if path, err := relaunchFile(opts.Executable); err == nil {
			customDir = resumeUpdateDirectory(path, version)
		}
	}
	dir, err := dataDirectory(customDir)
	if err == nil {
		err = a.startWorkbench(ctx, dir, openSettings)
	}
	if err != nil {
		log.Printf("Start desktop service: %v", err)
		a.startupError = fmt.Sprintf("启动本地服务失败：%v", err)
	}

	a.updateToken = rand.Text()
	a.updates = newDesktopUpdates(ctx, version, opts.CheckUpdate != nil && opts.Relaunch != nil, opts.CheckUpdate, func() {
		if customDir != "" && dir != "" {
			opts.Relaunch("-data-dir", dir)
			return
		}
		opts.Relaunch()
	})
	return &Session{
		handler: shellHandler{App: a, SaveFile: opts.SaveFile, ChooseAgentFile: opts.ChooseAgentFile},
		close: sync.OnceValue(func() error {
			defer cancel()
			a.updates.close()
			shutdownCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			return a.server.Shutdown(shutdownCtx)
		}),
	}
}

func (s *Session) Handler() http.Handler { return s.handler }
func (s *Session) Close() error          { return s.close() }

func (a *appState) startWorkbench(ctx context.Context, dataDirectory string, openSettings modelSettingsOpener) error {
	if err := os.MkdirAll(dataDirectory, 0o700); err != nil {
		return err
	}
	cfg := &appserver.Config{}
	cfg.Server.DataDir = dataDirectory
	settings, model, _ := openSettings(dataDirectory, appserver.ModelConfigFromEnv())
	server, err := appserver.StartWithModel(ctx, "127.0.0.1:0", cfg, model)
	if err != nil {
		return err
	}
	a.server, a.modelSettings = server, settings
	if settings != nil {
		a.modelSettingsToken = rand.Text()
	}
	return nil
}
