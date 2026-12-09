package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"streamanalyzer/internal/appserver"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("streamanalyzer-server", flag.ContinueOnError)
	configPath := flags.String("config", "config.yaml", "config file path")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected arguments; see -help")
	}
	cfg, err := appserver.LoadConfig(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// The headless host owns its shutdown deadline and reports failures. Use
	// one owner instead of starting the service's parent-context watcher
	// while also calling Shutdown from the entry point.
	server, err := appserver.Start(context.Background(), cfg.Server.Addr, cfg)
	if err != nil {
		return fmt.Errorf("start server: %w", err)
	}
	return stopOnSignal(ctx, server)
}

func stopOnSignal(ctx context.Context, server *appserver.Server) error {
	<-ctx.Done()
	log.Println("Shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down server: %w", err)
	}
	return nil
}
