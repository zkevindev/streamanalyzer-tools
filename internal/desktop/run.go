package desktop

import (
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/egoist/mygo"
)

func Run() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	// The CLI invokes the entry point to discover bindings. It must not open
	// application data or start the workbench while compiling a package.
	if os.Getenv("MYGO_GENERATE") != "" {
		return mygo.App.Run()
	}
	dataDir := flag.String("data-dir", "", "data directory (defaults to the system application data directory)")
	flag.Parse()

	customDir := *dataDir
	version := desktopBuildVersion()
	if executable, err := os.Executable(); customDir == "" && err == nil {
		if path, err := relaunchFile(executable); err == nil {
			customDir = resumeUpdateDirectory(path, version)
		}
	}

	desktop := NewApp()
	shutdown := sync.OnceFunc(desktop.Shutdown)
	defer shutdown()
	dir, err := dataDirectory(customDir)
	if err == nil {
		err = desktop.Startup(dir)
	}
	if err != nil {
		log.Printf("Start desktop service: %v", err)
		desktop.startupError = fmt.Sprintf("启动本地服务失败：%v", err)
	}

	desktop.updateToken = rand.Text()
	desktop.updates = newDesktopUpdates(desktop.ctx, version, mygo.Updater.Enabled(),
		checkMyGoUpdate, func() {
			if customDir != "" {
				mygo.App.Relaunch("-data-dir", dir)
				return
			}
			mygo.App.Relaunch()
		})

	var window *mygo.Window
	windowReady := make(chan struct{})
	if err := mygo.Protocol.Handle("mygo", Shell{
		App: desktop,
		SaveFile: func(filename string) (string, error) {
			<-windowReady
			return mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent: window, Title: "保存排障产物", DefaultPath: filename,
				CreateDirectories: true,
			})
		},
		ChooseAgentFile: func() (string, error) {
			<-windowReady
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent: window, Title: "选择 ACP 启动程序", Message: "选择已安装的 ACP 启动程序",
				ButtonLabel: "选择", TreatPackagesAsDirectories: true,
			})
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
	}); err != nil {
		return err
	}
	defer mygo.Protocol.Unhandle("mygo")

	mygo.App.SetName("Stream Analyzer")
	mygo.App.OnQuit(shutdown)
	mygo.App.WhenReady(func() {
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Stream Analyzer", URL: "/", Width: 1280, Height: 840,
			MinWidth: 760, MinHeight: 620, BackgroundColor: "#f2f5f9",
		})
		close(windowReady)
	})
	return mygo.App.Run()
}

func dataDirectory(explicit string) (string, error) {
	if explicit != "" {
		return filepath.Abs(explicit)
	}
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("LOCALAPPDATA")
	case "linux":
		base = os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(home, ".local", "share")
		}
	}
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(base, "Stream Analyzer"), nil
}
