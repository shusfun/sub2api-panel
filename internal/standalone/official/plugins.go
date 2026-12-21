package official

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"

	"sub2api-panel/internal/platform"
)

// UploadPluginMultipart proxies a validated .s2plugin archive directly to the
// co-located official Sub2API POST /api/v1/admin/plugins/upload endpoint using
// the authenticated admin's official JWT.
func (c *Client) UploadPluginMultipart(ctx context.Context, accessToken, filename string, data []byte) (json.RawMessage, error) {
	if c == nil || c.httpClient == nil || c.baseURL == "" {
		return nil, platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	}
	tok := strings.TrimSpace(accessToken)
	if tok == "" {
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	base := filepath.Base(strings.TrimSpace(filename))
	if base == "" || !strings.HasSuffix(strings.ToLower(base), ".s2plugin") {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("plugin", base)
	if err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if _, err := part.Write(data); err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if err := mw.Close(); err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/admin/plugins/upload", &buf)
	if err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tok)
	if info := platform.Meta(ctx); info.Trace != "" {
		req.Header.Set("X-Request-ID", info.Trace)
	}
	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, mapTransportError(err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, mapHTTPStatus(res.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, c.maxRespBytes+1))
	if err != nil || int64(len(payload)) > c.maxRespBytes {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if !json.Valid(bytes.TrimSpace(payload)) {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return json.RawMessage(bytes.TrimSpace(payload)), nil
}

// CreatePluginUISession invokes POST /api/v1/admin/plugins/:id/ui-session on the
// co-located official Sub2API backend using the authenticated admin JWT.
func (c *Client) CreatePluginUISession(ctx context.Context, accessToken, pluginID string) (json.RawMessage, error) {
	if c == nil || c.httpClient == nil || c.baseURL == "" {
		return nil, platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	}
	tok := strings.TrimSpace(accessToken)
	if tok == "" {
		return nil, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	data, err := c.DoEnvelope(ctx, http.MethodPost, "/api/v1/admin/plugins/"+pluginID+"/ui-session", tok, nil)
	if err != nil {
		return nil, err
	}
	// Wrap back into standard official envelope so center sitecall mapper can validate uniformly.
	wrapped, err := json.Marshal(struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}{Code: 0, Data: data})
	if err != nil {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return wrapped, nil
}
