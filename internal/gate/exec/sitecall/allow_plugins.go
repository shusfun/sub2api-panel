package sitecall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"

	"sub2api-panel/internal/fleetproto"
)

const (
	pluginConfigMaxBytes int64 = 4 << 20
	pluginDetailMaxBytes int64 = 512 << 10
	pluginListMaxBytes   int64 = 2 << 20
)

func init() {
	RegisterPlugins(DefaultRegistry())
}

// RegisterPlugins registers the allowlisted official Sub2API gateway plugin
// admin endpoints (/api/v1/admin/plugins*).
func RegisterPlugins(r *Registry) {
	if r == nil {
		return
	}
	idRule := map[string]ParamRule{"id": ParamDigits}

	r.MustRegister(Endpoint{
		ID:                "plugins.list",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/plugins",
		RedactResponseLog: true,
		MaxResponseBytes:  pluginListMaxBytes,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/plugins/:id",
		PathParams:        idRule,
		RedactResponseLog: true,
		MaxResponseBytes:  pluginDetailMaxBytes,
	})
	r.MustRegister(Endpoint{
		ID:                 "plugins.enable",
		Kind:               fleetproto.CommandSiteMutate,
		Method:             http.MethodPost,
		PathTemplate:       "/api/v1/admin/plugins/:id/enable",
		PathParams:         idRule,
		AllowedBody:        []string{"accept_untested", "rollout_percent"},
		SendIdempotencyKey: true,
		RedactResponseLog:  true,
		MaxResponseBytes:   pluginDetailMaxBytes,
	})
	r.MustRegister(Endpoint{
		ID:                 "plugins.disable",
		Kind:               fleetproto.CommandSiteMutate,
		Method:             http.MethodPost,
		PathTemplate:       "/api/v1/admin/plugins/:id/disable",
		PathParams:         idRule,
		SendIdempotencyKey: true,
		RedactResponseLog:  true,
		MaxResponseBytes:   pluginDetailMaxBytes,
	})
	r.MustRegister(Endpoint{
		ID:                 "plugins.delete",
		Kind:               fleetproto.CommandSiteMutate,
		Method:             http.MethodDelete,
		PathTemplate:       "/api/v1/admin/plugins/:id",
		PathParams:         idRule,
		SendIdempotencyKey: true,
		RedactResponseLog:  true,
		MaxResponseBytes:   64 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.config.get",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/plugins/:id/config",
		PathParams:        idRule,
		RawJSON:           true,
		RedactResponseLog: true,
		MaxResponseBytes:  pluginConfigMaxBytes,
		LocalExec:         execPluginConfigGet,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.config.update",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPut,
		PathTemplate:      "/api/v1/admin/plugins/:id/config",
		PathParams:        idRule,
		RawJSON:           true,
		RedactResponseLog: true,
		MaxResponseBytes:  pluginConfigMaxBytes,
		LocalExec:         execPluginConfigUpdate,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.test",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/plugins/:id/test",
		PathParams:        idRule,
		RedactResponseLog: true,
		MaxResponseBytes:  256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.status",
		Kind:              fleetproto.CommandSiteQuery,
		Method:            http.MethodGet,
		PathTemplate:      "/api/v1/admin/plugins/:id/status",
		PathParams:        idRule,
		RedactResponseLog: true,
		MaxResponseBytes:  256 << 10,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.upload",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/plugins/upload",
		AllowedBody:       []string{"stage_id", "sha256", "size", "filename"},
		RedactResponseLog: true,
		MaxResponseBytes:  pluginDetailMaxBytes,
		LocalExec:         execPluginUpload,
	})
	r.MustRegister(Endpoint{
		ID:                "plugins.ui_session",
		Kind:              fleetproto.CommandSiteMutate,
		Method:            http.MethodPost,
		PathTemplate:      "/api/v1/admin/plugins/:id/ui-session",
		PathParams:        idRule,
		RedactResponseLog: true,
		MaxResponseBytes:  64 << 10,
	})
}

func execPluginConfigGet(c *Client, ctx context.Context, _ string, _ []byte) (json.RawMessage, error) {
	id := pathParamFromCtx(ctx, "id")
	if !validatePathParamValue(id, ParamDigits) {
		return nil, newErr(ErrCodeInvalidPathParam)
	}
	raw, err := c.doEndpointMode(ctx, "plugins.config.get", http.MethodGet, "/api/v1/admin/plugins/"+id+"/config", "", nil, "", false, false, true, pluginConfigMaxBytes, true)
	if err != nil {
		return nil, err
	}
	redacted, err := RedactPluginConfig(raw, nil)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(redacted)
	if err != nil {
		return nil, newErr(ErrCodeInvalidResponse)
	}
	return out, nil
}

func execPluginConfigUpdate(c *Client, ctx context.Context, opID string, body []byte) (json.RawMessage, error) {
	id := pathParamFromCtx(ctx, "id")
	if !validatePathParamValue(id, ParamDigits) {
		return nil, newErr(ErrCodeInvalidPathParam)
	}
	var env struct {
		Config json.RawMessage `json:"config"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	incoming := env.Config
	if len(incoming) == 0 {
		// Also accept a direct config object payload when callers omit the wrapper.
		incoming = body
	}
	cfgPath := "/api/v1/admin/plugins/" + id + "/config"
	existing, err := c.doEndpointMode(ctx, "plugins.config.get", http.MethodGet, cfgPath, "", nil, "", false, false, true, pluginConfigMaxBytes, true)
	if err != nil {
		return nil, err
	}
	merged, err := MergePluginConfig(existing, incoming)
	if err != nil {
		return nil, err
	}
	saved, err := c.doEndpointMode(ctx, "plugins.config.update", http.MethodPut, cfgPath, "", merged, opID, false, true, true, pluginConfigMaxBytes, true)
	if err != nil {
		return nil, err
	}
	redacted, err := RedactPluginConfig(saved, nil)
	if err != nil {
		return nil, err
	}
	out, err := json.Marshal(redacted)
	if err != nil {
		return nil, newErr(ErrCodeInvalidResponse)
	}
	return out, nil
}

type pluginUploadCmdPayload struct {
	StageID  string `json:"stage_id"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	Filename string `json:"filename"`
}

func execPluginUpload(c *Client, ctx context.Context, opID string, body []byte) (json.RawMessage, error) {
	if c.fetchPluginStage == nil {
		return nil, newErr(ErrCodeStageUnavailable)
	}
	var in pluginUploadCmdPayload
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	stageID := strings.TrimSpace(in.StageID)
	wantSHA := strings.ToLower(strings.TrimSpace(in.SHA256))
	filename := sanitizePluginFilename(in.Filename)
	if stageID == "" || !validatePathParamValue(stageID, ParamSlug) || len(wantSHA) != 64 || in.Size <= 0 || in.Size > MaxPluginUploadBytes {
		return nil, newErr(ErrCodeInvalidBody)
	}
	blob, err := c.fetchPluginStage(ctx, stageID, opID)
	if err != nil {
		return nil, newErr(ErrCodeStageUnavailable)
	}
	if int64(len(blob.Data)) == 0 || int64(len(blob.Data)) > MaxPluginUploadBytes || int64(len(blob.Data)) != in.Size {
		return nil, newErr(ErrCodeStageHashMismatch)
	}
	sum := sha256.Sum256(blob.Data)
	gotSHA := hex.EncodeToString(sum[:])
	if gotSHA != wantSHA || (blob.SHA256 != "" && !strings.EqualFold(blob.SHA256, wantSHA)) {
		return nil, newErr(ErrCodeStageHashMismatch)
	}
	if name := sanitizePluginFilename(blob.Filename); name != "" {
		filename = name
	}
	return c.doMultipartFile(ctx, "plugins.upload", "/api/v1/admin/plugins/upload", "plugin", filename, blob.Data, opID, pluginDetailMaxBytes)
}

func sanitizePluginFilename(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" || strings.ContainsAny(base, "\\\r\n\t\"'") {
		return "plugin.s2plugin"
	}
	if !strings.HasSuffix(strings.ToLower(base), ".s2plugin") {
		return "plugin.s2plugin"
	}
	return base
}
