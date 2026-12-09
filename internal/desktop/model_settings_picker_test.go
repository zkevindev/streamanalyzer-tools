package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChooseAgentFile(t *testing.T) {
	dir := t.TempDir()
	launcher := filepath.Join(dir, "ACP launcher")
	if err := os.WriteFile(launcher, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	const token = "desktop-settings-token"
	const detail = "internal picker failure"
	for _, test := range []struct {
		name, method, token, body, path string
		pickerErr                       error
		status                          int
		called                          bool
	}{
		{name: "missing token", method: http.MethodPost, body: `{}`, status: http.StatusForbidden},
		{name: "wrong method", method: http.MethodGet, token: token, status: http.StatusMethodNotAllowed},
		{name: "unexpected input", method: http.MethodPost, token: token, body: `{"command":"ignored"}`, status: http.StatusBadRequest},
		{name: "chosen", method: http.MethodPost, token: token, body: `{}`, path: launcher, status: http.StatusOK, called: true},
		{name: "cancelled", method: http.MethodPost, token: token, body: `{}`, status: http.StatusNoContent, called: true},
		{name: "relative path", method: http.MethodPost, token: token, body: `{}`, path: "launcher", status: http.StatusBadRequest, called: true},
		{name: "directory", method: http.MethodPost, token: token, body: `{}`, path: dir, status: http.StatusBadRequest, called: true},
		{name: "native error", method: http.MethodPost, token: token, body: `{}`, pickerErr: errors.New(detail), status: http.StatusServiceUnavailable, called: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			called := false
			shell := shellHandler{
				App: &appState{modelSettings: &modelSettings{}, modelSettingsToken: token},
				ChooseAgentFile: func(context.Context) (string, error) {
					called = true
					return test.path, test.pickerErr
				},
			}
			request := httptest.NewRequest(test.method, "/model-settings/choose-agent", strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set(settingsHeader, test.token)
			response := httptest.NewRecorder()
			shell.ServeHTTP(response, request)
			if response.Code != test.status || called != test.called {
				t.Fatalf("response status %d, picker called %v, want %d and %v", response.Code, called, test.status, test.called)
			}
			if strings.Contains(response.Body.String(), detail) || (test.status == http.StatusNoContent && response.Body.Len() != 0) {
				t.Fatalf("unexpected response body: %s", response.Body)
			}
			if test.status == http.StatusOK {
				var result struct{ Command string }
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Command != launcher {
					t.Fatalf("expected the selected launcher path, got %q (%v)", result.Command, err)
				}
			}
		})
	}
}
