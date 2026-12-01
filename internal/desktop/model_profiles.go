package desktop

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"streamanalyzer/internal/diagnostic"
)

const legacyModelProfileID = "legacy"

// The index contains no credentials. Updating it commits the active selection
// and lets each profile fit within the system's per-credential size limit.
type modelProfilesIndex struct {
	Active   string              `json:"active"`
	Profiles []modelProfileEntry `json:"profiles"`
}

type modelProfileEntry struct {
	ID         string `json:"id"`
	Credential string `json:"credential,omitempty"`
}

func (index modelProfilesIndex) valid() bool {
	ids := make(map[string]bool, len(index.Profiles))
	credentials := make(map[string]bool, len(index.Profiles))
	for _, entry := range index.Profiles {
		if entry.ID == "" || ids[entry.ID] || credentials[entry.Credential] ||
			(entry.Credential == "" && entry.ID != legacyModelProfileID) {
			return false
		}
		ids[entry.ID] = true
		credentials[entry.Credential] = true
	}
	return index.Active == "" || ids[index.Active]
}

func (s *modelSettings) loadProfiles() error {
	data, err := os.ReadFile(s.indexPath)
	if errors.Is(err, os.ErrNotExist) {
		warning := s.loadLegacyProfile()
		if _, ok := s.profiles[legacyModelProfileID]; ok {
			s.index.Active = legacyModelProfileID
		}
		return warning
	}
	var index modelProfilesIndex
	if err != nil || json.Unmarshal(data, &index) != nil || !index.valid() {
		s.indexErr = errModelProfilesUnavailable
		return s.indexErr
	}
	s.index = index
	s.indexData = data
	var warning error
	for _, entry := range index.Profiles {
		profile, err := s.readProfile(s.credentialAccount(entry.Credential))
		if err != nil {
			if errors.Is(err, errModelCredentialNotFound) {
				err = errModelSettingsCorrupt
			}
			warning = err
			continue
		}
		s.profiles[entry.ID] = profile
	}
	return warning
}

func (s *modelSettings) loadLegacyProfile() error {
	profile, err := s.readProfile(s.account)
	s.legacyNeedsRead = errors.Is(err, errModelCredentialsUnavailable)
	if errors.Is(err, errModelCredentialNotFound) {
		return nil
	}
	if err == nil {
		s.index.Profiles = []modelProfileEntry{{ID: legacyModelProfileID}}
		s.profiles[legacyModelProfileID] = profile
	}
	return err
}

func (s *modelSettings) readProfile(account string) (modelCredential, error) {
	encoded, err := s.store.Get(account)
	if errors.Is(err, errModelCredentialNotFound) {
		return modelCredential{}, errModelCredentialNotFound
	}
	if err != nil {
		return modelCredential{}, errModelCredentialsUnavailable
	}
	var profile modelCredential
	if json.Unmarshal([]byte(encoded), &profile) != nil {
		return modelCredential{}, errModelSettingsCorrupt
	}
	profile.APIKey = profile.Key
	profile.ModelConfig = profile.ModelConfig.Normalize()
	if model, err := profile.ModelConfig.NewExplainer(); err != nil || model == nil {
		return modelCredential{}, errModelSettingsCorrupt
	}
	if profile.Name == "" {
		profile.Name = defaultModelProfileName(profile.Model)
	}
	return profile, nil
}

func (s *modelSettings) credentialAccount(ref string) string {
	if ref == "" {
		return s.account
	}
	return s.account + ":" + ref
}

func (s *modelSettings) saveProfile(id string, profile modelCredential) error {
	encoded, err := json.Marshal(profile)
	if err != nil {
		return errModelSettingsCorrupt
	}
	entry := modelProfileEntry{ID: id, Credential: rand.Text()}
	account := s.credentialAccount(entry.Credential)
	var oldAccount string
	index := modelProfilesIndex{Active: id, Profiles: slices.Clone(s.index.Profiles)}
	if position := slices.IndexFunc(index.Profiles, func(item modelProfileEntry) bool { return item.ID == id }); position >= 0 {
		oldAccount = s.credentialAccount(index.Profiles[position].Credential)
		index.Profiles[position] = entry
	} else {
		index.Profiles = append(index.Profiles, entry)
	}
	// Keep the old credential readable until the new index has committed.
	if err := s.store.Set(account, string(encoded)); err != nil {
		if errors.Is(err, errModelCredentialTooLarge) {
			return errModelCredentialTooLarge
		}
		return errModelCredentialsUnavailable
	}
	if err := s.commitProfilesIndex(index); err != nil {
		s.removeCredential(account)
		return err
	}
	s.profiles[id] = profile
	if oldAccount != "" {
		s.removeCredential(oldAccount)
	}
	return nil
}

func (s *modelSettings) Activate(id string, apply func(diagnostic.Explainer)) (modelSettingsView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexErr != nil {
		return modelSettingsView{}, s.indexErr
	}
	profile, ok := s.profiles[id]
	if !ok {
		return modelSettingsView{}, missingModelProfile()
	}
	if id == s.activeProfileID {
		return s.view(), nil
	}
	explainer, err := profile.ModelConfig.NewExplainer()
	if err != nil {
		return modelSettingsView{}, err
	}
	index := s.index
	index.Active = id
	if err := s.commitProfilesIndex(index); err != nil {
		return modelSettingsView{}, err
	}
	s.applyProfile(id, profile.ModelConfig, explainer, apply)
	return s.view(), nil
}

func (s *modelSettings) Delete(id string, apply func(diagnostic.Explainer)) (modelSettingsView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexErr != nil {
		return modelSettingsView{}, s.indexErr
	}
	position := slices.IndexFunc(s.index.Profiles, func(item modelProfileEntry) bool { return item.ID == id })
	if position < 0 {
		return modelSettingsView{}, missingModelProfile()
	}
	account := s.credentialAccount(s.index.Profiles[position].Credential)
	index := s.index
	index.Profiles = slices.Delete(slices.Clone(index.Profiles), position, position+1)
	current, explainer := s.fallback, s.fallbackModel
	if index.Active == id {
		index.Active = ""
		for _, entry := range index.Profiles {
			if profile, ok := s.profiles[entry.ID]; ok {
				index.Active, current = entry.ID, profile.ModelConfig
				explainer, _ = current.NewExplainer()
				break
			}
		}
	}
	if err := s.commitProfilesIndex(index); err != nil {
		return modelSettingsView{}, err
	}
	delete(s.profiles, id)
	s.removeCredential(account)
	if id == s.activeProfileID {
		s.applyProfile(index.Active, current, explainer, apply)
	}
	return s.view(), nil
}

func (s *modelSettings) applyProfile(id string, config diagnostic.ModelConfig, explainer diagnostic.Explainer, apply func(diagnostic.Explainer)) {
	if s.activeProfileID != id || s.current != config {
		apply(explainer)
	}
	s.activeProfileID, s.current = id, config
	if len(s.profiles) == len(s.index.Profiles) {
		s.warning = ""
	}
}

func (s *modelSettings) commitProfilesIndex(index modelProfilesIndex) error {
	data, err := json.Marshal(index)
	if err != nil {
		return errModelProfilesUnavailable
	}
	// Keep a separate file locked so an atomic index replacement cannot
	// invalidate the lock while another process still holds the old index.
	lock, err := os.OpenFile(s.indexPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return errModelProfilesUnavailable
	}
	defer lock.Close()
	unlock, err := lockModelProfiles(lock)
	if err != nil {
		return err
	}
	defer unlock()
	onDisk, err := os.ReadFile(s.indexPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if s.indexData != nil {
			return errModelProfilesConflict
		}
	case err != nil:
		return errModelProfilesUnavailable
	case s.indexData == nil || !bytes.Equal(onDisk, s.indexData):
		return errModelProfilesConflict
	}
	file, err := os.CreateTemp(filepath.Dir(s.indexPath), ".model-profiles-*.json")
	if err != nil {
		return errModelProfilesUnavailable
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil || os.Rename(file.Name(), s.indexPath) != nil {
		return errModelProfilesUnavailable
	}
	s.index = index
	s.indexData = data
	return nil
}

func (s *modelSettings) removeCredential(account string) {
	if store, ok := s.store.(interface{ Delete(string) error }); ok {
		_ = store.Delete(account)
	}
}

func defaultModelProfileName(model string) string {
	runes := []rune(strings.TrimSpace(model))
	if len(runes) > 100 {
		runes = runes[:100]
	}
	return string(runes)
}

func missingModelProfile() error {
	return fmt.Errorf("%w: 模型配置不存在或无法读取", diagnostic.ErrInvalid)
}
