package official

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
)

const (
	// PathPublicSettings is the local official public settings endpoint.
	PathPublicSettings = "/api/v1/settings/public"
	// PathPublicKeyUsage is the local official gateway key usage endpoint.
	PathPublicKeyUsage = "/v1/usage"

	// PublicSettingsCacheTTL bounds how long successful public settings are cached.
	PublicSettingsCacheTTL = 30 * time.Second
	// PublicSettingsFailCacheTTL bounds how long failed public settings lookups are cached.
	PublicSettingsFailCacheTTL = 5 * time.Second
)

// PublicSettings holds the single cached snapshot of GET /api/v1/settings/public
// shared across standalone auth config mapping, userproxy feature gates, public
// model-plaza gating, and router CSP headers.
type PublicSettings struct {
	Raw                      json.RawMessage
	AvailableChannelsEnabled bool
	ModelPlazaEnabled        bool
	ModelPlazaRequireAuth    bool
	MCPEnabled               bool
	HomeContent              string
}

type publicSettingsCache struct {
	mu      sync.Mutex
	cached  PublicSettings
	hasData bool
	ok      bool
	expires time.Time
}

// GetPublicSettings returns the cached public settings snapshot from the local
// official backend. On failure, ok is false and callers must fail closed.
// Memory is strictly bounded to a single entry and no background goroutines run.
func (c *Client) GetPublicSettings(ctx context.Context) (PublicSettings, bool) {
	if c == nil || c.httpClient == nil || c.baseURL == "" {
		return PublicSettings{}, false
	}
	nowFn := c.nowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()

	c.settings.mu.Lock()
	if c.settings.hasData && now.Before(c.settings.expires) {
		val := clonePublicSettings(c.settings.cached)
		ok := c.settings.ok
		c.settings.mu.Unlock()
		return val, ok
	}
	c.settings.mu.Unlock()

	res, upErr := c.DoAuth(ctx, http.MethodGet, PathPublicSettings, "", nil, nil)
	var snap PublicSettings
	ok := false
	if upErr == nil && len(res.Data) > 0 {
		var summary struct {
			AvailableChannels bool   `json:"available_channels_enabled"`
			ModelPlaza        bool   `json:"model_plaza_enabled"`
			PlazaRequireAuth  bool   `json:"model_plaza_require_auth"`
			MCPEnabled        bool   `json:"mcp_enabled"`
			HomeContent       string `json:"home_content"`
		}
		if json.Unmarshal(res.Data, &summary) == nil {
			snap = PublicSettings{
				Raw:                      bytes.Clone(res.Data),
				AvailableChannelsEnabled: summary.AvailableChannels,
				ModelPlazaEnabled:        summary.ModelPlaza,
				ModelPlazaRequireAuth:    summary.PlazaRequireAuth,
				MCPEnabled:               summary.MCPEnabled,
				HomeContent:              summary.HomeContent,
			}
			ok = true
		}
	}

	ttl := PublicSettingsFailCacheTTL
	if ok {
		ttl = PublicSettingsCacheTTL
	}
	c.settings.mu.Lock()
	c.settings.cached = snap
	c.settings.hasData = true
	c.settings.ok = ok
	c.settings.expires = now.Add(ttl)
	c.settings.mu.Unlock()

	return clonePublicSettings(snap), ok
}

func clonePublicSettings(s PublicSettings) PublicSettings {
	if s.Raw != nil {
		s.Raw = bytes.Clone(s.Raw)
	}
	return s
}

// GetPublicKeyUsage calls the local official gateway GET /v1/usage endpoint using
// the caller-supplied API key in the Authorization header. Unlike /api/v1/* routes,
// GET /v1/usage returns a direct JSON object without a {code, data} envelope.
// The API key is never logged, cached, or placed in any URL query parameter.
func (c *Client) GetPublicKeyUsage(ctx context.Context, apiKey string, query url.Values) (json.RawMessage, *UpstreamError) {
	if c == nil || c.httpClient == nil || c.baseURL == "" {
		return nil, &UpstreamError{Status: http.StatusServiceUnavailable}
	}
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, &UpstreamError{Status: http.StatusUnauthorized, Reason: "API_KEY_REQUIRED"}
	}
	target := PathPublicKeyUsage
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+target, nil)
	if err != nil {
		return nil, &UpstreamError{Status: http.StatusBadRequest}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	info := platform.Meta(ctx)
	if info.Trace != "" {
		req.Header.Set("X-Request-ID", info.Trace)
	}
	start := time.Now()
	res, err := c.httpClient.Do(req)
	if err != nil {
		slog.Info("local official key usage request failed", "trace_id", info.Trace, "elapsed_ms", time.Since(start).Milliseconds())
		status := http.StatusServiceUnavailable
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		} else {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				status = http.StatusGatewayTimeout
			}
		}
		return nil, &UpstreamError{Status: status}
	}
	defer res.Body.Close()
	slog.Info("local official key usage request", "trace_id", info.Trace, "status", res.StatusCode, "elapsed_ms", time.Since(start).Milliseconds())

	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return nil, &UpstreamError{Status: http.StatusBadGateway}
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, c.maxRespBytes+1))
	if err != nil || int64(len(payload)) > c.maxRespBytes {
		return nil, &UpstreamError{Status: http.StatusBadGateway}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, &UpstreamError{
			Status: res.StatusCode,
			Reason: extractGatewayErrorReason(payload),
		}
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, &UpstreamError{Status: http.StatusBadGateway}
	}
	return json.RawMessage(trimmed), nil
}

func extractGatewayErrorReason(payload []byte) string {
	var env struct {
		Reason string `json:"reason"`
		Code   string `json:"code"`
		Error  struct {
			Type string `json:"type"`
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &env); err != nil {
		return ""
	}
	for _, candidate := range []string{env.Reason, env.Code, env.Error.Code, env.Error.Type} {
		if clean := sanitizeReason(candidate); clean != "" {
			return clean
		}
	}
	return ""
}
