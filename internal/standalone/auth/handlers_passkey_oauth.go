package auth

import (
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
)

const (
	pathPasskeyBegin     = "/api/v1/auth/passkey/login/begin"
	pathPasskeyFinish    = "/api/v1/auth/passkey/login/finish"
	pathOAuthPendingExch = "/api/v1/auth/oauth/pending/exchange"
)

var allowedOAuthProviders = map[string]bool{
	"linuxdo":  true,
	"github":   true,
	"google":   true,
	"wechat":   true,
	"dingtalk": true,
	"oidc":     true,
}

// allowedOAuthPayloadKeys is the strict key whitelist for POST /api/session/oauth/complete.
// Verified against Wei-Shaw/sub2api callback query and fragment parameters (see sb2-contract.md S-B2 section).
var allowedOAuthPayloadKeys = map[string]bool{
	"code":                 true,
	"state":                true,
	"error":                true,
	"error_description":    true,
	"error_message":        true,
	"redirect":             true,
	"access_token":         true,
	"refresh_token":        true,
	"expires_in":           true,
	"token_type":           true,
	"pending_oauth_token":  true,
	"mode":                 true,
	"wechat_bind_existing": true,
	"bind":                 true,
	"email":                true,
}

// AllowedOAuthPayloadKeys returns the sorted whitelist of keys accepted in
// POST /api/session/oauth/complete payload objects.
func AllowedOAuthPayloadKeys() []string {
	keys := make([]string, 0, len(allowedOAuthPayloadKeys))
	for k := range allowedOAuthPayloadKeys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

type passkeyFinishRequest struct {
	ChallengeID string          `json:"challenge_id"`
	Credential  json.RawMessage `json:"credential"`
}

type oauthCompleteRequest struct {
	Provider string                     `json:"provider"`
	Payload  map[string]json.RawMessage `json:"payload"`
}

// sanitizeRedirect permits only same-origin relative paths beginning with a single '/'.
// Any protocol-relative URL ("//..."), backslash, control character, or absolute URL is ignored.
func sanitizeRedirect(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") {
		return ""
	}
	if strings.ContainsRune(trimmed, '\\') {
		return ""
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return ""
		}
	}
	if u, err := url.Parse(trimmed); err != nil || u.Scheme != "" || u.Host != "" {
		return ""
	}
	return trimmed
}

func isOAuthProviderEnabled(cfg StandaloneConfigResponse, provider string) bool {
	switch provider {
	case "linuxdo":
		return cfg.OAuth.LinuxDo
	case "github":
		return cfg.OAuth.GitHub
	case "google":
		return cfg.OAuth.Google
	case "wechat":
		return cfg.OAuth.WeChat
	case "dingtalk":
		return cfg.OAuth.DingTalk
	case "oidc":
		return cfg.OAuth.OIDC
	default:
		return false
	}
}

func filterOfficialCookies(incoming []*http.Cookie) []*http.Cookie {
	if len(incoming) == 0 {
		return nil
	}
	out := make([]*http.Cookie, 0, len(incoming))
	for _, ck := range incoming {
		if ck == nil || ck.Name == "" {
			continue
		}
		// Never forward panel session cookies to the local official backend.
		if ck.Name == standalone.CookieName || ck.Name == platform.CookieName {
			continue
		}
		out = append(out, ck)
	}
	return out
}

func (h *handler) postPasskeyBegin(w http.ResponseWriter, r *http.Request) error {
	var body struct{}
	if r.Body != nil && r.Body != http.NoBody && (r.ContentLength > 0 || r.Header.Get("Content-Type") != "") {
		if err := platform.DecodeBodyInto(r, &body); err != nil {
			return err
		}
	}
	cfg := h.buildStandaloneConfig(r.Context())
	if !cfg.PasskeyEnabled {
		return platform.Fail(http.StatusNotFound, "passkey_disabled")
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathPasskeyBegin, "", struct{}{}, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "passkey_failed")
	}
	var out struct {
		SessionToken string          `json:"session_token"`
		Options      json.RawMessage `json:"options"`
	}
	if err := json.Unmarshal(res.Data, &out); err != nil || strings.TrimSpace(out.SessionToken) == "" || len(out.Options) == 0 {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	cid, err := h.challenges.Save(r.Context(), challengePayload{
		Kind:         challengeKindPasskey,
		SessionToken: out.SessionToken,
	})
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, PasskeyBeginResponse{
		ChallengeID: cid,
		Options:     out.Options,
	})
	return nil
}

func (h *handler) postPasskeyFinish(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[passkeyFinishRequest](r)
	if err != nil {
		return err
	}
	if len(req.Credential) == 0 || string(req.Credential) == "null" {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	pending, err := h.challenges.Take(r.Context(), req.ChallengeID, challengeKindPasskey)
	if err != nil {
		return err
	}
	if strings.TrimSpace(pending.SessionToken) == "" {
		return platform.Fail(http.StatusUnauthorized, "challenge_expired")
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	payload := struct {
		SessionToken string          `json:"session_token"`
		Credential   json.RawMessage `json:"credential"`
	}{
		SessionToken: pending.SessionToken,
		Credential:   req.Credential,
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathPasskeyFinish, "", payload, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "passkey_failed")
	}
	var tok officialTokenResp
	if err := json.Unmarshal(res.Data, &tok); err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	return h.createAndRespondSession(w, r, tok, false)
}

func (h *handler) getOAuthStart(w http.ResponseWriter, r *http.Request) error {
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if !allowedOAuthProviders[provider] {
		return platform.Fail(http.StatusNotFound, "oauth_disabled")
	}
	cfg := h.buildStandaloneConfig(r.Context())
	if !isOAuthProviderEnabled(cfg, provider) {
		return platform.Fail(http.StatusNotFound, "oauth_disabled")
	}
	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	redirect := sanitizeRedirect(r.URL.Query().Get("redirect"))
	officialPath := "/api/v1/auth/oauth/" + provider + "/start"
	if redirect != "" {
		officialPath += "?redirect=" + url.QueryEscape(redirect)
	}
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodGet, officialPath, "", nil, nil)
	if upErr != nil {
		return mapOfficialError(upErr, "oauth_failed")
	}
	authorizeURL := strings.TrimSpace(res.Location)
	if authorizeURL == "" && len(res.Data) > 0 {
		var body struct {
			AuthorizeURL string `json:"authorize_url"`
		}
		if err := json.Unmarshal(res.Data, &body); err == nil {
			authorizeURL = strings.TrimSpace(body.AuthorizeURL)
		}
	}
	parsed, err := url.Parse(authorizeURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return platform.Fail(http.StatusBadGateway, "oauth_failed")
	}
	secure := h.isHTTPSOrigin()
	for _, ck := range res.SetCookies {
		if ck == nil || ck.Name == "" || ck.Name == standalone.CookieName || ck.Name == platform.CookieName {
			continue
		}
		copied := *ck
		copied.HttpOnly = true
		copied.Secure = secure
		if copied.SameSite == http.SameSiteDefaultMode {
			copied.SameSite = http.SameSiteLaxMode
		}
		http.SetCookie(w, &copied)
	}
	http.Redirect(w, r, parsed.String(), http.StatusFound)
	return nil
}

func rawStringField(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

func rawInt64Field(m map[string]json.RawMessage, key string) int64 {
	raw, ok := m[key]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if parsed, pErr := strconv.ParseInt(strings.TrimSpace(s), 10, 64); pErr == nil {
			return parsed
		}
	}
	return 0
}

func (h *handler) postOAuthComplete(w http.ResponseWriter, r *http.Request) error {
	req, err := platform.DecodeBody[oauthCompleteRequest](r)
	if err != nil {
		return err
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if !allowedOAuthProviders[provider] {
		return platform.Fail(http.StatusNotFound, "oauth_disabled")
	}
	for k := range req.Payload {
		if !allowedOAuthPayloadKeys[k] {
			return platform.Fail(http.StatusBadRequest, "invalid_request")
		}
	}
	cfg := h.buildStandaloneConfig(r.Context())
	if !isOAuthProviderEnabled(cfg, provider) {
		return platform.Fail(http.StatusNotFound, "oauth_disabled")
	}
	if rawStringField(req.Payload, "error") != "" ||
		rawStringField(req.Payload, "error_description") != "" ||
		rawStringField(req.Payload, "error_message") != "" {
		return platform.Fail(http.StatusBadRequest, "oauth_failed")
	}

	// Case 1: Callback fragment directly delivered an official access token.
	if at := rawStringField(req.Payload, "access_token"); at != "" {
		tok := officialTokenResp{
			AccessToken:  at,
			RefreshToken: rawStringField(req.Payload, "refresh_token"),
			ExpiresIn:    rawInt64Field(req.Payload, "expires_in"),
			TokenType:    rawStringField(req.Payload, "token_type"),
		}
		return h.createAndRespondSession(w, r, tok, false)
	}

	if h.s.OfficialClient == nil {
		return platform.Fail(http.StatusServiceUnavailable, "official_unavailable")
	}
	safeCookies := filterOfficialCookies(r.Cookies())
	redirect := sanitizeRedirect(rawStringField(req.Payload, "redirect"))

	// Case 2: GitHub/Google code + state forwarded to official callback handler.
	if code := rawStringField(req.Payload, "code"); code != "" {
		state := rawStringField(req.Payload, "state")
		if state == "" {
			return platform.Fail(http.StatusBadRequest, "oauth_failed")
		}
		q := url.Values{}
		q.Set("code", code)
		q.Set("state", state)
		res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodGet, "/api/v1/auth/oauth/"+provider+"/callback?"+q.Encode(), "", nil, safeCookies)
		if upErr != nil {
			return mapOfficialError(upErr, "oauth_failed")
		}
		if res.Location != "" {
			return h.handleOAuthRedirectLocation(w, r, provider, redirect, res.Location, res.SetCookies)
		}
		return h.handleOAuthExchangeData(w, r, provider, redirect, res.Data, res.SetCookies)
	}

	// Case 3: LinuxDo/WeChat/OIDC/DingTalk pending exchange via official cookies.
	res, upErr := h.s.OfficialClient.DoAuth(r.Context(), http.MethodPost, pathOAuthPendingExch, "", struct{}{}, safeCookies)
	if upErr != nil {
		return mapOfficialError(upErr, "oauth_failed")
	}
	return h.handleOAuthExchangeData(w, r, provider, redirect, res.Data, res.SetCookies)
}

func (h *handler) handleOAuthRedirectLocation(w http.ResponseWriter, r *http.Request, provider, redirect, location string, cookies []*http.Cookie) error {
	u, err := url.Parse(location)
	if err != nil {
		return platform.Fail(http.StatusBadGateway, "oauth_failed")
	}
	q := u.Query()
	frag, _ := url.ParseQuery(u.Fragment)
	if q.Get("error") != "" || frag.Get("error") != "" || q.Get("error_description") != "" || frag.Get("error_description") != "" {
		return platform.Fail(http.StatusBadRequest, "oauth_failed")
	}
	if at := frag.Get("access_token"); at != "" {
		var exp int64
		if raw := frag.Get("expires_in"); raw != "" {
			exp, _ = strconv.ParseInt(raw, 10, 64)
		}
		return h.createAndRespondSession(w, r, officialTokenResp{
			AccessToken:  at,
			RefreshToken: frag.Get("refresh_token"),
			ExpiresIn:    exp,
			TokenType:    frag.Get("token_type"),
		}, false)
	}
	if frag.Get("pending_oauth_token") != "" || q.Get("pending_oauth_token") != "" || strings.Contains(u.Path, "email-completion") {
		cid, cErr := h.saveOAuthChallenge(r, provider, redirect, cookies)
		if cErr != nil {
			return cErr
		}
		platform.WriteJSON(w, http.StatusOK, ChallengeEmailResponse{RequiresEmail: true, ChallengeID: cid})
		return nil
	}
	return platform.Fail(http.StatusBadGateway, "oauth_failed")
}

func (h *handler) handleOAuthExchangeData(w http.ResponseWriter, r *http.Request, provider, redirect string, raw json.RawMessage, cookies []*http.Cookie) error {
	if len(raw) == 0 {
		return platform.Fail(http.StatusBadGateway, "oauth_failed")
	}
	var probe struct {
		Requires2FA             bool   `json:"requires_2fa"`
		TempToken               string `json:"temp_token"`
		UserEmailMasked         string `json:"user_email_masked"`
		Step                    string `json:"step"`
		RequiresEmailCompletion bool   `json:"requires_email_completion"`
		Error                   string `json:"error"`
	}
	_ = json.Unmarshal(raw, &probe)
	if probe.Error != "" {
		return platform.Fail(http.StatusBadRequest, "oauth_failed")
	}
	if probe.Requires2FA {
		if strings.TrimSpace(probe.TempToken) == "" {
			return platform.Fail(http.StatusBadGateway, "oauth_failed")
		}
		cid, err := h.challenges.Save(r.Context(), challengePayload{
			Kind:      challengeKind2FA,
			TempToken: probe.TempToken,
			Provider:  provider,
			Redirect:  redirect,
		})
		if err != nil {
			return err
		}
		platform.WriteJSON(w, http.StatusOK, Challenge2FAResponse{
			Requires2FA:     true,
			ChallengeID:     cid,
			UserEmailMasked: probe.UserEmailMasked,
		})
		return nil
	}
	if probe.RequiresEmailCompletion || probe.Step == "email_completion" {
		cid, err := h.saveOAuthChallenge(r, provider, redirect, cookies)
		if err != nil {
			return err
		}
		platform.WriteJSON(w, http.StatusOK, ChallengeEmailResponse{
			RequiresEmail: true,
			ChallengeID:   cid,
		})
		return nil
	}
	var tok officialTokenResp
	if err := json.Unmarshal(raw, &tok); err != nil || strings.TrimSpace(tok.AccessToken) == "" {
		return platform.Fail(http.StatusBadGateway, "oauth_failed")
	}
	return h.createAndRespondSession(w, r, tok, false)
}

func (h *handler) saveOAuthChallenge(r *http.Request, provider, redirect string, cookies []*http.Cookie) (string, error) {
	merged := mergeOfficialCookies(filterOfficialCookies(r.Cookies()), cookies)
	stored := make([]storedCookie, 0, len(merged))
	for _, ck := range merged {
		stored = append(stored, storedCookie{Name: ck.Name, Value: ck.Value})
	}
	return h.challenges.Save(r.Context(), challengePayload{
		Kind:     challengeKindOAuth,
		Provider: provider,
		Redirect: redirect,
		Cookies:  stored,
	})
}
