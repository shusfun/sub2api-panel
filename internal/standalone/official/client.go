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
	"strings"
	"time"

	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/platform"
)

const (
	// DefaultTimeout bounds every request from the standalone panel to the local official Sub2API backend.
	DefaultTimeout = 10 * time.Second
	// DefaultMaxResponseBytes bounds the maximum JSON response body read from the local official backend.
	DefaultMaxResponseBytes int64 = 1 << 20
	maxAllowedResponseBytes int64 = 4 << 20

	pathAuthRefresh = "/api/v1/auth/refresh"
	pathTOTPStatus  = "/api/v1/user/totp/status"
	pathTOTPStepUp  = "/api/v1/user/totp/step-up"
)

// Client calls the co-located official Sub2API HTTP backend strictly over loopback.
// It enforces loopback-only origins, strict timeouts, redirect refusal, response size
// limits, and controlled error mapping without leaking raw upstream responses.
type Client struct {
	baseURL      string
	httpClient   *http.Client
	maxRespBytes int64
}

// Option customizes a loopback official Client.
type Option func(*Client)

// WithTimeout configures the per-request timeout when positive.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		if d > 0 {
			c.httpClient.Timeout = d
		}
	}
}

// WithMaxResponseBytes configures the maximum response body size read from official.
// Values outside (0, 4 MiB] are clamped/ignored.
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) {
		if n > 0 && n <= maxAllowedResponseBytes {
			c.maxRespBytes = n
		}
	}
}

// WithTransport overrides the underlying HTTP RoundTripper while preserving
// redirect refusal and configured timeouts.
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) {
		if rt != nil {
			c.httpClient.Transport = rt
		}
	}
}

// NewClient constructs a loopback-only HTTP client for the local official Sub2API backend.
func NewClient(rawBaseURL string, opts ...Option) (*Client, error) {
	cleanURL, err := gate.ValidateLocalOfficialURL(rawBaseURL)
	if err != nil {
		return nil, err
	}
	c := &Client{
		baseURL: cleanURL,
		httpClient: &http.Client{
			Timeout: DefaultTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		maxRespBytes: DefaultMaxResponseBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	// Re-enforce redirect refusal regardless of options.
	c.httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if c.httpClient.Timeout <= 0 {
		c.httpClient.Timeout = DefaultTimeout
	}
	if c.maxRespBytes <= 0 || c.maxRespBytes > maxAllowedResponseBytes {
		c.maxRespBytes = DefaultMaxResponseBytes
	}
	return c, nil
}

// BaseURL returns the validated, normalized loopback base URL.
func (c *Client) BaseURL() string {
	if c == nil {
		return ""
	}
	return c.baseURL
}

// TokenPair represents official access and refresh tokens returned by /api/v1/auth/refresh
// or login endpoints. It must never be logged or serialized into panel HTTP responses.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

func (TokenPair) String() string   { return "[REDACTED]" }
func (TokenPair) GoString() string { return "[REDACTED]" }

// MarshalJSON refuses to serialize official tokens into JSON payloads.
func (TokenPair) MarshalJSON() ([]byte, error) {
	return nil, errors.New("official: refusing to serialize token pair")
}

// TOTPStatus models the official GET /api/v1/user/totp/status payload.
type TOTPStatus struct {
	Enabled        bool   `json:"enabled"`
	EnabledAt      string `json:"enabled_at,omitempty"`
	FeatureEnabled bool   `json:"feature_enabled"`
}

// TOTPStepUpResult models the official POST /api/v1/user/totp/step-up payload.
type TOTPStepUpResult struct {
	Verified  bool  `json:"verified"`
	ExpiresIn int64 `json:"expires_in"`
}

// RefreshTokens exchanges a refresh token at POST /api/v1/auth/refresh.
// Official rotates the refresh token and invalidates the previous one.
func (c *Client) RefreshTokens(ctx context.Context, refreshToken string) (TokenPair, error) {
	if c == nil {
		return TokenPair{}, platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	}
	rt := strings.TrimSpace(refreshToken)
	if rt == "" {
		return TokenPair{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	req := struct {
		RefreshToken string `json:"refresh_token"`
	}{RefreshToken: rt}
	var pair TokenPair
	if err := c.DoJSON(ctx, http.MethodPost, pathAuthRefresh, "", req, &pair); err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && (prob.Status == http.StatusBadRequest || prob.Status == http.StatusUnauthorized || prob.Status == http.StatusForbidden || prob.Status == http.StatusUnprocessableEntity) {
			return TokenPair{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		return TokenPair{}, err
	}
	if strings.TrimSpace(pair.AccessToken) == "" {
		return TokenPair{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return pair, nil
}

// GetTOTPStatus queries GET /api/v1/user/totp/status using the user's official JWT.
func (c *Client) GetTOTPStatus(ctx context.Context, accessToken string) (TOTPStatus, error) {
	if c == nil {
		return TOTPStatus{}, platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	}
	at := strings.TrimSpace(accessToken)
	if at == "" {
		return TOTPStatus{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	var status TOTPStatus
	if err := c.DoJSON(ctx, http.MethodGet, pathTOTPStatus, at, nil, &status); err != nil {
		return TOTPStatus{}, err
	}
	return status, nil
}

// VerifyTOTPStepUp validates a 6-digit TOTP code against POST /api/v1/user/totp/step-up.
func (c *Client) VerifyTOTPStepUp(ctx context.Context, accessToken, code string) (TOTPStepUpResult, error) {
	if c == nil {
		return TOTPStepUpResult{}, platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	}
	at := strings.TrimSpace(accessToken)
	if at == "" {
		return TOTPStepUpResult{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
	}
	trimmed := strings.TrimSpace(code)
	if !platform.OTPPattern.MatchString(trimmed) {
		return TOTPStepUpResult{}, platform.Fail(http.StatusForbidden, "totp_required")
	}
	req := struct {
		Code string `json:"code"`
	}{Code: trimmed}
	var out TOTPStepUpResult
	if err := c.DoJSON(ctx, http.MethodPost, pathTOTPStepUp, at, req, &out); err != nil {
		return TOTPStepUpResult{}, err
	}
	if !out.Verified {
		return TOTPStepUpResult{}, platform.Fail(http.StatusForbidden, "totp_required")
	}
	return out, nil
}

// DoJSON sends an optional JSON request body to the validated loopback official backend
// and decodes the official {code, data} response envelope into out (when non-nil).
func (c *Client) DoJSON(ctx context.Context, method, path, bearerToken string, reqBody, out any) error {
	raw, err := c.DoEnvelope(ctx, method, path, bearerToken, reqBody)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if err := json.Unmarshal(trimmed, out); err != nil {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return nil
}

// DoEnvelope executes a loopback HTTP request against path (must start with "/")
// and returns the raw JSON "data" field from an official {code: 0, data: ...} envelope.
func (c *Client) DoEnvelope(ctx context.Context, method, path, bearerToken string, reqBody any) (json.RawMessage, error) {
	if c == nil || c.httpClient == nil || c.baseURL == "" {
		return nil, platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
	}
	if !validRelativePath(path) {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	var body io.Reader
	var contentType string
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body = bytes.NewReader(encoded)
		contentType = "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if tok := strings.TrimSpace(bearerToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	info := platform.Meta(ctx)
	if info.Trace != "" {
		req.Header.Set("X-Request-ID", info.Trace)
	}
	start := time.Now()
	res, err := c.httpClient.Do(req)
	route, _, _ := strings.Cut(path, "?")
	if err != nil {
		slog.Info("local official request failed", "trace_id", info.Trace, "method", method, "route", route, "elapsed_ms", time.Since(start).Milliseconds())
		return nil, mapTransportError(err)
	}
	defer res.Body.Close()
	slog.Info("local official request", "trace_id", info.Trace, "method", method, "route", route, "status", res.StatusCode, "elapsed_ms", time.Since(start).Milliseconds())

	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, mapHTTPStatus(res.StatusCode)
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, c.maxRespBytes+1))
	if err != nil {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if int64(len(payload)) > c.maxRespBytes {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	if err := dec.Decode(&env); err != nil {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if env.Code == nil || *env.Code != 0 {
		return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return env.Data, nil
}

func validRelativePath(p string) bool {
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
		return false
	}
	if strings.ContainsAny(p, "\\\r\n\t ") {
		return false
	}
	route, _, _ := strings.Cut(p, "?")
	for _, seg := range strings.Split(route, "/") {
		if seg == ".." {
			return false
		}
	}
	return true
}

func mapTransportError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return platform.Fail(http.StatusGatewayTimeout, "upstream_unavailable")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return platform.Fail(http.StatusGatewayTimeout, "upstream_unavailable")
	}
	return platform.Fail(http.StatusServiceUnavailable, "upstream_unavailable")
}

func mapHTTPStatus(status int) error {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return platform.Fail(status, "operation_rejected")
	case http.StatusUnauthorized:
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	case http.StatusForbidden:
		return platform.Fail(http.StatusForbidden, "not_allowed")
	case http.StatusNotFound:
		return platform.Fail(http.StatusNotFound, "not_found")
	case http.StatusConflict:
		return platform.Fail(http.StatusConflict, "conflict")
	case http.StatusLocked:
		return platform.Fail(http.StatusLocked, "official_confirmation_required")
	case http.StatusTooManyRequests:
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	default:
		return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
	}
}
