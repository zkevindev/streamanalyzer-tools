package desktop

import (
	"context"
	_ "embed"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"strings"
)

//go:embed shell.html
var shellDocument string

//go:embed update.js
var updateScript string

var shellTemplate = template.Must(template.New("shell").Parse(shellDocument))

type shellHandler struct {
	App             *appState
	SaveFile        func(context.Context, string) (string, error)
	ChooseAgentFile func(context.Context) (string, error)
}

// The native scheme serves only desktop chrome and commands. Workbench
// pages and assets always load from the shared loopback server in the iframe.
func (s shellHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/", "/desktop-update.js":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "请求方式无效", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/desktop-update.js" {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte(updateScript))
			}
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.Method == http.MethodHead {
			return
		}
		if s.App.startupError != "" {
			_, _ = w.Write([]byte(errorHTML(s.App.startupError)))
			return
		}
		_, _ = w.Write([]byte(shellHTML(s.App.server.URL(), s.App.modelSettingsToken, s.App.updateToken)))
	case "/desktop-update", "/desktop-update/check", "/desktop-update/install":
		s.serveUpdates(w, r)
	case "/model-settings", "/model-settings/test", "/model-settings/activate", "/model-settings/agents", "/model-settings/choose-agent", "/model-settings/explain":
		s.serveModelSettings(w, r)
	case "/save-artifact":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "下载请求方式无效", http.StatusMethodNotAllowed)
			return
		}
		if s.SaveFile == nil {
			http.Error(w, "无法打开保存对话框", http.StatusServiceUnavailable)
			return
		}
		s.download(w, r)
	default:
		http.NotFound(w, r)
	}
}

func shellHTML(serverURL, settingsToken, updateToken string) string {
	var page strings.Builder
	if err := shellTemplate.Execute(&page, struct {
		WorkbenchURL  string
		SettingsToken string
		UpdateToken   string
	}{
		WorkbenchURL:  serverURL + "/diagnostics",
		SettingsToken: settingsToken,
		UpdateToken:   updateToken,
	}); err != nil {
		return errorHTML("无法加载桌面工作台")
	}
	return page.String()
}

func errorHTML(message string) string {
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Stream Analyzer</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;font:14px system-ui,sans-serif;background:#0f172a;color:#e5e7eb}.box{max-width:680px;padding:28px;border:1px solid #334155;border-radius:12px;background:#1e293b}h1{margin:0 0 12px;font-size:18px;color:#fca5a5}p{margin:0;line-height:1.7;white-space:pre-wrap}</style></head><body><div class="box"><h1>Stream Analyzer 启动失败</h1><p>%s</p></div></body></html>`, html.EscapeString(message))
}
