package desktop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"streamanalyzer/internal/acp"
	"streamanalyzer/internal/diagnostic"
)

const modelCredentialService = "Stream Analyzer Model Settings"

var (
	errModelCredentialNotFound     = errors.New("model settings credential not found")
	errModelCredentialsUnavailable = errors.New("无法访问系统凭据库，请检查凭据库是否已解锁")
	errModelCredentialTooLarge     = errors.New("模型配置超出系统凭据库的长度限制")
	errModelSettingsCorrupt        = errors.New("已保存的模型配置无法加载，请重新保存设置")
	errModelSettingsFallback       = errors.New("环境变量中的模型配置无效，请在桌面端重新填写")
	errModelProfilesUnavailable    = errors.New("无法读写模型配置列表，请检查数据目录")
	errModelProfilesConflict       = errors.New("另一个窗口正在保存或已更新模型配置，请重新打开应用后再试")
)

type modelCredentialStore interface {
	Get(account string) (string, error)
	Set(account, value string) error
}

type modelSettingsRequest struct {
	ProfileID   string  `json:"profile_id,omitempty"`
	ProfileName string  `json:"profile_name,omitempty"`
	NewProfile  bool    `json:"new_profile,omitempty"`
	ImageInput  *string `json:"image_input,omitempty"`
	Provider    string  `json:"provider"`
	BaseURL     string  `json:"base_url"`
	Model       string  `json:"model"`
	ACPCommand  string  `json:"acp_command,omitempty"`
	ACPArgs     string  `json:"acp_args,omitempty"`
	APIKey      string  `json:"api_key,omitempty"`
	ClearAPIKey bool    `json:"clear_api_key,omitempty"`
}

type modelSettingsView struct {
	modelProfileConfigView
	ActiveProfileID string             `json:"active_profile_id"`
	Profiles        []modelProfileView `json:"profiles"`
	Warning         string             `json:"warning,omitempty"`
}

type modelProfileView struct {
	modelProfileConfigView
	ID   string `json:"id"`
	Name string `json:"name"`
}

type modelProfileConfigView struct {
	ImageInput string `json:"image_input"`
	Provider   string `json:"provider"`
	BaseURL    string `json:"base_url"`
	Model      string `json:"model"`
	ACPCommand string `json:"acp_command,omitempty"`
	ACPArgs    string `json:"acp_args,omitempty"`
	HasAPIKey  bool   `json:"has_api_key"`
}

type modelCredential struct {
	diagnostic.ModelConfig
	Name string `json:"name,omitempty"`
	Key  string `json:"api_key,omitempty"`
}

type modelSettings struct {
	mu              sync.Mutex
	account         string
	store           modelCredentialStore
	indexPath       string
	index           modelProfilesIndex
	indexData       []byte
	indexErr        error
	profiles        map[string]modelCredential
	activeProfileID string
	current         diagnostic.ModelConfig
	fallback        diagnostic.ModelConfig
	fallbackModel   diagnostic.Explainer
	legacyNeedsRead bool
	warning         string
}

func openModelSettings(dataDir string, fallback diagnostic.ModelConfig) (*modelSettings, diagnostic.Explainer, error) {
	return openModelSettingsWithStore(dataDir, fallback, systemModelCredentialStore{})
}

func openModelSettingsWithStore(dataDir string, fallback diagnostic.ModelConfig, store modelCredentialStore) (*modelSettings, diagnostic.Explainer, error) {
	settings := &modelSettings{
		account: modelCredentialAccount(dataDir), store: store,
		indexPath: filepath.Join(dataDir, "model-profiles.json"),
		profiles:  make(map[string]modelCredential),
	}
	fallback = fallback.Normalize()
	fallbackModel, fallbackErr := fallback.NewExplainer()
	if fallbackModel != nil {
		settings.fallback, settings.fallbackModel = fallback, fallbackModel
	}
	warning := settings.loadProfiles()
	explainer := settings.fallbackModel
	settings.current = settings.fallback
	if profile, ok := settings.profiles[settings.index.Active]; ok {
		explainer, _ = profile.ModelConfig.NewExplainer()
		settings.current = profile.ModelConfig
		settings.activeProfileID = settings.index.Active
	} else if fallbackErr != nil {
		warning = errors.Join(warning, errModelSettingsFallback)
	}
	if warning != nil {
		settings.warning = warning.Error()
	}
	return settings, explainer, warning
}

func modelCredentialAccount(dataDir string) string {
	if absolute, err := filepath.Abs(dataDir); err == nil {
		dataDir = absolute
	}
	if canonical, err := filepath.EvalSymlinks(dataDir); err == nil {
		dataDir = canonical
	}
	hash := sha256.Sum256([]byte(dataDir))
	return hex.EncodeToString(hash[:])
}

func (s *modelSettings) Current() modelSettingsView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view()
}

func (s *modelSettings) Save(input modelSettingsRequest, apply func(diagnostic.Explainer)) (modelSettingsView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.indexErr != nil {
		return modelSettingsView{}, s.indexErr
	}
	if s.legacyNeedsRead {
		if err := s.loadLegacyProfile(); errors.Is(err, errModelCredentialsUnavailable) {
			return modelSettingsView{}, err
		}
	}
	id, base, err := s.draftBase(input)
	if err != nil {
		return modelSettingsView{}, err
	}
	next, err := resolveModelDraft(input, base)
	if err != nil {
		return modelSettingsView{}, err
	}
	explainer, err := next.NewExplainer()
	if err != nil {
		return modelSettingsView{}, err
	}
	name := strings.TrimSpace(input.ProfileName)
	if utf8.RuneCountInString(name) > 100 {
		return modelSettingsView{}, fmt.Errorf("%w: 配置名称最多 100 个字符", diagnostic.ErrInvalid)
	}
	if name == "" {
		name = s.profiles[id].Name
	}
	if name == "" {
		name = defaultModelProfileName(next.Model)
	}
	if id == "" {
		id = rand.Text()
	}
	profile := modelCredential{ModelConfig: next, Name: name, Key: next.APIKey}
	if err := s.saveProfile(id, profile); err != nil {
		return modelSettingsView{}, err
	}

	s.applyProfile(id, next, explainer, apply)
	return s.view(), nil
}

func (s *modelSettings) TestConnection(ctx context.Context, input modelSettingsRequest) (*acp.Info, error) {
	s.mu.Lock()
	_, base, err := s.draftBase(input)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	next, err := resolveModelDraft(input, base)
	if err != nil {
		return nil, err
	}
	if next.Provider == diagnostic.ProviderACP {
		info, err := next.TestACPConnection(ctx)
		return &info, err
	}
	return nil, next.TestConnection(ctx)
}

func (s *modelSettings) draftBase(input modelSettingsRequest) (string, diagnostic.ModelConfig, error) {
	if input.NewProfile {
		if input.ProfileID != "" {
			return "", diagnostic.ModelConfig{}, fmt.Errorf("%w: 新建配置不能指定现有配置", diagnostic.ErrInvalid)
		}
		return "", diagnostic.ModelConfig{}, nil
	}
	if input.ProfileID == "" {
		return s.activeProfileID, s.current, nil
	}
	profile, ok := s.profiles[input.ProfileID]
	if !ok {
		return "", diagnostic.ModelConfig{}, missingModelProfile()
	}
	return input.ProfileID, profile.ModelConfig, nil
}

// resolveModelDraft applies the same credential rules for saving and testing.
func resolveModelDraft(input modelSettingsRequest, base diagnostic.ModelConfig) (diagnostic.ModelConfig, error) {
	provider := strings.TrimSpace(input.Provider)
	if provider == "" || (!strings.EqualFold(provider, diagnostic.ProviderACP) && strings.TrimSpace(input.Model) == "") {
		return diagnostic.ModelConfig{}, fmt.Errorf("%w: 请选择厂商并填写模型名", diagnostic.ErrInvalid)
	}
	mode := base.ImageInput
	if input.ImageInput != nil {
		mode = *input.ImageInput
	}
	next := diagnostic.ModelConfig{
		Provider: provider, BaseURL: input.BaseURL, Model: input.Model, APIKey: input.APIKey, ImageInput: mode,
		ACPCommand: input.ACPCommand, ACPArgs: input.ACPArgs,
	}.Normalize()
	if next.Provider == diagnostic.ProviderACP {
		if next.ACPCommand != "" {
			return next, nil
		}
		if base.Provider == diagnostic.ProviderACP && base.ACPCommand != "" {
			next.ACPCommand, next.ACPArgs = base.ACPCommand, base.ACPArgs
		} else {
			agent, err := discoverInstalledACPAgents().defaultAgent()
			if err != nil {
				return diagnostic.ModelConfig{}, err
			}
			next.ACPCommand, next.ACPArgs = agent.Command, agent.Args
		}
		return next.Normalize(), nil
	}
	if input.ClearAPIKey && next.APIKey != "" {
		return diagnostic.ModelConfig{}, fmt.Errorf("%w: 清除 API Key 时请留空密钥输入框", diagnostic.ErrInvalid)
	}
	if !input.ClearAPIKey && next.APIKey == "" &&
		next.Provider == base.Provider && next.BaseURL == base.BaseURL {
		next.APIKey = base.APIKey
	}
	return next, nil
}

func (s *modelSettings) view() modelSettingsView {
	profiles := make([]modelProfileView, 0, len(s.profiles))
	for _, entry := range s.index.Profiles {
		if profile, ok := s.profiles[entry.ID]; ok {
			profiles = append(profiles, modelProfileView{
				modelProfileConfigView: modelConfigView(profile.ModelConfig),
				ID:                     entry.ID, Name: profile.Name,
			})
		}
	}
	return modelSettingsView{
		modelProfileConfigView: modelConfigView(s.current),
		ActiveProfileID:        s.activeProfileID, Profiles: profiles, Warning: s.warning,
	}
}

func modelConfigView(config diagnostic.ModelConfig) modelProfileConfigView {
	mode := config.ImageInput
	if mode == "" {
		mode = diagnostic.ImageInputAuto
	}
	return modelProfileConfigView{
		ImageInput: mode,
		Provider:   config.Provider, BaseURL: config.BaseURL, Model: config.Model,
		ACPCommand: config.ACPCommand, ACPArgs: config.ACPArgs,
		HasAPIKey: config.APIKey != "",
	}
}
