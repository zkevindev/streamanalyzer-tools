package desktop

import (
	"context"
	"errors"
	"sync"
	"time"
)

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

// Release is a host-provided update with metadata and its verified installer.
// The desktop shell owns progress and confirmation but not package validation.
type Release struct {
	Version string
	Notes   string
	Date    time.Time
	Install func(context.Context, func(int64, int64)) error
}

type desktopUpdates struct {
	ctx      context.Context
	cancel   context.CancelFunc
	check    func(context.Context) (*Release, error)
	relaunch func()

	mu      sync.Mutex
	view    updateView
	release *Release
	closed  bool
	done    chan struct{}
}

func newDesktopUpdates(parent context.Context, version string, enabled bool, check func(context.Context) (*Release, error), relaunch func()) *desktopUpdates {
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
		if u.release == nil || version != u.release.Version || u.view.Phase != "available" {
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

func (u *desktopUpdates) run(action string, release *Release, done chan struct{}) {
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
		case found.Install == nil || found.Version == "":
			u.view.Phase, u.view.Error = "error", "更新元数据无效"
		default:
			u.release, u.view.Phase = found, "available"
			u.view.Release = &updateReleaseView{Version: found.Version, Notes: found.Notes, Date: found.Date}
		}
	case "install":
		ctx, cancel := context.WithTimeout(u.ctx, 15*time.Minute)
		err := release.Install(ctx, func(received, total int64) {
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
