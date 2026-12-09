package desktop

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"streamanalyzer/internal/acp"
	"streamanalyzer/internal/diagnostic"
)

const settingsHeader = "X-StreamAnalyzer-Settings"

func (s shellHandler) serveModelSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	settings := s.App.modelSettings
	token := s.App.modelSettingsToken
	if settings == nil || token == "" {
		writeSettingsError(w, http.StatusNotFound, "模型设置仅在桌面端可用")
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get(settingsHeader)), []byte(token)) != 1 {
		writeSettingsError(w, http.StatusForbidden, "模型设置请求无效")
		return
	}

	path := r.URL.Path
	isSettings := path == "/model-settings"
	isDiscovery := path == "/model-settings/agents"
	if r.Method == http.MethodGet && (isSettings || isDiscovery) {
		if isDiscovery {
			_ = json.NewEncoder(w).Encode(discoverInstalledACPAgents())
		} else {
			_ = json.NewEncoder(w).Encode(settings.Current())
		}
		return
	}
	isDelete := r.Method == http.MethodDelete
	if isDiscovery || (r.Method != http.MethodPost && !(isSettings && isDelete)) {
		allow := http.MethodPost
		if isSettings {
			allow = "GET, POST, DELETE"
		} else if isDiscovery {
			allow = http.MethodGet
		}
		w.Header().Set("Allow", allow)
		writeSettingsError(w, http.StatusMethodNotAllowed, "模型设置请求方式无效")
		return
	}
	if path == "/model-settings/explain" {
		s.explainWithLocalAgent(w, r)
		return
	}
	if path == "/model-settings/choose-agent" {
		s.chooseAgentFile(w, r)
		return
	}
	if isDelete || path == "/model-settings/activate" {
		var request struct {
			ProfileID string `json:"profile_id"`
		}
		if !decodeModelSettingsRequest(w, r, &request) {
			return
		}
		change := settings.Activate
		if isDelete {
			change = settings.Delete
		}
		view, err := change(request.ProfileID, s.App.server.SetDiagnosticModel)
		writeModelSettingsResult(w, view, err)
		return
	}

	var request modelSettingsRequest
	if !decodeModelSettingsRequest(w, r, &request) {
		return
	}
	if path == "/model-settings/test" {
		testModelSettings(w, r.Context(), settings, request)
		return
	}
	view, err := settings.Save(request, s.App.server.SetDiagnosticModel)
	writeModelSettingsResult(w, view, err)
}

func decodeModelSettingsRequest(w http.ResponseWriter, r *http.Request, request any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeSettingsError(w, http.StatusUnsupportedMediaType, "模型设置需要 JSON")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(request); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeSettingsError(w, http.StatusBadRequest, "模型设置格式错误或超出大小上限")
		return false
	}
	return true
}

func writeModelSettingsResult(w http.ResponseWriter, view modelSettingsView, err error) {
	switch {
	case err == nil:
		_ = json.NewEncoder(w).Encode(view)
	case errors.Is(err, errModelCredentialTooLarge):
		writeSettingsError(w, http.StatusBadRequest, "模型配置超出系统凭据库的容量上限")
	case errors.Is(err, diagnostic.ErrInvalid):
		writeInvalidModelSettings(w, err)
	case errors.Is(err, errModelProfilesConflict):
		writeSettingsError(w, http.StatusConflict, errModelProfilesConflict.Error())
	case errors.Is(err, errModelProfilesUnavailable):
		writeSettingsError(w, http.StatusServiceUnavailable, errModelProfilesUnavailable.Error())
	case errors.Is(err, errModelCredentialsUnavailable):
		writeSettingsError(w, http.StatusServiceUnavailable, errModelCredentialsUnavailable.Error())
	default:
		writeSettingsError(w, http.StatusServiceUnavailable, "无法保存模型设置，请重试")
	}
}

func testModelSettings(w http.ResponseWriter, ctx context.Context, settings *modelSettings, request modelSettingsRequest) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	agent, err := settings.TestConnection(ctx, request)
	switch {
	case err == nil:
		_ = json.NewEncoder(w).Encode(struct {
			ElapsedMS int64     `json:"elapsed_ms"`
			Agent     *acp.Info `json:"agent,omitempty"`
		}{ElapsedMS: time.Since(start).Milliseconds(), Agent: agent})
	case errors.Is(err, diagnostic.ErrInvalid):
		writeInvalidModelSettings(w, err)
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		writeSettingsError(w, http.StatusGatewayTimeout, diagnostic.ModelConnectionMessage(ctx.Err()))
	default:
		writeSettingsError(w, http.StatusBadGateway, diagnostic.ModelConnectionMessage(err))
	}
}

func (s shellHandler) chooseAgentFile(w http.ResponseWriter, r *http.Request) {
	if !decodeModelSettingsRequest(w, r, &struct{}{}) {
		return
	}
	const pickerError = "无法打开文件选择器，请直接填写启动程序路径"
	if s.ChooseAgentFile == nil {
		writeSettingsError(w, http.StatusServiceUnavailable, pickerError)
		return
	}
	path, err := s.ChooseAgentFile(r.Context())
	if err != nil {
		writeSettingsError(w, http.StatusServiceUnavailable, pickerError)
		return
	}
	if path == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !filepath.IsAbs(path) {
		writeSettingsError(w, http.StatusBadRequest, "请选择一个启动程序文件")
		return
	}
	file, err := os.Stat(path)
	if err != nil || !file.Mode().IsRegular() {
		writeSettingsError(w, http.StatusBadRequest, "请选择一个启动程序文件")
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Command string `json:"command"`
	}{Command: path})
}

func (s shellHandler) explainWithLocalAgent(w http.ResponseWriter, r *http.Request) {
	var request struct {
		RunID   string `json:"run_id"`
		Refresh bool   `json:"refresh"`
	}
	if !decodeModelSettingsRequest(w, r, &request) {
		return
	}
	result, err := s.App.server.ExplainWithLocalAgent(r.Context(), request.RunID, request.Refresh)
	switch {
	case err == nil:
		_ = json.NewEncoder(w).Encode(result)
	case errors.Is(err, diagnostic.ErrNotFound):
		writeSettingsError(w, http.StatusNotFound, "找不到排障记录")
	case errors.Is(err, diagnostic.ErrPending):
		writeSettingsError(w, http.StatusConflict, "该记录尚无可用报告")
	case errors.Is(err, diagnostic.ErrModelChanged), errors.Is(err, diagnostic.ErrUnconfigured):
		writeSettingsError(w, http.StatusConflict, "模型配置已更新，请重新选择本地 Agent")
	case errors.Is(err, diagnostic.ErrReportChanged):
		writeSettingsError(w, http.StatusConflict, "排障记录已更新，请刷新报告后重试")
	case errors.Is(err, diagnostic.ErrBusy):
		writeSettingsError(w, http.StatusServiceUnavailable, "当前任务较多，请稍后重试")
	case errors.Is(err, context.DeadlineExceeded):
		writeSettingsError(w, http.StatusGatewayTimeout, "本地 Agent 解读超时，请重试")
	case errors.Is(err, diagnostic.ErrProvider):
		writeSettingsError(w, http.StatusBadGateway, diagnostic.ModelConnectionMessage(err))
	default:
		writeSettingsError(w, http.StatusInternalServerError, "本地 Agent 解读失败，请重试")
	}
}

func writeInvalidModelSettings(w http.ResponseWriter, err error) {
	message := "请检查模型设置"
	if detail, ok := strings.CutPrefix(err.Error(), diagnostic.ErrInvalid.Error()+": "); ok {
		message = detail
	}
	writeSettingsError(w, http.StatusBadRequest, message)
}

func writeSettingsError(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
