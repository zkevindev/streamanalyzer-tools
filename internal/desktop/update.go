package desktop

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

func desktopBuildVersion() string {
	if mygo.IsDev() {
		return "dev"
	}
	return releaseTag(mygo.App.Version())
}

func releaseTag(version string) string {
	return "v" + strings.TrimPrefix(version, "v")
}

type updateReleaseView struct {
	Version string    `json:"version"`
	Notes   string    `json:"notes"`
	Date    time.Time `json:"date"`
}

type updateView struct {
	Current  string             `json:"current"`
	Phase    string             `json:"phase"`
	Checked  time.Time          `json:"checked_at,omitzero"`
	Release  *updateReleaseView `json:"release,omitempty"`
	Received int64              `json:"received"`
	Total    int64              `json:"total"`
	Error    string             `json:"error,omitempty"`
}

type desktopRelease struct {
	view    updateReleaseView
	install func(context.Context, func(int64, int64)) error
}

type checkDesktopRelease func(context.Context) (*desktopRelease, error)

func checkMyGoUpdate(ctx context.Context) (*desktopRelease, error) {
	release, err := mygo.Updater.Check(ctx)
	if err != nil || release == nil {
		return nil, err
	}
	return &desktopRelease{
		view:    updateReleaseView{Version: releaseTag(release.Version), Notes: release.Notes, Date: release.Date},
		install: release.Install,
	}, nil
}

type desktopUpdates struct {
	ctx      context.Context
	cancel   context.CancelFunc
	check    checkDesktopRelease
	relaunch func()

	mu      sync.Mutex
	view    updateView
	release *desktopRelease
	closed  bool
	done    chan struct{}
}

func newDesktopUpdates(parent context.Context, version string, enabled bool, check checkDesktopRelease, relaunch func()) *desktopUpdates {
	ctx, cancel := context.WithCancel(parent)
	u := &desktopUpdates{
		ctx: ctx, cancel: cancel, check: check, relaunch: relaunch,
		view: updateView{Current: version, Phase: "idle"},
	}
	if !enabled {
		u.view.Phase = "disabled"
		u.view.Error = "此构建不支持应用内更新，请从 GitHub Releases 下载新版。"
	}
	return u
}

func (u *desktopUpdates) snapshot() updateView {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.view
}

func (u *desktopUpdates) begin(action, version string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed || u.view.Phase == "disabled" {
		return errors.New("当前构建无法在线升级")
	}
	if u.done != nil || u.view.Phase == "restarting" {
		return errors.New("更新任务正在进行")
	}
	switch action {
	case "check":
		u.release, u.view.Release, u.view.Phase = nil, nil, "checking"
	case "install":
		if u.release == nil || version != u.release.view.Version || u.view.Phase != "available" {
			return errors.New("所选版本已变化，请重新检查")
		}
		u.view.Phase = "installing"
		u.view.Received, u.view.Total = 0, 0
	default:
		return errors.New("未知更新操作")
	}
	u.view.Error = ""
	u.done = make(chan struct{})
	go u.run(action, u.release, u.done)
	return nil
}

func (u *desktopUpdates) run(action string, release *desktopRelease, done chan struct{}) {
	var relaunch bool
	switch action {
	case "check":
		ctx, cancel := context.WithTimeout(u.ctx, 30*time.Second)
		found, err := u.check(ctx)
		cancel()
		u.mu.Lock()
		u.view.Checked = time.Now()
		switch {
		case err != nil:
			u.view.Phase, u.view.Error = "error", err.Error()
		case found == nil:
			u.view.Phase = "current"
		default:
			u.release, u.view.Release, u.view.Phase = found, &found.view, "available"
		}
	case "install":
		ctx, cancel := context.WithTimeout(u.ctx, 15*time.Minute)
		err := release.install(ctx, func(received, total int64) {
			u.mu.Lock()
			u.view.Received, u.view.Total = received, total
			u.mu.Unlock()
		})
		cancel()
		u.mu.Lock()
		if err != nil {
			u.view.Phase, u.view.Error = "available", err.Error()
		} else {
			u.view.Phase = "restarting"
			relaunch = !u.closed
		}
	}
	u.done = nil
	close(done)
	u.mu.Unlock()
	if relaunch {
		u.relaunch()
	}
}

func (u *desktopUpdates) close() {
	u.mu.Lock()
	u.closed = true
	u.cancel()
	done := u.done
	u.mu.Unlock()
	if done != nil {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
		}
	}
}
