package mygodesktop

import (
	"context"
	"errors"
	"flag"
	"testing"

	"github.com/egoist/mygo"
)

func TestParseLaunchFlags(t *testing.T) {
	if dir, err := parseFlags([]string{"-data-dir", "relative-dir"}); err != nil || dir != "relative-dir" {
		t.Fatalf("dir=%q, %v", dir, err)
	}
	if _, err := parseFlags([]string{"-help"}); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("help: %v", err)
	}
	if _, err := parseFlags([]string{"unexpected"}); err == nil {
		t.Fatal("unexpected argument accepted")
	}
}

func TestWindowGateDoesNotStrandDialogCallers(t *testing.T) {
	host, stop := context.WithCancel(t.Context())
	defer stop()
	gate := newWindowGate(host)
	request, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := gate.wait(request); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request: %v", err)
	}
	window := new(mygo.Window)
	gate.set(window)
	if got, err := gate.wait(t.Context()); got != window || err != nil {
		t.Fatalf("ready window missing: %p, %v", got, err)
	}
	stop()
	if _, err := gate.wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed host: %v", err)
	}
}
