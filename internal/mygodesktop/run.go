// Package mygodesktop adapts a platform-neutral desktop session to MyGo.
package mygodesktop

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"strings"

	"github.com/egoist/mygo"

	"streamanalyzer/internal/desktop"
)

// Main is shared by both the root and cmd/desktop entry points.
func Main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) (err error) {
	// MyGo invokes the entry point to discover bindings while packaging.
	// Generation must not start the service or open its data directory.
	if os.Getenv("MYGO_GENERATE") != "" {
		return mygo.App.Run()
	}
	dataDir, err := parseFlags(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	hostCtx, stopHost := context.WithCancel(context.Background())
	defer stopHost()
	window := newWindowGate(hostCtx)
	mygo.App.SetName("Stream Analyzer")
	executable, _ := os.Executable()
	opts := desktop.Options{
		DataDirectory: dataDir, Executable: executable,
		Version: "dev", Relaunch: mygo.App.Relaunch,
		SaveFile: window.saveFile, ChooseAgentFile: window.chooseAgentFile,
	}
	if !mygo.IsDev() {
		opts.Version = releaseTag(mygo.App.Version())
	}
	if mygo.Updater.Enabled() {
		opts.CheckUpdate = checkUpdate
	}
	session := desktop.Start(opts)
	closeSession := func() error {
		stopHost()
		return session.Close()
	}
	defer func() { err = errors.Join(err, closeSession()) }()

	if err := mygo.Protocol.Handle("mygo", session.Handler()); err != nil {
		return err
	}
	defer mygo.Protocol.Unhandle("mygo")

	mygo.App.OnQuit(func() { _ = closeSession() })
	mygo.App.WhenReady(func() {
		window.set(mygo.NewWindow(mygo.WindowOptions{
			Title: "Stream Analyzer", URL: "/", Width: 1280, Height: 840,
			MinWidth: 760, MinHeight: 620, BackgroundColor: "#f2f5f9",
		}))
	})
	return mygo.App.Run()
}

func parseFlags(args []string) (string, error) {
	flags := flag.NewFlagSet("streamanalyzer", flag.ContinueOnError)
	dataDir := flags.String("data-dir", "", "data directory (defaults to the system application data directory)")
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() != 0 {
		return "", errors.New("unexpected arguments; see -help")
	}
	return *dataDir, nil
}

func releaseTag(version string) string {
	return "v" + strings.TrimPrefix(version, "v")
}

func checkUpdate(ctx context.Context) (*desktop.Release, error) {
	release, err := mygo.Updater.Check(ctx)
	if err != nil || release == nil {
		return nil, err
	}
	return &desktop.Release{
		Version: releaseTag(release.Version), Notes: release.Notes, Date: release.Date,
		Install: release.Install,
	}, nil
}
