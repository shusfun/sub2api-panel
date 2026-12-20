package pool

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func oauthStartEndpoint(plat, mode string) (string, bool) {
	switch plat {
	case "openai":
		return "pool.oauth.start.openai", true
	case "anthropic":
		if mode == "setup-token" {
			return "pool.oauth.start.anthropic_setup", true
		}
		return "pool.oauth.start.anthropic", true
	case "gemini":
		return "pool.oauth.start.gemini", true
	case "antigravity":
		return "pool.oauth.start.antigravity", true
	case "grok":
		return "pool.oauth.start.grok", true
	default:
		return "", false
	}
}

func (h *handler) oauthStart(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Platform    string `json:"platform"`
		Mode        string `json:"mode,omitempty"`
		ProxyID     *int64 `json:"proxy_id,omitempty"`
		ProjectID   string `json:"project_id,omitempty"`
		OAuthType   string `json:"oauth_type,omitempty"`
		TierID      string `json:"tier_id,omitempty"`
		RedirectURI string `json:"redirect_uri,omitempty"`
	}](r)
	if err != nil || input.ProxyID != nil && *input.ProxyID < 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	endpointID, ok := oauthStartEndpoint(input.Platform, input.Mode)
	if !ok {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	payload := map[string]any{}
	if input.ProxyID != nil {
		payload["proxy_id"] = *input.ProxyID
	}
	if input.ProjectID != "" {
		payload["project_id"] = input.ProjectID
	}
	if input.OAuthType != "" {
		payload["oauth_type"] = input.OAuthType
	}
	if input.TierID != "" {
		payload["tier_id"] = input.TierID
	}
	if input.RedirectURI != "" {
		payload["redirect_uri"] = input.RedirectURI
	}
	res, err := siteMutateAs[sitecall.PoolOAuthStartView](h, r.Context(), siteID, endpointID, nil, nil, payload, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	if res.AuthURL == "" || res.SessionID == "" {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	platform.WriteJSON(w, http.StatusOK, res)
	return nil
}

func oauthCompleteEndpoint(plat, mode string) (string, bool, bool) {
	switch plat {
	case "openai":
		return "pool.oauth.complete.openai", true, true
	case "anthropic":
		if mode == "setup-token" {
			return "pool.oauth.complete.anthropic_setup", false, true
		}
		if mode != "" && mode != "oauth" {
			return "", false, false
		}
		return "pool.oauth.complete.anthropic", false, true
	case "gemini":
		return "pool.oauth.complete.gemini", true, true
	case "antigravity":
		return "pool.oauth.complete.antigravity", true, true
	case "grok":
		return "pool.oauth.complete.grok", false, true
	default:
		return "", false, false
	}
}

func (h *handler) oauthComplete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Platform    string  `json:"platform"`
		Mode        string  `json:"mode,omitempty"`
		SessionID   string  `json:"session_id"`
		State       string  `json:"state,omitempty"`
		Code        string  `json:"code"`
		ProjectID   string  `json:"project_id,omitempty"`
		OAuthType   string  `json:"oauth_type,omitempty"`
		TierID      string  `json:"tier_id,omitempty"`
		RedirectURI string  `json:"redirect_uri,omitempty"`
		ProxyID     *int64  `json:"proxy_id,omitempty"`
		AccountID   *int64  `json:"account_id,omitempty"`
		Name        string  `json:"name,omitempty"`
		GroupIDs    []int64 `json:"group_ids,omitempty"`
		Concurrency *int    `json:"concurrency,omitempty"`
		Priority    *int    `json:"priority,omitempty"`
	}](r)
	if err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	endpointID, requireState, ok := oauthCompleteEndpoint(input.Platform, input.Mode)
	if !ok {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	sid := strings.TrimSpace(input.SessionID)
	code := strings.TrimSpace(input.Code)
	state := strings.TrimSpace(input.State)
	name := strings.TrimSpace(input.Name)
	if sid == "" || len(sid) > 256 || code == "" || len(code) > 4096 || len(state) > 512 || (requireState && state == "") {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.ProxyID != nil && *input.ProxyID < 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.AccountID != nil && *input.AccountID < 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.AccountID == nil && (name == "" || len(name) > 100) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Concurrency != nil && (*input.Concurrency < 0 || *input.Concurrency > 10000) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Priority != nil && (*input.Priority < -1000 || *input.Priority > 10000) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if len(input.GroupIDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, gid := range input.GroupIDs {
		if gid < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if input.OAuthType != "" && input.Platform == "gemini" {
		switch input.OAuthType {
		case "code_assist", "google_one", "ai_studio":
		default:
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	payload := map[string]any{
		"session_id": sid,
		"code":       code,
	}
	if state != "" {
		payload["state"] = state
	}
	if input.ProxyID != nil {
		payload["proxy_id"] = *input.ProxyID
	}
	if p := strings.TrimSpace(input.ProjectID); p != "" {
		payload["project_id"] = p
	}
	if input.OAuthType != "" {
		payload["oauth_type"] = input.OAuthType
	}
	if input.TierID != "" {
		payload["tier_id"] = strings.TrimSpace(input.TierID)
	}
	if input.RedirectURI != "" {
		payload["redirect_uri"] = strings.TrimSpace(input.RedirectURI)
	}
	status := http.StatusCreated
	if input.AccountID != nil {
		payload["account_id"] = *input.AccountID
		status = http.StatusOK
	} else {
		payload["name"] = name
		if len(input.GroupIDs) > 0 {
			payload["group_ids"] = input.GroupIDs
		}
		if input.Concurrency != nil {
			payload["concurrency"] = *input.Concurrency
		}
		if input.Priority != nil {
			payload["priority"] = *input.Priority
		}
	}
	raw, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, endpointID, nil, nil, payload, "", poolSyncTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	return platform.Send(w, status, view, err)
}

func (h *handler) importAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Kind           string   `json:"kind"`
		Name           string   `json:"name,omitempty"`
		Notes          *string  `json:"notes,omitempty"`
		Items          []string `json:"items"`
		ProxyID        *int64   `json:"proxy_id,omitempty"`
		GroupIDs       []int64  `json:"group_ids,omitempty"`
		Concurrency    *int     `json:"concurrency,omitempty"`
		Priority       *int     `json:"priority,omitempty"`
		RateMultiplier *float64 `json:"rate_multiplier,omitempty"`
		UpdateExisting bool     `json:"update_existing,omitempty"`
	}](r)
	if err != nil || len(input.Items) == 0 || len(input.Items) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 80*time.Second)
	defer cancel()
	switch input.Kind {
	case "codex-session":
		body := map[string]any{"contents": input.Items, "update_existing": input.UpdateExisting}
		if input.Name != "" {
			body["name"] = input.Name
		}
		if input.Notes != nil {
			body["notes"] = *input.Notes
		}
		if input.ProxyID != nil && *input.ProxyID > 0 {
			body["proxy_id"] = *input.ProxyID
		}
		if len(input.GroupIDs) > 0 {
			body["group_ids"] = input.GroupIDs
		}
		if input.Concurrency != nil {
			body["concurrency"] = *input.Concurrency
		}
		if input.Priority != nil {
			body["priority"] = *input.Priority
		}
		if input.RateMultiplier != nil {
			body["rate_multiplier"] = *input.RateMultiplier
		}
		res, err := siteMutateAs[sitecall.PoolImportSummaryView](h, ctx, siteID, "pool.account.import_codex_session", nil, nil, body, "", poolSyncTimeout)
		return platform.Send(w, http.StatusOK, res, err)
	case "codex-pat":
		created, failed := 0, 0
		for i, pat := range input.Items {
			pat = strings.TrimSpace(pat)
			if pat == "" {
				continue
			}
			name := strings.TrimSpace(input.Name)
			if name == "" {
				name = fmt.Sprintf("Codex PAT #%d", i+1)
			} else if len(input.Items) > 1 {
				name = fmt.Sprintf("%s #%d", name, i+1)
			}
			body := map[string]any{"access_token": pat, "name": name}
			if input.ProxyID != nil && *input.ProxyID > 0 {
				body["proxy_id"] = *input.ProxyID
			}
			if len(input.GroupIDs) > 0 {
				body["group_ids"] = input.GroupIDs
			}
			if _, cErr := siteMutateAs[sitecall.PoolEmptyResult](h, ctx, siteID, "pool.account.create_codex_pat", nil, nil, body, "", poolWriteTimeout); cErr != nil {
				failed++
			} else {
				created++
			}
		}
		platform.WriteJSON(w, http.StatusOK, sitecall.PoolImportSummaryView{Created: created, Failed: failed})
		return nil
	case "grok-sso":
		body := map[string]any{"sso_tokens": input.Items}
		if input.Name != "" {
			body["name"] = input.Name
		}
		if input.ProxyID != nil && *input.ProxyID > 0 {
			body["proxy_id"] = *input.ProxyID
		}
		if len(input.GroupIDs) > 0 {
			body["group_ids"] = input.GroupIDs
		}
		res, err := siteMutateAs[sitecall.PoolImportSummaryView](h, ctx, siteID, "pool.account.import_grok_sso", nil, nil, body, "", poolSyncTimeout)
		return platform.Send(w, http.StatusOK, res, err)
	default:
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
}

func (h *handler) oauthCookieAuth(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		SessionKey string  `json:"session_key"`
		Mode       string  `json:"mode,omitempty"`
		ProxyID    *int64  `json:"proxy_id,omitempty"`
		AccountID  *int64  `json:"account_id,omitempty"`
		Name       string  `json:"name,omitempty"`
		GroupIDs   []int64 `json:"group_ids,omitempty"`
	}](r)
	if err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	sk := strings.TrimSpace(input.SessionKey)
	name := strings.TrimSpace(input.Name)
	if sk == "" || len(sk) > 4096 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.Mode != "" && input.Mode != "oauth" && input.Mode != "setup-token" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.ProxyID != nil && *input.ProxyID < 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.AccountID != nil && *input.AccountID < 1 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if input.AccountID == nil && (name == "" || len(name) > 100) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if len(input.GroupIDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, gid := range input.GroupIDs {
		if gid < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	endpointID := "pool.oauth.cookie_auth.anthropic"
	if input.Mode == "setup-token" {
		endpointID = "pool.oauth.cookie_auth.anthropic_setup"
	}
	payload := map[string]any{"session_key": sk}
	if input.ProxyID != nil {
		payload["proxy_id"] = *input.ProxyID
	}
	status := http.StatusCreated
	if input.AccountID != nil {
		payload["account_id"] = *input.AccountID
		status = http.StatusOK
	} else {
		payload["name"] = name
		if len(input.GroupIDs) > 0 {
			payload["group_ids"] = input.GroupIDs
		}
	}
	raw, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, endpointID, nil, nil, payload, "", poolSyncTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolAccount(raw)
	return platform.Send(w, status, view, err)
}
