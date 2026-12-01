package desktop

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"streamanalyzer/internal/diagnostic"
)

func (s *testModelCredentialStore) Delete(account string) error {
	delete(s.records, account)
	return nil
}

func TestModelProfilesPreserveLegacyAndPersistActivation(t *testing.T) {
	const legacyKey = "legacy-profile-secret"
	const newKey = "new-profile-secret"
	dir := t.TempDir()
	store := &testModelCredentialStore{}
	legacy := diagnostic.ModelConfig{
		Provider: diagnostic.ProviderDeepSeek, Model: "legacy-model", ImageInput: diagnostic.ImageInputText,
	}.Normalize()
	record, err := json.Marshal(modelCredential{ModelConfig: legacy, Key: legacyKey})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set(modelCredentialAccount(dir), string(record)); err != nil {
		t.Fatal(err)
	}
	fallback := diagnostic.ModelConfig{
		Provider: diagnostic.ProviderOpenAICompatible, BaseURL: "http://127.0.0.1:11434/v1", Model: "environment-model",
	}
	settings, applied, err := openModelSettingsWithStore(dir, fallback, store)
	if err != nil || applied == nil || applied.Identity().Model != legacy.Model {
		t.Fatalf("saved legacy model did not load: %v", err)
	}
	apply := func(model diagnostic.Explainer) { applied = model }
	view := settings.Current()
	legacyID := view.ActiveProfileID
	if legacyID == "" || len(view.Profiles) != 1 || view.Profiles[0].ID != legacyID || !view.HasAPIKey {
		t.Fatalf("legacy settings did not appear as an active profile: %+v", view)
	}

	view, err = settings.Save(modelSettingsRequest{
		NewProfile: true, ProfileName: "Claude reports", Provider: diagnostic.ProviderAnthropic, Model: "claude-report", APIKey: newKey,
	}, apply)
	if err != nil {
		t.Fatal(err)
	}
	newID := view.ActiveProfileID
	if newID == "" || newID == legacyID || len(view.Profiles) != 2 || applied == nil || applied.Identity().Model != "claude-report" {
		t.Fatalf("new provider was not added and activated: %+v", view)
	}
	encodedView, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encodedView), `"api_key"`) || strings.Contains(string(encodedView), legacyKey) || strings.Contains(string(encodedView), newKey) {
		t.Fatal("a profile key appeared in the settings response")
	}
	indexData, err := os.ReadFile(settings.indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(indexData), legacyKey) || strings.Contains(string(indexData), newKey) {
		t.Fatal("a profile key appeared in the data-directory index")
	}

	view, err = settings.Activate(legacyID, apply)
	if err != nil || view.ActiveProfileID != legacyID || view.ImageInput != diagnostic.ImageInputText || !view.HasAPIKey || applied == nil || applied.Identity().Model != legacy.Model {
		t.Fatalf("the migrated profile could not be reactivated: %+v, %v", view, err)
	}
	settings, applied, err = openModelSettingsWithStore(dir, fallback, store)
	if err != nil || applied == nil || applied.Identity().Model != legacy.Model || settings.Current().ActiveProfileID != legacyID || len(settings.Current().Profiles) != 2 {
		t.Fatalf("active selection and profiles did not survive reopening: %v", err)
	}

	view, err = settings.Delete(legacyID, apply)
	if err != nil || view.ActiveProfileID != newID || len(view.Profiles) != 1 || applied == nil || applied.Identity().Model != "claude-report" {
		t.Fatalf("deleting the active profile did not activate the remaining profile: %+v, %v", view, err)
	}
	view, err = settings.Delete(newID, apply)
	if err != nil || view.ActiveProfileID != "" || len(view.Profiles) != 0 || applied == nil || applied.Identity().Model != fallback.Model {
		t.Fatalf("deleting the last profile did not restore the environment fallback: %+v, %v", view, err)
	}
	if len(store.records) != 0 {
		t.Fatal("deleting a profile left its credential in the system store")
	}
	settings, applied, err = openModelSettingsWithStore(dir, fallback, store)
	if err != nil || applied == nil || applied.Identity().Model != fallback.Model || len(settings.Current().Profiles) != 0 {
		t.Fatalf("deleted settings reappeared after reopening: %v", err)
	}
}

func TestModelProfilesTestConnectionUsesSelectedCredential(t *testing.T) {
	const firstKey = "first-profile-secret"
	const secondKey = "second-profile-secret"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("invalid provider request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		wantAuth := map[string]string{
			"edited-first-model": "Bearer " + firstKey,
			"second-model":       "Bearer " + secondKey,
			"new-model":          "",
			"changed-endpoint":   "",
		}
		if expected, ok := wantAuth[request.Model]; !ok || r.Header.Get("Authorization") != expected {
			t.Errorf("incorrect auth for model %q", request.Model)
			http.Error(w, "invalid auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`)
	}))
	t.Cleanup(upstream.Close)
	settings, _, err := openModelSettingsWithStore(t.TempDir(), diagnostic.ModelConfig{}, &testModelCredentialStore{})
	if err != nil {
		t.Fatal(err)
	}
	apply := func(diagnostic.Explainer) {}
	first, err := settings.Save(modelSettingsRequest{
		NewProfile: true, ProfileName: "First", Provider: diagnostic.ProviderOpenAICompatible,
		BaseURL: upstream.URL + "/v1", Model: "first-model", APIKey: firstKey,
	}, apply)
	if err != nil {
		t.Fatal(err)
	}
	second, err := settings.Save(modelSettingsRequest{
		NewProfile: true, ProfileName: "Second", Provider: diagnostic.ProviderOpenAICompatible,
		BaseURL: upstream.URL + "/v1", Model: "second-model", APIKey: secondKey,
	}, apply)
	if err != nil {
		t.Fatal(err)
	}

	for _, draft := range []modelSettingsRequest{
		{ProfileID: first.ActiveProfileID, Model: "edited-first-model", BaseURL: upstream.URL + "/v1/"},
		{ProfileID: second.ActiveProfileID, Model: "second-model", BaseURL: upstream.URL + "/v1"},
		{NewProfile: true, ProfileName: "Draft", Model: "new-model", BaseURL: upstream.URL + "/v1"},
		{ProfileID: first.ActiveProfileID, Model: "changed-endpoint", BaseURL: upstream.URL + "/other/v1"},
	} {
		t.Run(draft.Model, func(t *testing.T) {
			draft.Provider = diagnostic.ProviderOpenAICompatible
			if _, err := settings.TestConnection(t.Context(), draft); err != nil {
				t.Fatal(err)
			}
		})
	}
	view := settings.Current()
	if view.ActiveProfileID != second.ActiveProfileID || view.Model != "second-model" || len(view.Profiles) != 2 {
		t.Fatalf("testing draft settings changed the saved profiles: %+v", view)
	}

	updated, err := settings.Save(modelSettingsRequest{
		ProfileID: first.ActiveProfileID, ProfileName: "First report", Provider: diagnostic.ProviderOpenAICompatible,
		BaseURL: upstream.URL + "/v1", Model: "edited-first-model",
	}, apply)
	if err != nil || updated.ActiveProfileID != first.ActiveProfileID || updated.Model != "edited-first-model" || !updated.HasAPIKey || len(updated.Profiles) != 2 {
		t.Fatalf("editing the inactive profile did not preserve its identity or key: %+v, %v", updated, err)
	}
	for _, profile := range updated.Profiles {
		if profile.ID == first.ActiveProfileID && profile.Name != "First report" {
			t.Fatalf("edited profile name was not saved: %+v", profile)
		}
	}
}

func TestModelProfilesFailedCommitLeavesActiveProfile(t *testing.T) {
	dir := t.TempDir()
	store := &testModelCredentialStore{}
	settings, _, err := openModelSettingsWithStore(dir, diagnostic.ModelConfig{}, store)
	if err != nil {
		t.Fatal(err)
	}
	first, err := settings.Save(modelSettingsRequest{
		NewProfile: true, ProfileName: "Saved", Provider: diagnostic.ProviderDeepSeek, Model: "saved", APIKey: "saved-key",
	}, func(diagnostic.Explainer) {})
	if err != nil {
		t.Fatal(err)
	}
	priorIndex := filepath.Join(dir, "prior-index.json")
	if err := os.Rename(settings.indexPath, priorIndex); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(settings.indexPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Save(modelSettingsRequest{
		NewProfile: true, ProfileName: "Draft", Provider: diagnostic.ProviderAnthropic, Model: "draft", APIKey: "draft-key",
	}, func(diagnostic.Explainer) {
		t.Error("a failed save applied the draft model")
	}); !errors.Is(err, errModelProfilesUnavailable) {
		t.Fatalf("unexpected save result: %v", err)
	}
	if len(store.records) != 1 {
		t.Fatal("failed index commit did not clean up the provisional credential")
	}
	view := settings.Current()
	if view.ActiveProfileID != first.ActiveProfileID || view.Model != "saved" || len(view.Profiles) != 1 {
		t.Fatalf("failed save changed active settings: %+v", view)
	}
	if err := os.Remove(settings.indexPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(priorIndex, settings.indexPath); err != nil {
		t.Fatal(err)
	}
	settings, reloaded, err := openModelSettingsWithStore(dir, diagnostic.ModelConfig{}, store)
	if err != nil || reloaded == nil || reloaded.Identity().Model != "saved" || settings.Current().ActiveProfileID != first.ActiveProfileID || len(settings.Current().Profiles) != 1 {
		t.Fatalf("failed save changed persisted settings: %v", err)
	}
}

func TestModelProfilesStaleInstanceCannotOverwriteLatestIndex(t *testing.T) {
	dir := t.TempDir()
	store := &testModelCredentialStore{}
	openSettings := func() *modelSettings {
		t.Helper()
		settings, _, err := openModelSettingsWithStore(dir, diagnostic.ModelConfig{}, store)
		if err != nil {
			t.Fatal(err)
		}
		return settings
	}
	ignoreApply := func(diagnostic.Explainer) {}
	rejectApply := func(diagnostic.Explainer) { t.Error("a stale instance applied a configuration") }
	first, stale := openSettings(), openSettings()
	draft := modelSettingsRequest{
		NewProfile: true, Provider: diagnostic.ProviderDeepSeek, Model: "latest", APIKey: "latest-key",
	}
	view, err := first.Save(draft, ignoreApply)
	if err != nil {
		t.Fatal(err)
	}
	firstID := view.ActiveProfileID
	draft.Model, draft.APIKey = "second", "second-key"
	if _, err := stale.Save(draft, rejectApply); !errors.Is(err, errModelProfilesConflict) {
		t.Fatalf("stale save when the index was created: %v", err)
	}
	if len(store.records) != 1 {
		t.Fatal("stale save did not clean up its provisional credential")
	}

	view, err = first.Save(draft, ignoreApply)
	if err != nil {
		t.Fatal(err)
	}
	secondID := view.ActiveProfileID
	stale = openSettings()
	draft.NewProfile, draft.ProfileID = false, firstID
	draft.Model, draft.APIKey = "rotated", "rotated-key"
	if _, err := first.Save(draft, ignoreApply); err != nil {
		t.Fatal(err)
	}
	draft.ProfileID, draft.Model, draft.APIKey = secondID, "stale-edit", "stale-key"
	if _, err := stale.Save(draft, rejectApply); !errors.Is(err, errModelProfilesConflict) {
		t.Fatalf("stale save after credential rotation: %v", err)
	}
	if _, err := stale.Activate(firstID, rejectApply); !errors.Is(err, errModelProfilesConflict) {
		t.Fatalf("stale activation after credential rotation: %v", err)
	}
	if _, err := stale.Delete(secondID, rejectApply); !errors.Is(err, errModelProfilesConflict) {
		t.Fatalf("stale deletion after credential rotation: %v", err)
	}
	reloaded := openSettings()
	view = reloaded.Current()
	if view.ActiveProfileID != firstID || view.Model != "rotated" || len(view.Profiles) != 2 {
		t.Fatalf("stale instance changed the persisted profile list: %+v", view)
	}
	if len(store.records) != 2 || reloaded.profiles[firstID].APIKey != "rotated-key" || reloaded.profiles[secondID].APIKey != "second-key" {
		t.Fatal("stale instance changed the persisted credentials")
	}
}

func TestModelProfilesLockedIndexRejectsConcurrentWrite(t *testing.T) {
	store := &testModelCredentialStore{}
	settings, _, err := openModelSettingsWithStore(t.TempDir(), diagnostic.ModelConfig{}, store)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(settings.indexPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unlock, err := lockModelProfiles(file)
	if err != nil {
		t.Fatal(err)
	}
	_, err = settings.Save(modelSettingsRequest{
		NewProfile: true, Provider: diagnostic.ProviderDeepSeek, Model: "blocked", APIKey: "blocked-key",
	}, func(diagnostic.Explainer) { t.Error("a concurrent save applied its configuration") })
	unlock()
	if !errors.Is(err, errModelProfilesConflict) {
		t.Fatalf("concurrent save: %v", err)
	}
	if len(store.records) != 0 {
		t.Fatal("concurrent save did not clean up its provisional credential")
	}
}
