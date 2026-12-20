package sitecall

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const (
	oauthTokenMaxResponseBytes   int64 = 128 << 10
	oauthAccountMaxResponseBytes int64 = 512 << 10
)

type oauthFlowSpec struct {
	endpointID    string
	platform      string
	accountType   string
	exchangePath  string
	useApplyRoute bool
	requireState  bool
	isCookie      bool
}

type oauthCompleteInput struct {
	SessionID   string  `json:"session_id,omitempty"`
	State       string  `json:"state,omitempty"`
	Code        string  `json:"code,omitempty"`
	SessionKey  string  `json:"session_key,omitempty"`
	ProxyID     *int64  `json:"proxy_id,omitempty"`
	ProjectID   string  `json:"project_id,omitempty"`
	OAuthType   string  `json:"oauth_type,omitempty"`
	TierID      string  `json:"tier_id,omitempty"`
	RedirectURI string  `json:"redirect_uri,omitempty"`
	AccountID   *int64  `json:"account_id,omitempty"`
	Name        string  `json:"name,omitempty"`
	GroupIDs    []int64 `json:"group_ids,omitempty"`
	Concurrency *int    `json:"concurrency,omitempty"`
	Priority    *int    `json:"priority,omitempty"`
}

func makeOAuthFlowExec(spec oauthFlowSpec) func(c *Client, ctx context.Context, opID string, body []byte) (json.RawMessage, error) {
	return func(c *Client, ctx context.Context, opID string, body []byte) (json.RawMessage, error) {
		var in oauthCompleteInput
		if len(bytes.TrimSpace(body)) == 0 {
			return nil, newErr(ErrCodeInvalidBody)
		}
		if err := json.Unmarshal(body, &in); err != nil {
			return nil, newErr(ErrCodeInvalidBody)
		}
		if in.AccountID != nil && *in.AccountID < 1 {
			return nil, newErr(ErrCodeInvalidBody)
		}
		if in.AccountID == nil && strings.TrimSpace(in.Name) == "" {
			return nil, newErr(ErrCodeInvalidBody)
		}
		if in.ProxyID != nil && *in.ProxyID < 1 {
			return nil, newErr(ErrCodeInvalidBody)
		}

		exchangeBody := make(map[string]any)
		if spec.isCookie {
			sk := strings.TrimSpace(in.SessionKey)
			if sk == "" {
				return nil, newErr(ErrCodeInvalidBody)
			}
			// Official Sub2API cookie-auth endpoints bind session key under "code".
			exchangeBody["code"] = sk
		} else {
			sid := strings.TrimSpace(in.SessionID)
			code := strings.TrimSpace(in.Code)
			if sid == "" || code == "" {
				return nil, newErr(ErrCodeInvalidBody)
			}
			exchangeBody["session_id"] = sid
			exchangeBody["code"] = code
			st := strings.TrimSpace(in.State)
			if spec.requireState && st == "" {
				return nil, newErr(ErrCodeInvalidBody)
			}
			if st != "" {
				exchangeBody["state"] = st
			}
			if strings.TrimSpace(in.RedirectURI) != "" && (spec.platform == "openai" || spec.platform == "grok") {
				exchangeBody["redirect_uri"] = strings.TrimSpace(in.RedirectURI)
			}
			if spec.platform == "gemini" {
				if strings.TrimSpace(in.OAuthType) != "" {
					exchangeBody["oauth_type"] = strings.TrimSpace(in.OAuthType)
				}
				if strings.TrimSpace(in.TierID) != "" {
					exchangeBody["tier_id"] = strings.TrimSpace(in.TierID)
				}
			}
		}
		if in.ProxyID != nil {
			exchangeBody["proxy_id"] = *in.ProxyID
		}

		exchangeRaw, err := json.Marshal(exchangeBody)
		if err != nil {
			return nil, newErr(ErrCodeInvalidBody)
		}

		// Step 1: Exchange authorization code or session key locally inside Gate.
		// RedactResponseLog=true guarantees upstream tokens never touch even local logs.
		tokenResp, err := c.doEndpoint(
			ctx,
			spec.endpointID+".exchange",
			http.MethodPost,
			spec.exchangePath,
			"",
			exchangeRaw,
			"",
			false,
			false,
			true,
			oauthTokenMaxResponseBytes,
		)
		if err != nil {
			return nil, err
		}

		tokenInfo, err := decodeOAuthTokenInfo(tokenResp)
		if err != nil {
			return nil, err
		}

		creds, extra := buildOAuthAccountPayload(spec.platform, tokenInfo, strings.TrimSpace(in.ProjectID))

		// Step 2: Persist credentials strictly via local official admin API and return only
		// the Account object (never raw TokenInfo) back to Center.
		if in.AccountID != nil {
			if spec.useApplyRoute {
				applyPayload := map[string]any{
					"type":        spec.accountType,
					"credentials": creds,
				}
				if len(extra) > 0 {
					applyPayload["extra"] = extra
				}
				rawApply, mErr := json.Marshal(applyPayload)
				if mErr != nil {
					return nil, newErr(ErrCodeInvalidResponse)
				}
				path := fmt.Sprintf("/api/v1/admin/accounts/%s/apply-oauth-credentials", strconv.FormatInt(*in.AccountID, 10))
				return c.doEndpoint(ctx, spec.endpointID+".apply", http.MethodPost, path, "", rawApply, opID, false, false, true, oauthAccountMaxResponseBytes)
			}
			updatePayload := map[string]any{
				"type":        spec.accountType,
				"credentials": creds,
			}
			if len(extra) > 0 {
				updatePayload["extra"] = extra
			}
			if in.ProxyID != nil {
				updatePayload["proxy_id"] = *in.ProxyID
			}
			rawUpdate, mErr := json.Marshal(updatePayload)
			if mErr != nil {
				return nil, newErr(ErrCodeInvalidResponse)
			}
			path := fmt.Sprintf("/api/v1/admin/accounts/%s", strconv.FormatInt(*in.AccountID, 10))
			return c.doEndpoint(ctx, spec.endpointID+".update", http.MethodPut, path, "", rawUpdate, opID, false, false, true, oauthAccountMaxResponseBytes)
		}

		createPayload := map[string]any{
			"name":        strings.TrimSpace(in.Name),
			"platform":    spec.platform,
			"type":        spec.accountType,
			"credentials": creds,
		}
		if len(extra) > 0 {
			createPayload["extra"] = extra
		}
		if in.ProxyID != nil {
			createPayload["proxy_id"] = *in.ProxyID
		}
		if len(in.GroupIDs) > 0 {
			createPayload["group_ids"] = in.GroupIDs
		}
		if in.Concurrency != nil && *in.Concurrency >= 0 {
			createPayload["concurrency"] = *in.Concurrency
		}
		if in.Priority != nil {
			createPayload["priority"] = *in.Priority
		}
		rawCreate, mErr := json.Marshal(createPayload)
		if mErr != nil {
			return nil, newErr(ErrCodeInvalidResponse)
		}
		return c.doEndpoint(ctx, spec.endpointID+".create", http.MethodPost, "/api/v1/admin/accounts", "", rawCreate, opID, false, false, true, oauthAccountMaxResponseBytes)
	}
}

func decodeOAuthTokenInfo(raw json.RawMessage) (map[string]any, error) {
	var env struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil || env.Code == nil {
		return nil, newErr(ErrCodeInvalidResponse)
	}
	if *env.Code != 0 {
		return nil, newErr(ErrCodeUpstreamErr)
	}
	data := bytes.TrimSpace(env.Data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, newErr(ErrCodeInvalidResponse)
	}
	var info map[string]any
	if err := json.Unmarshal(data, &info); err != nil || info == nil {
		return nil, newErr(ErrCodeInvalidResponse)
	}
	access, _ := info["access_token"].(string)
	if strings.TrimSpace(access) == "" {
		return nil, newErr(ErrCodeInvalidResponse)
	}
	return info, nil
}

func buildOAuthAccountPayload(platform string, token map[string]any, projectIDOverride string) (map[string]any, map[string]any) {
	creds := make(map[string]any)
	extra := make(map[string]any)

	copyNonEmpty := func(dst map[string]any, key string) {
		val, exists := token[key]
		if !exists || val == nil {
			return
		}
		if s, ok := val.(string); ok {
			if strings.TrimSpace(s) == "" {
				return
			}
			dst[key] = s
			return
		}
		dst[key] = val
	}

	switch platform {
	case "anthropic":
		for _, k := range []string{"access_token", "refresh_token", "token_type", "expires_in", "expires_at", "scope", "org_uuid", "account_uuid", "email_address"} {
			copyNonEmpty(creds, k)
		}
		if email, ok := token["email_address"].(string); ok && strings.TrimSpace(email) != "" {
			extra["email"] = strings.TrimSpace(email)
		}
		if org, ok := token["org_uuid"].(string); ok && strings.TrimSpace(org) != "" {
			extra["org_uuid"] = strings.TrimSpace(org)
		}
	case "openai":
		for _, k := range []string{"access_token", "refresh_token", "id_token", "client_id", "auth_mode", "expires_in", "expires_at", "email", "chatgpt_account_id", "chatgpt_user_id", "organization_id", "plan_type", "subscription_expires_at", "is_fedramp"} {
			copyNonEmpty(creds, k)
		}
		if email, ok := token["email"].(string); ok && strings.TrimSpace(email) != "" {
			extra["email"] = strings.TrimSpace(email)
		}
		if pm, ok := token["privacy_mode"].(string); ok && strings.TrimSpace(pm) != "" {
			extra["privacy_mode"] = strings.TrimSpace(pm)
		}
	case "gemini":
		for _, k := range []string{"access_token", "refresh_token", "token_type", "expires_in", "expires_at", "scope", "project_id", "oauth_type", "tier_id"} {
			copyNonEmpty(creds, k)
		}
		if projectIDOverride != "" {
			creds["project_id"] = projectIDOverride
		}
		if rawExtra, ok := token["extra"].(map[string]any); ok {
			for k, v := range rawExtra {
				extra[k] = v
			}
		}
	case "antigravity":
		for _, k := range []string{"access_token", "refresh_token", "token_type", "expires_in", "expires_at", "email", "project_id", "plan_type"} {
			copyNonEmpty(creds, k)
		}
		if projectIDOverride != "" {
			creds["project_id"] = projectIDOverride
		}
	case "grok":
		for _, k := range []string{"access_token", "refresh_token", "id_token", "token_type", "client_id", "scope", "expires_in", "expires_at", "email", "sub", "team_id", "subscription_tier", "entitlement_status"} {
			copyNonEmpty(creds, k)
		}
		for _, k := range []string{"email", "subscription_tier", "entitlement_status"} {
			copyNonEmpty(extra, k)
		}
	default:
		copyNonEmpty(creds, "access_token")
		copyNonEmpty(creds, "refresh_token")
	}

	return creds, extra
}
