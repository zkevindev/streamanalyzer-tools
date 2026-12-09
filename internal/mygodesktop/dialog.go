package mygodesktop

import (
	"context"

	"github.com/egoist/mygo"
)

// The shell can request a dialog while MyGo is still creating the window.
// Neither a canceled WebView request nor teardown should strand the caller.
type windowGate struct {
	host  context.Context
	ready chan struct{}
	value *mygo.Window
}

func newWindowGate(host context.Context) *windowGate {
	return &windowGate{host: host, ready: make(chan struct{})}
}

// set is called once, by MyGo's ready callback.
func (g *windowGate) set(value *mygo.Window) {
	g.value = value
	close(g.ready)
}

func (g *windowGate) wait(ctx context.Context) (*mygo.Window, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-g.host.Done():
		return nil, g.host.Err()
	case <-g.ready:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := g.host.Err(); err != nil {
			return nil, err
		}
		return g.value, nil
	}
}

func (g *windowGate) saveFile(ctx context.Context, filename string) (string, error) {
	window, err := g.wait(ctx)
	if err != nil {
		return "", err
	}
	return mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: window, Title: "保存排障产物", DefaultPath: filename,
		CreateDirectories: true,
	})
}

func (g *windowGate) chooseAgentFile(ctx context.Context) (string, error) {
	window, err := g.wait(ctx)
	if err != nil {
		return "", err
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: window, Title: "选择 ACP 启动程序", Message: "选择已安装的 ACP 启动程序",
		ButtonLabel: "选择", TreatPackagesAsDirectories: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}
