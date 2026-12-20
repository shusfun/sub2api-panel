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
	"sync"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const (
	toggleCacheTTL   = 30 * time.Second
	pathPublicConfig = "/api/v1/settings/public"
)

// Deps supplies the runtime dependencies for Register.
type Deps struct {
	// Enabled must be true only in standalone mode; when false, /api/user/* returns 404.
	Enabled      bool
	Origin       string
	Sessions     *standalone.SessionManager
	Official     *official.Client
	Now          func() time.Time
	FeatureCheck func(ctx context.Context, flag string) bool
}

// Register mounts the explicit standalone user proxy route table on mux.
// In center mode (deps.Enabled == false), every /api/user/* request returns 404.
func Register(mux *http.ServeMux, deps Deps) {
	if !deps.Enabled {
		mux.HandleFunc("/api/user/", func(w http.ResponseWriter, r *http.Request) {
			r, end := platform.TraceRequest(r, w, "/api/user/")
			defer end()
			platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "not_found"))
		})
		return
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	p := &proxy{
		deps:    deps,
		toggles: &toggleCache{official: deps.Official, now: deps.Now},
	}
	mux.HandleFunc("/api/user/", func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, "/api/user/")
		defer end()
		platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "not_found"))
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
	toggles *toggleCache
}

type toggleCache struct {
	mu                sync.Mutex
	official          *official.Client
	now               func() time.Time
	loaded            bool
	expiresAt         time.Time
	availableChannels bool
	modelPlaza        bool
}

func (c *toggleCache) enabled(ctx context.Context, flag string) bool {
	if c == nil || c.official == nil {
		return false
	}
	now := c.now()
	c.mu.Lock()
	if c.loaded && now.Before(c.expiresAt) {
		av, mp := c.availableChannels, c.modelPlaza
		c.mu.Unlock()
		return pickToggle(flag, av, mp)
	}
	c.mu.Unlock()

	var wire struct {
		AvailableChannels bool `json:"available_channels_enabled"`
		ModelPlaza        bool `json:"model_plaza_enabled"`
	}
	if err := c.official.DoJSON(ctx, http.MethodGet, pathPublicConfig, "", nil, &wire); err != nil {
		return false
	}
	c.mu.Lock()
	c.loaded = true
	c.expiresAt = now.Add(toggleCacheTTL)
	c.availableChannels = wire.AvailableChannels
	c.modelPlaza = wire.ModelPlaza
	c.mu.Unlock()
	return pickToggle(flag, wire.AvailableChannels, wire.ModelPlaza)
}

func pickToggle(flag string, availableChannels, modelPlaza bool) bool {
	switch flag {
	case FlagAvailableChannels:
		return availableChannels
	case FlagModelPlaza:
		return modelPlaza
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
	if spec.FeatureFlag != "" {
		enabled := false
		if p.deps.FeatureCheck != nil {
			enabled = p.deps.FeatureCheck(r.Context(), spec.FeatureFlag)
		} else {
			enabled = p.toggles.enabled(r.Context(), spec.FeatureFlag)
		}
		if !enabled {
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "not_allowed"))
			return
		}
	}

	officialPath, err := buildOfficialPath(spec, r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	reqBody, err := parseStrictRequestBody(w, r, spec)
	if err != nil {
		writeErr(w, r, err)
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
		writeErr(w, r, err)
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
		if _, err := parseIDString(rawID, false); err != nil {
			return "", platform.Fail(http.StatusBadRequest, "invalid_request")
		}
		path = strings.ReplaceAll(path, "{"+spec.PathParam+"}", rawID)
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
		normalized[k] = v
	}
	if err := validateRequiredFields(spec, normalized); err != nil {
		return nil, err
	}
	return normalized, nil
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

func writeErr(w http.ResponseWriter, r *http.Request, err error) {
	var prob *platform.Problem
	if errors.As(err, &prob) && prob.Code == "invalid_request" {
		id := platform.Meta(r.Context()).Trace
		platform.WriteJSON(w, prob.Status, platform.ProblemResponse{
			Code:   prob.Code,
			Hint:   "请检查请求参数。",
			ID:     id,
			Fields: prob.Fields,
		})
		return
	}
	platform.WriteError(w, r, err)
}
