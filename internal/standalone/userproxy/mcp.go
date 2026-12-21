package userproxy

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const (
	mcpMaxParamLen      = 4096
	mcpAuthorizeMaxBody = 16 << 10
)

var mcpAllowedQueryKeys = []string{
	"response_type",
	"client_id",
	"redirect_uri",
	"scope",
	"state",
	"code_challenge",
	"code_challenge_method",
	"resource",
}

type mcpAuthorizeParams struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	Scope               string `json:"scope,omitempty"`
	State               string `json:"state,omitempty"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
	Resource            string `json:"resource"`
}

func validateMCPAuthorizeParams(p mcpAuthorizeParams) error {
	for _, v := range []string{
		p.ResponseType,
		p.ClientID,
		p.RedirectURI,
		p.Scope,
		p.State,
		p.CodeChallenge,
		p.CodeChallengeMethod,
		p.Resource,
	} {
		if len(v) > mcpMaxParamLen {
			return platform.Fail(http.StatusBadRequest, "invalid_request")
		}
	}
	if p.ResponseType != "code" || p.CodeChallengeMethod != "S256" {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if strings.TrimSpace(p.ClientID) == "" ||
		!isSafeMCPRedirectURI(p.RedirectURI) ||
		!isSafeMCPResourceURL(p.Resource) ||
		!mcpCodeChallengePattern.MatchString(p.CodeChallenge) {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if p.Scope != "" && p.Scope != "mcp" {
		return platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	return nil
}

func parseMCPAuthorizeQuery(r *http.Request) (mcpAuthorizeParams, string, error) {
	allowed := make(map[string]bool, len(mcpAllowedQueryKeys))
	for _, k := range mcpAllowedQueryKeys {
		allowed[k] = true
	}
	rawQuery := r.URL.Query()
	for k, vals := range rawQuery {
		if !allowed[k] || len(vals) != 1 {
			return mcpAuthorizeParams{}, "", platform.Fail(http.StatusBadRequest, "invalid_request")
		}
	}
	p := mcpAuthorizeParams{
		ResponseType:        rawQuery.Get("response_type"),
		ClientID:            rawQuery.Get("client_id"),
		RedirectURI:         rawQuery.Get("redirect_uri"),
		Scope:               rawQuery.Get("scope"),
		State:               rawQuery.Get("state"),
		CodeChallenge:       rawQuery.Get("code_challenge"),
		CodeChallengeMethod: rawQuery.Get("code_challenge_method"),
		Resource:            rawQuery.Get("resource"),
	}
	if err := validateMCPAuthorizeParams(p); err != nil {
		return mcpAuthorizeParams{}, "", err
	}
	out := url.Values{}
	for _, k := range mcpAllowedQueryKeys {
		val := rawQuery.Get(k)
		if val != "" {
			out.Set(k, val)
		}
	}
	return p, out.Encode(), nil
}

func mapMCPOfficialError(upErr *official.UpstreamError) error {
	if upErr == nil {
		return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
	}
	switch upErr.Reason {
	case "STEP_UP_REQUIRED":
		return platform.Fail(http.StatusForbidden, "totp_required")
	case "STEP_UP_TOTP_NOT_ENABLED":
		return platform.Fail(http.StatusForbidden, "totp_setup_required")
	case "STEP_UP_UNAVAILABLE":
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	case "MCP_GRANT_LIMIT":
		return platform.Fail(http.StatusConflict, "conflict")
	case "MCP_GRANT_NOT_FOUND":
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	switch upErr.Status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return platform.Fail(upErr.Status, "operation_rejected")
	case http.StatusUnauthorized:
		return platform.Fail(http.StatusUnauthorized, "sign_in_required")
	case http.StatusForbidden:
		return platform.Fail(http.StatusForbidden, "not_allowed")
	case http.StatusNotFound:
		return platform.Fail(http.StatusNotFound, "not_found")
	case http.StatusConflict:
		return platform.Fail(http.StatusConflict, "conflict")
	case http.StatusTooManyRequests:
		return platform.Fail(http.StatusTooManyRequests, "rate_limited")
	case http.StatusServiceUnavailable:
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	default:
		return platform.Fail(http.StatusBadGateway, "upstream_unavailable")
	}
}

func (p *proxy) handleMCPAuthorizePreview(w http.ResponseWriter, r *http.Request, spec RouteSpec, sess *standalone.Session, now time.Time) {
	params, encoded, err := parseMCPAuthorizeQuery(r)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	target := spec.OfficialPath + "?" + encoded
	var out MCPConsentView
	err = p.callOfficialWithRefresh(w, r, sess, now, func(accessToken string) error {
		res, upErr := p.deps.Official.DoAuth(r.Context(), http.MethodGet, target, accessToken, nil, nil)
		if upErr != nil {
			return mapMCPOfficialError(upErr)
		}
		proj, pErr := projectMCPConsent(res.Data)
		if pErr != nil {
			return pErr
		}
		view := proj.(MCPConsentView)
		if view.ClientID != params.ClientID ||
			view.RedirectURI != params.RedirectURI ||
			view.Resource != params.Resource ||
			view.Scope != "mcp" {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		out = view
		return nil
	})
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}

type mcpAuthorizeDecisionBody struct {
	Authorization *mcpAuthorizeParams `json:"authorization"`
	Approved      *bool               `json:"approved"`
	Scope         string              `json:"scope"`
	ReadOnly      *bool               `json:"read_only"`
	TOTP          string              `json:"totp"`
}

func parseMCPAuthorizeBody(w http.ResponseWriter, r *http.Request) (mcpAuthorizeDecisionBody, error) {
	var body mcpAuthorizeDecisionBody
	if r.Body == nil {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	ct := strings.ToLower(strings.TrimSpace(strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]))
	if ct != "application/json" {
		return body, platform.Fail(http.StatusUnsupportedMediaType, "json_required")
	}
	r.Body = http.MaxBytesReader(w, r.Body, mcpAuthorizeMaxBody)
	raw, err := io.ReadAll(io.LimitReader(r.Body, mcpAuthorizeMaxBody+1))
	if err != nil || len(raw) > mcpAuthorizeMaxBody {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if body.Authorization == nil || body.Approved == nil || body.ReadOnly == nil {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if err := validateMCPAuthorizeParams(*body.Authorization); err != nil {
		return body, err
	}
	if body.Scope != "user" && body.Scope != "admin" {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	if body.TOTP != "" && !platform.OTPPattern.MatchString(strings.TrimSpace(body.TOTP)) {
		return body, platform.Fail(http.StatusBadRequest, "invalid_request")
	}
	return body, nil
}

func (p *proxy) handleMCPAuthorizeDecide(w http.ResponseWriter, r *http.Request, spec RouteSpec, sess *standalone.Session, now time.Time) {
	body, err := parseMCPAuthorizeBody(w, r)
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	approved := *body.Approved
	readOnly := *body.ReadOnly
	scope := body.Scope
	if !approved {
		scope = "user"
		readOnly = true
	}
	if approved && scope == "admin" && sess.OfficialRole() != standalone.RoleAdmin {
		platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "not_allowed"))
		return
	}
	totpCode := strings.TrimSpace(body.TOTP)
	// Strip panel-only totp field before forwarding to official (which rejects unknown fields).
	officialReq := struct {
		Authorization mcpAuthorizeParams `json:"authorization"`
		Approved      bool               `json:"approved"`
		Scope         string             `json:"scope"`
		ReadOnly      bool               `json:"read_only"`
	}{
		Authorization: *body.Authorization,
		Approved:      approved,
		Scope:         scope,
		ReadOnly:      readOnly,
	}

	var out MCPAuthorizeResultView
	err = p.callOfficialWithRefresh(w, r, sess, now, func(accessToken string) error {
		if approved && scope == "admin" {
			if totpCode != "" {
				if _, vErr := p.deps.Official.VerifyTOTPStepUp(r.Context(), accessToken, totpCode); vErr != nil {
					return vErr
				}
			} else if !readOnly {
				// Official enforces EnforceStepUpAlways on admin write grants regardless of step_up_enabled.
				st, sErr := p.deps.Official.GetTOTPStatus(r.Context(), accessToken)
				if sErr != nil {
					return platform.Fail(http.StatusForbidden, "totp_required")
				}
				if !st.Enabled {
					return platform.Fail(http.StatusForbidden, "totp_setup_required")
				}
				return platform.Fail(http.StatusForbidden, "totp_required")
			}
		}
		res, upErr := p.deps.Official.DoAuth(r.Context(), http.MethodPost, spec.OfficialPath, accessToken, officialReq, nil)
		if upErr != nil {
			return mapMCPOfficialError(upErr)
		}
		proj, pErr := projectMCPAuthorizeResult(res.Data)
		if pErr != nil {
			return pErr
		}
		view := proj.(MCPAuthorizeResultView)
		if !validateMCPAuthorizeRedirectURL(view.RedirectURL, body.Authorization.RedirectURI) {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		out = view
		return nil
	})
	if err != nil {
		platform.WriteError(w, r, err)
		return
	}
	platform.WriteJSON(w, http.StatusOK, out)
}
