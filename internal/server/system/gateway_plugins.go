package system

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	gatewayPluginsPath     = "/admin/gateway-plugins"
	maxPluginUploadReqSize = gatehub.MaxPluginStageFileBytes + (1 << 20)
	pluginUploadTimeout    = 90 * time.Second
)

var pluginNumericIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)

func (h *handler) gatewayPluginRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api"+gatewayPluginsPath, false, h.gatewayPluginsList)
	h.s.Route(mux, "GET /api"+gatewayPluginsPath+"/{id}", false, h.gatewayPluginGet)
	h.s.RouteWithLimit(mux, "POST /api"+gatewayPluginsPath+"/upload", false, maxPluginUploadReqSize, h.gatewayPluginUpload)
	h.s.Route(mux, "POST /api"+gatewayPluginsPath+"/{id}/enable", false, h.gatewayPluginEnable)
	h.s.Route(mux, "POST /api"+gatewayPluginsPath+"/{id}/disable", false, h.gatewayPluginDisable)
	h.s.Route(mux, "DELETE /api"+gatewayPluginsPath+"/{id}", false, h.gatewayPluginDelete)
	h.s.Route(mux, "GET /api"+gatewayPluginsPath+"/{id}/config", false, h.gatewayPluginConfigGet)
	h.s.RouteWithLimit(mux, "PUT /api"+gatewayPluginsPath+"/{id}/config", false, 4<<20, h.gatewayPluginConfigUpdate)
	h.s.Route(mux, "POST /api"+gatewayPluginsPath+"/{id}/test", false, h.gatewayPluginTest)
	h.s.Route(mux, "GET /api"+gatewayPluginsPath+"/{id}/status", false, h.gatewayPluginStatus)
	h.s.Route(mux, "POST /api"+gatewayPluginsPath+"/{id}/ui-session", false, h.gatewayPluginUISession)
}

func validateGatewayPluginID(id string) error {
	if !pluginNumericIDPattern.MatchString(strings.TrimSpace(id)) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	return nil
}

func (h *handler) gatewayPluginsList(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.GatewayPluginListView](h.s, r.Context(), siteID, "plugins.list", nil, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginGet(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.GatewayPluginView](h.s, r.Context(), siteID, "plugins.get", map[string]string{"id": id}, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginEnable(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		TOTP           string `json:"totp"`
		AcceptUntested bool   `json:"accept_untested"`
		RolloutPercent *int   `json:"rollout_percent"`
	}](r)
	if err != nil {
		return err
	}
	rollout := 100
	if input.RolloutPercent != nil {
		rollout = *input.RolloutPercent
	}
	if rollout < 0 || rollout > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.GatewayPluginView](h.s, r.Context(), siteID, "plugins.enable", map[string]string{"id": id}, nil, map[string]any{
		"accept_untested": input.AcceptUntested,
		"rollout_percent": rollout,
	}, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginDisable(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	var totp string
	if r.ContentLength > 0 {
		input, err := platform.DecodeBody[struct {
			TOTP string `json:"totp"`
		}](r)
		if err != nil {
			return err
		}
		totp = input.TOTP
	}
	if err := h.s.RequireOptionalStepUp(r, a, totp); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.GatewayPluginView](h.s, r.Context(), siteID, "plugins.disable", map[string]string{"id": id}, nil, nil, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginDelete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	totp := strings.TrimSpace(r.Header.Get("X-TOTP-Code"))
	if r.ContentLength > 0 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		input, err := platform.DecodeBody[struct {
			TOTP string `json:"totp"`
		}](r)
		if err != nil {
			return err
		}
		if input.TOTP != "" {
			totp = input.TOTP
		}
	}
	if err := h.s.RequireOptionalStepUp(r, a, totp); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.GatewayPluginAckView](h.s, r.Context(), siteID, "plugins.delete", map[string]string{"id": id}, nil, nil, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginConfigGet(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.GatewayPluginConfigView](h.s, r.Context(), siteID, "plugins.config.get", map[string]string{"id": id}, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginConfigUpdate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	if strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0] != "application/json" {
		return platform.Fail(http.StatusUnsupportedMediaType, "json_required")
	}
	var input struct {
		TOTP   string          `json:"totp"`
		Config json.RawMessage `json:"config"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, (4<<20)+1))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil || len(input.Config) == 0 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	var obj map[string]any
	if err := json.Unmarshal(input.Config, &obj); err != nil || obj == nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.GatewayPluginConfigView](h.s, r.Context(), siteID, "plugins.config.update", map[string]string{"id": id}, nil, map[string]any{
		"config": input.Config,
	}, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginTest(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	var totp string
	if r.ContentLength > 0 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		input, err := platform.DecodeBody[struct {
			TOTP string `json:"totp"`
		}](r)
		if err != nil {
			return err
		}
		totp = input.TOTP
	}
	if err := h.s.RequireOptionalStepUp(r, a, totp); err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.GatewayPluginTestView](h.s, r.Context(), siteID, "plugins.test", map[string]string{"id": id}, nil, nil, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginStatus(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.GatewayPluginStatusView](h.s, r.Context(), siteID, "plugins.status", map[string]string{"id": id}, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginUISession(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	if !h.s.IsStandalone() {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	_ = siteID
	id := strings.TrimSpace(r.PathValue("id"))
	if err := validateGatewayPluginID(id); err != nil {
		return err
	}
	data, err := h.s.CreateStandalonePluginUISession(r.Context(), a.Standalone, id)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) gatewayPluginUpload(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	totp := strings.TrimSpace(r.FormValue("totp"))
	if totp == "" {
		totp = strings.TrimSpace(r.Header.Get("X-TOTP-Code"))
	}
	file, header, err := r.FormFile("plugin")
	if err != nil || header == nil {
		return platform.FailField("plugin", "请选择有效的 .s2plugin 文件")
	}
	defer func() { _ = file.Close() }()
	filename := filepath.Base(strings.TrimSpace(header.Filename))
	if filename == "" || !strings.HasSuffix(strings.ToLower(filename), ".s2plugin") {
		return platform.FailField("plugin", "插件包扩展名必须是 .s2plugin")
	}
	if err := h.s.RequireOptionalStepUp(r, a, totp); err != nil {
		return err
	}

	// Standalone proxies directly to local official Sub2API with the admin JWT.
	if h.s.IsStandalone() {
		data, rErr := io.ReadAll(io.LimitReader(file, gatehub.MaxPluginStageFileBytes+1))
		if rErr != nil || int64(len(data)) <= 4 || int64(len(data)) > gatehub.MaxPluginStageFileBytes {
			return platform.FailField("plugin", "插件包大小超出限制或无效")
		}
		if data[0] != 'P' || data[1] != 'K' || data[2] != 0x03 || data[3] != 0x04 {
			return platform.FailField("plugin", "插件包不是有效的 ZIP 格式")
		}
		view, uErr := h.s.UploadStandalonePlugin(r.Context(), a.Standalone, filename, data)
		return platform.Send(w, http.StatusCreated, view, uErr)
	}

	// Center stages into bounded TTL storage and sends a signed reference command to Gate.
	if h.s.GateHub == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	deviceID, err := h.s.GateHub.SelectOnlineSiteDeviceID(r.Context(), siteID)
	if err != nil {
		if errors.Is(err, gatehub.ErrGateOffline) {
			return platform.Fail(http.StatusServiceUnavailable, "gate_offline")
		}
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	var opRand [12]byte
	_, _ = rand.Read(opRand[:])
	opID := "plg_" + hex.EncodeToString(opRand[:])
	rec, err := h.s.GateHub.StagePlugin(deviceID, opID, filename, file)
	if err != nil {
		switch {
		case errors.Is(err, gatehub.ErrPluginStageLimit):
			return platform.Fail(http.StatusTooManyRequests, "rate_limited")
		default:
			return platform.FailField("plugin", "插件包校验失败，请确认是有效的 .s2plugin 文件且未超大小上限")
		}
	}
	defer h.s.GateHub.DeleteStagedPlugin(rec.StageID)

	raw, err := h.s.SiteMutate(r.Context(), siteID, "plugins.upload", nil, nil, map[string]any{
		"stage_id": rec.StageID,
		"sha256":   rec.SHA256,
		"size":     rec.Size,
		"filename": rec.Filename,
	}, opID, pluginUploadTimeout)
	if err != nil {
		return err
	}
	view, ok := raw.(sitecall.GatewayPluginView)
	if !ok {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusCreated, view, nil)
}
