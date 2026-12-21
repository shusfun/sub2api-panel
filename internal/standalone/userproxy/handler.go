package userproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

// Deps supplies the runtime dependencies for Register.
type Deps struct {
	// Enabled must be true only in standalone mode; when false, /api/user/* and /api/public/* return 404.
	Enabled      bool
	Origin       string
	Sessions     *standalone.SessionManager
	Official     *official.Client
	KV           platform.KV
	ClientIP     func(*http.Request) string
	Now          func() time.Time
	FeatureCheck func(ctx context.Context, flag string) bool
}

// Register mounts the explicit standalone user proxy and public route tables on mux.
// In center mode (deps.Enabled == false), every /api/user/* and /api/public/* request returns 404.
func Register(mux *http.ServeMux, deps Deps) {
	notFound := func(pattern string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			r, end := platform.TraceRequest(r, w, pattern)
			defer end()
			platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "not_found"))
		}
	}
	if !deps.Enabled {
		mux.HandleFunc("/api/user/", notFound("/api/user/"))
		mux.HandleFunc("/api/public/", notFound("/api/public/"))
		return
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	p := &proxy{
		deps:    deps,
		limiter: standalone.NewRateLimiter(deps.KV, deps.Now),
	}
	mux.HandleFunc("/api/user/", notFound("/api/user/"))
	mux.HandleFunc("/api/public/", notFound("/api/public/"))
	mux.HandleFunc("GET /api/public/key-usage", func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, "GET /api/public/key-usage")
		defer end()
		p.handlePublicKeyUsage(w, r)
	})
	mux.HandleFunc("GET /api/public/model-plaza", func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, "GET /api/public/model-plaza")
		defer end()
		p.handlePublicModelPlaza(w, r)
	})
	for _, spec := range BuildRouteTable() {
		pattern := spec.Method + " " + spec.PanelPath
		route := spec
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			r, end := platform.TraceRequest(r, w, pattern)
			defer end()
			p.handle(w, r, route)
		})
	}
}

type proxy struct {
	deps    Deps
	limiter *standalone.RateLimiter
}

var (
	rlTOTPSendCodeIP   = standalone.RateRule{Scope: "user:totp-sendcode:ip", Limit: 10, Window: time.Minute}
	rlTOTPSendCodeUser = standalone.RateRule{Scope: "user:totp-sendcode:user", Limit: 3, Window: time.Minute}
)

func (p *proxy) clientIP(r *http.Request) string {
	if p.deps.ClientIP != nil {
		return p.deps.ClientIP(r)
	}
	return platform.ClientIP(r, nil)
}

func (p *proxy) featureEnabled(ctx context.Context, flag string) bool {
	if p.deps.FeatureCheck != nil {
		return p.deps.FeatureCheck(ctx, flag)
	}
	snap, ok := p.deps.Official.GetPublicSettings(ctx)
	if !ok {
		return false
	}
	switch flag {
	case FlagAvailableChannels:
		return snap.AvailableChannelsEnabled
	case FlagModelPlaza:
		return snap.ModelPlazaEnabled
	case FlagMCP:
		return snap.MCPEnabled
	default:
		return false
	}
}

func (p *proxy) handle(w http.ResponseWriter, r *http.Request, spec RouteSpec) {
	if p.deps.Sessions == nil || p.deps.Official == nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "service_unavailable"))
		return
	}
	now := p.deps.Now()
	sess, err := p.deps.Sessions.Authenticate(w, r, p.deps.Origin, now)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	if strings.HasPrefix(spec.PanelPath, "/api/user/mcp/") {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
	}
	if spec.FeatureFlag != "" {
		if !p.featureEnabled(r.Context(), spec.FeatureFlag) {
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "not_allowed"))
			return
		}
	}
	if spec.PanelPath == "/api/user/mcp/authorize" {
		if spec.Method == http.MethodGet {
			p.handleMCPAuthorizePreview(w, r, spec, sess, now)
			return
		}
		if spec.Method == http.MethodPost {
			p.handleMCPAuthorizeDecide(w, r, spec, sess, now)
			return
		}
	}
	if spec.Method == http.MethodPost && spec.PanelPath == "/api/user/totp/send-code" {
		if err := p.limiter.CheckIPEmail(
			r.Context(),
			rlTOTPSendCodeIP,
			rlTOTPSendCodeUser,
			p.clientIP(r),
			strconv.FormatInt(sess.OfficialUserID(), 10),
		); err != nil {
			platform.WriteError(w, r, err)
			return
		}
	}

	officialPath, err := buildOfficialPath(spec, r)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	reqBody, err := parseStrictRequestBody(w, r, spec)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}

	var projected any
	err = p.callOfficialWithRefresh(w, r, sess, now, func(accessToken string) error {
		raw, cErr := p.deps.Official.DoEnvelope(r.Context(), spec.Method, officialPath, accessToken, reqBody)
		if cErr != nil {
			return cErr
		}
		out, pErr := spec.Project(raw)
		if pErr != nil {
			return pErr
		}
		projected = out
		return nil
	})
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, projected)
}

func (p *proxy) callOfficialWithRefresh(
	w http.ResponseWriter,
	r *http.Request,
	sess *standalone.Session,
	now time.Time,
	fn func(accessToken string) error,
) error {
	accessToken, err := p.deps.Sessions.OpenAccessToken(sess, now)
	if err != nil {
		var prob *platform.Problem
		if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
			standalone.ClearSessionCookie(w, strings.HasPrefix(p.deps.Origin, "https://"))
		}
		return err
	}
	err = fn(accessToken)
	var prob *platform.Problem
	if errors.As(err, &prob) && prob.Status == http.StatusUnauthorized {
		refreshed, rErr := p.deps.Sessions.RefreshIfNeeded(r.Context(), sess, accessToken, now)
		if rErr != nil {
			standalone.ClearSessionCookie(w, strings.HasPrefix(p.deps.Origin, "https://"))
			return platform.Fail(http.StatusUnauthorized, "sign_in_required")
		}
		return fn(refreshed)
	}
	return err
}

func buildOfficialPath(spec RouteSpec, r *http.Request) (string, error) {
	path := spec.OfficialPath
	if spec.PathParam != "" {
		rawID := strings.TrimSpace(r.PathValue(spec.PathParam))
		if spec.PathParam == "grant_id" {
			if !mcpGrantIDPattern.MatchString(rawID) {
				return "", platform.Fail(http.StatusBadRequest, "invalid_request")
			}
			path = strings.ReplaceAll(path, "{"+spec.PathParam+"}", url.PathEscape(rawID))
		} else {
			if _, err := parseIDString(rawID, false); err != nil {
				return "", platform.Fail(http.StatusBadRequest, "invalid_request")
			}
			path = strings.ReplaceAll(path, "{"+spec.PathParam+"}", rawID)
		}
	}
	if len(spec.QueryFields) == 0 {
		return path, nil
	}
	allowed := make(map[string]bool, len(spec.QueryFields))
	for _, k := range spec.QueryFields {
		allowed[k] = true
	}
	in := r.URL.Query()
	out := url.Values{}
	for _, k := range spec.QueryFields {
		val := strings.TrimSpace(in.Get(k))
		if val == "" || !allowed[k] {
			continue
		}
		if k == "api_key_id" || k == "group_id" {
			if _, err := parseIDString(val, false); err != nil {
				return "", platform.Fail(http.StatusBadRequest, "invalid_request")
			}
		}
		out.Set(k, val)
	}
	if encoded := out.Encode(); encoded != "" {
		return path + "?" + encoded, nil
	}
	return path, nil
}

func parseStrictRequestBody(w http.ResponseWriter, r *http.Request, spec RouteSpec) (any, error) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return nil, nil
	}
	if r.Body == nil {
		if len(spec.ReqFields) == 0 || spec.AllowEmptyBody {
			return nil, nil
		}
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	r.Body = http.MaxBytesReader(w, r.Body, platform.MaxBody)
	raw, err := io.ReadAll(io.LimitReader(r.Body, platform.MaxBody+1))
	if err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if int64(len(raw)) > platform.MaxBody {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		if len(spec.ReqFields) == 0 || spec.AllowEmptyBody {
			return nil, nil
		}
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if len(spec.ReqFields) == 0 {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
	if ct != "application/json" {
		return nil, platform.Fail(http.StatusUnsupportedMediaType, "json_required")
	}
	if trimmed[0] != '{' {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	var fields map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(&fields); err != nil {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	allowed := make(map[string]bool, len(spec.ReqFields))
	for _, k := range spec.ReqFields {
		allowed[k] = true
	}
	for k := range fields {
		if !allowed[k] {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
		}
	}
	microsReqKeyMap := map[string]string{
		"balance_notify_threshold_micros": "balance_notify_threshold",
		"quota_micros":                    "quota",
		"rate_limit_5h_micros":            "rate_limit_5h",
		"rate_limit_1d_micros":            "rate_limit_1d",
		"rate_limit_7d_micros":            "rate_limit_7d",
	}
	normalized := make(map[string]json.RawMessage, len(fields))
	for k, v := range fields {
		if k == "group_id" {
			conv, cErr := normalizeOptionalID(v)
			if cErr != nil {
				return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
			}
			normalized[k] = conv
			continue
		}
		if dst, isMicros := microsReqKeyMap[k]; isMicros {
			conv, cErr := normalizeNonNegMicrosToDecimal(v, k == "balance_notify_threshold_micros")
			if cErr != nil {
				return nil, platform.Fail(http.StatusBadRequest, "invalid_request")
			}
			normalized[dst] = conv
			continue
		}
		normalized[k] = v
	}
	if err := validateRequiredFields(spec, normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

func normalizeNonNegMicrosToDecimal(raw json.RawMessage, allowNull bool) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("userproxy: empty micros")
	}
	if bytes.Equal(trimmed, []byte("null")) {
		if !allowNull {
			return nil, errors.New("userproxy: null micros not allowed")
		}
		return json.RawMessage("null"), nil
	}
	v, err := strconv.ParseInt(string(trimmed), 10, 64)
	if err != nil || v < 0 || v > 1_000_000_000*fleetproto.MicroScale {
		return nil, errors.New("userproxy: invalid micros integer")
	}
	encoded, err := json.Marshal(fleetproto.MicrosToDecimalNumber(v))
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func normalizeOptionalID(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage("null"), nil
	}
	var id FlexID
	if err := json.Unmarshal(trimmed, &id); err != nil {
		return nil, err
	}
	if id == "" {
		return json.RawMessage("null"), nil
	}
	n, err := parseIDString(id.String(), false)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(strconv.FormatInt(n, 10)), nil
}

func validateRequiredFields(spec RouteSpec, fields map[string]json.RawMessage) error {
	requireNonEmptyStr := func(key string, minLen int) error {
		raw, ok := fields[key]
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil || len(strings.TrimSpace(s)) < minLen {
			return platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		return nil
	}
	switch spec.Method + " " + spec.PanelPath {
	case http.MethodPut + " /api/user/profile/password":
		if err := requireNonEmptyStr("old_password", 1); err != nil {
			return err
		}
		if err := requireNonEmptyStr("new_password", 6); err != nil {
			return err
		}
	case http.MethodPost + " /api/user/keys":
		if err := requireNonEmptyStr("name", 1); err != nil {
			return err
		}
	case http.MethodPost + " /api/user/redeem":
		if err := requireNonEmptyStr("code", 1); err != nil {
			return err
		}
	case http.MethodPost + " /api/user/totp/enable":
		if err := requireNonEmptyStr("totp_code", 6); err != nil {
			return err
		}
		var code string
		if err := json.Unmarshal(fields["totp_code"], &code); err != nil || !platform.OTPPattern.MatchString(strings.TrimSpace(code)) {
			return platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		if err := requireNonEmptyStr("setup_token", 1); err != nil {
			return err
		}
	}
	return nil
}
