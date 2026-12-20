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

func (h *handler) oauthComplete(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if _, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite); err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Platform  string `json:"platform"`
		Mode      string `json:"mode,omitempty"`
		SessionID string `json:"session_id"`
		Code      string `json:"code"`
		AccountID *int64 `json:"account_id,omitempty"`
		Name      string `json:"name,omitempty"`
	}](r)
	if err != nil || strings.TrimSpace(input.SessionID) == "" || strings.TrimSpace(input.Code) == "" ||
		input.AccountID == nil && strings.TrimSpace(input.Name) == "" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if _, ok := oauthStartEndpoint(input.Platform, input.Mode); !ok {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	// OAuth token exchange must run locally inside Gate so upstream tokens never traverse center.
	return platform.Fail(http.StatusNotImplemented, "not_implemented")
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
	if _, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite); err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		SessionKey string `json:"session_key"`
		Name       string `json:"name"`
	}](r)
	if err != nil || strings.TrimSpace(input.SessionKey) == "" || strings.TrimSpace(input.Name) == "" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	// Cookie-auth token exchange must run locally inside Gate so upstream tokens never traverse center.
	return platform.Fail(http.StatusNotImplemented, "not_implemented")
}
