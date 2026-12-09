package desktop

import (
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"streamanalyzer/internal/diagnostic"
)

func TestSessionServesAndStopsSharedWorkbench(t *testing.T) {
	session := startSession(Options{DataDirectory: t.TempDir()}, func(string, diagnostic.ModelConfig) (*modelSettings, diagnostic.Explainer, error) {
		return nil, nil, nil // no native credential store in an ordinary test
	})
	t.Cleanup(func() { _ = session.Close() })
	h := session.Handler()
	request := func(method, uri string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, uri, nil))
		return rec
	}
	shell := request(http.MethodGet, "/")
	match := regexp.MustCompile(`<iframe id="workbench" src="([^"]+)"`).FindStringSubmatch(shell.Body.String())
	if shell.Code != http.StatusOK || len(match) != 2 || shell.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("shell did not publish the loopback workbench: %d, iframe: %q", shell.Code, match)
	}
	if strings.Contains(shell.Body.String(), `src="/static/`) {
		t.Fatal("native scheme must not request shared web assets")
	}
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{http.MethodHead, "/", http.StatusOK},
		{http.MethodPost, "/", http.StatusMethodNotAllowed},
		{http.MethodGet, "/static/not-an-asset.js", http.StatusNotFound},
		{http.MethodGet, "/desktop-update.js", http.StatusOK},
		{http.MethodGet, "/save-artifact", http.StatusMethodNotAllowed},
		{http.MethodPost, "/save-artifact", http.StatusServiceUnavailable},
	} {
		response := request(test.method, test.path)
		if response.Code != test.status || (test.method == http.MethodHead && response.Body.Len() != 0) {
			t.Errorf("%s %s: %d", test.method, test.path, response.Code)
		}
	}
	url := html.UnescapeString(match[1])
	if !strings.HasPrefix(url, "http://127.0.0.1:") {
		t.Fatalf("not bound to IPv4 loopback: %s", url)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	res, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || readErr != nil {
		t.Fatalf("workbench %d: %v", res.StatusCode, readErr)
	}
	for range 2 {
		if err := session.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if res, err := client.Get(url); err == nil {
		res.Body.Close()
		t.Fatal("workbench still reachable after a successful close")
	}
}

func TestSessionRendersStartupError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(path, []byte("existing file"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := Start(Options{DataDirectory: path})
	t.Cleanup(func() { _ = session.Close() })
	response := httptest.NewRecorder()
	session.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(response.Body.String(), "启动本地服务失败") || strings.Contains(response.Body.String(), "<iframe") {
		t.Fatal("startup error page did not render without a workbench")
	}
}
