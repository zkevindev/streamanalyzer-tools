package desktop

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"streamanalyzer/internal/diagnostic"
)

func TestDesktopACPDiscoveryRequiresSettingsToken(t *testing.T) {
	dir := t.TempDir()
	name := "opencode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	command := filepath.Join(dir, name)
	if err := os.WriteFile(command, []byte("test launcher; must not be executed"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	const token = "desktop-settings-token"
	shell := shellHandler{App: &appState{modelSettings: &modelSettings{}, modelSettingsToken: token}}
	for _, test := range []struct {
		method, path, token string
		status              int
	}{
		{http.MethodGet, "/model-settings/agents", "", http.StatusForbidden},
		{http.MethodPost, "/model-settings/agents", token, http.StatusMethodNotAllowed},
		{http.MethodGet, "/model-settings/agents", token, http.StatusOK},
		{http.MethodPost, "/model-settings/explain", "", http.StatusForbidden},
	} {
		request := httptest.NewRequest(test.method, test.path, nil)
		request.Header.Set(settingsHeader, test.token)
		response := httptest.NewRecorder()
		shell.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("%s %s: HTTP %d, want %d", test.method, test.path, response.Code, test.status)
		}
		if test.status != http.StatusOK {
			continue
		}
		var result localACPDiscovery
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(result.Agents, localACPAgent{Name: "OpenCode", Command: command, Args: "acp"}) {
			t.Fatalf("discovery missed the local launcher: %+v", result.Agents)
		}
	}
}

func TestDesktopACPDiscoveryFindsVersionedZedAdapter(t *testing.T) {
	zed := t.TempDir()
	dir := t.TempDir()
	writeLauncher := func(folder, name string) string {
		t.Helper()
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(folder, name)
		if err := os.WriteFile(path, []byte("test launcher; must not be executed"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	writeLauncher(dir, "claude")
	writeLauncher(dir, "codex")
	legacy := "claude-code-acp"
	writeLauncher(filepath.Join(zed, legacy, "0.9.12", "node_modules", ".bin"), legacy)
	latest := writeLauncher(filepath.Join(zed, legacy, "0.12.6", "node_modules", ".bin"), legacy)
	writeLauncher(filepath.Join(zed, legacy, "0.15.0", "node_modules", ".bin"), "unrelated-tool")

	result := discoverACPAgents([]string{dir}, zed)
	if !slices.Equal(result.Agents, []localACPAgent{{Name: "Claude Agent", Command: latest}}) || !slices.Equal(result.NeedsAdapter, []string{"Codex"}) {
		t.Fatalf("unexpected versioned discovery: %+v", result)
	}
	if agent, err := result.defaultAgent(); err != nil || agent.Command != latest {
		t.Fatalf("expected the only compatible agent, got %+v (%v)", agent, err)
	}

	ordinary := writeLauncher(dir, "claude-agent-acp")
	gemini := writeLauncher(dir, "gemini")
	result = discoverACPAgents([]string{dir}, zed)
	if !slices.Equal(result.Agents, []localACPAgent{{Name: "Claude Agent", Command: ordinary}, {Name: "Gemini CLI", Command: gemini, Args: "--acp"}}) {
		t.Fatalf("ordinary paths did not take precedence, or duplicates were returned: %+v", result)
	}
	if _, err := result.defaultAgent(); !errors.Is(err, diagnostic.ErrInvalid) || !strings.Contains(err.Error(), "检测到多个") {
		t.Fatalf("multiple candidates should request a selection, got %v", err)
	}
}

func TestDesktopACPDiscoveryExplainsMissingAdapters(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"codex", "claude"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	result := discoverACPAgents([]string{dir}, "")
	if len(result.Agents) != 0 || !slices.Equal(result.NeedsAdapter, []string{"Codex", "Claude Code"}) {
		t.Fatalf("ordinary CLIs should suggest adapters, got %+v", result)
	}
	if _, err := result.defaultAgent(); !errors.Is(err, diagnostic.ErrInvalid) || !strings.Contains(err.Error(), "Codex、Claude Code") {
		t.Fatalf("expected an adapter validation message, got %v", err)
	}
	if _, err := (localACPDiscovery{}).defaultAgent(); !errors.Is(err, diagnostic.ErrInvalid) || !strings.Contains(err.Error(), "未找到") {
		t.Fatalf("expected a no-agent validation message, got %v", err)
	}
}

func TestDesktopACPProfilePersistsWithoutLaunching(t *testing.T) {
	dir := t.TempDir()
	credentials := make(testDesktopCredentials)
	settings, _, err := openModelSettingsWithStore(dir, diagnostic.ModelConfig{}, credentials)
	if err != nil {
		t.Fatal(err)
	}
	// This path deliberately does not exist. Saving, activating and loading a
	// profile must leave process startup to an explicit test or report action.
	command := filepath.Join(dir, "agent binary")
	const args = "--acp\nargument with spaces"
	const unrelatedKey = "must-not-belong-to-acp"
	apply := func(diagnostic.Explainer) {}
	view, err := settings.Save(modelSettingsRequest{
		Provider: diagnostic.ProviderACP, ProfileName: "Local Agent", NewProfile: true,
		ACPCommand: command, ACPArgs: args, APIKey: unrelatedKey,
	}, apply)
	if err != nil || len(view.Profiles) != 1 || view.ACPCommand != command || view.ACPArgs != args || view.HasAPIKey {
		t.Fatalf("unexpected ACP profile: %+v, %v", view, err)
	}
	for _, record := range credentials {
		if strings.Contains(record, unrelatedKey) {
			t.Fatal("ACP profile retained an unrelated API key")
		}
	}
	reopened, model, err := openModelSettingsWithStore(dir, diagnostic.ModelConfig{}, credentials)
	if err != nil || model == nil || model.Identity().Provider != diagnostic.ProviderACP {
		t.Fatalf("saved ACP profile failed to reload: %v", err)
	}
	if got := reopened.Current(); got.ActiveProfileID != view.ActiveProfileID || got.ACPCommand != command || got.ACPArgs != args {
		t.Fatalf("launcher settings failed to reload: %+v", got)
	}
	blank := modelSettingsRequest{ProfileID: view.ActiveProfileID, Provider: diagnostic.ProviderACP, ACPCommand: "  "}
	if edited, err := reopened.Save(blank, apply); err != nil || edited.ACPCommand != command || edited.ACPArgs != args {
		t.Fatalf("editing with a blank command lost the stored launcher: %+v, %v", edited, err)
	}
	blank.ACPCommand, blank.ACPArgs = filepath.Join(dir, "explicit override"), "custom arg"
	if edited, err := reopened.Save(blank, apply); err != nil || edited.ACPCommand != blank.ACPCommand || edited.ACPArgs != blank.ACPArgs {
		t.Fatalf("the explicit launcher did not take precedence: %+v, %v", edited, err)
	}
}
