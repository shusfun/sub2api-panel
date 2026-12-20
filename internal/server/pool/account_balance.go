package pool

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func balanceFetchError(err error) error {
	var known *platform.Problem
	if errors.As(err, &known) {
		return known
	}
	return platform.Fail(http.StatusBadGateway, "balance_unavailable")
}

func originFromHTTPS(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (h *handler) applyBalanceSnapshots(items []AccountAdminView) {
	if h.s.Balances == nil {
		return
	}
	for i := range items {
		if sample := h.s.Balances.Snapshot(items[i].ID); sample != nil {
			items[i].Balance = sample
		}
	}
}

func (h *handler) accountBalanceSettings(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	action := platform.ActionPoolWrite
	if r.Method == http.MethodGet {
		action = platform.ActionPoolRead
	}
	siteID, err := h.resolvePoolSite(r, a.Operator, action)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	if h.s.Database == nil || h.s.Balances == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	raw, err := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if raw.ID != id || raw.Type != "apikey" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	row, config, err := h.s.FindBalanceConfig(r.Context(), id)
	if err != nil {
		return err
	}
	// Upstream account API key plaintext NEVER leaves the site Gate.
	hasAccountKey := raw.CredentialsStatus["api_key"]
	accountBase := originFromHTTPS(raw.BaseURL)
	switch r.Method {
	case http.MethodPut:
		next, err := platform.DecodeBody[core.BalanceConfig](r)
		if err != nil {
			return err
		}
		next.BaseURL = strings.TrimSpace(next.BaseURL)
		next.Key = strings.TrimSpace(next.Key)
		next.AccessToken = strings.TrimSpace(next.AccessToken)
		hosted := next.Provider == "sub2api" || next.Provider == "newapi" || next.Provider == "oneapi"
		if !hosted && (next.Provider != raw.Platform || (next.Provider != "deepseek" && next.Provider != "kimi")) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if hosted && next.BaseURL == "" && accountBase != "" {
			next.BaseURL = accountBase
		}
		// Blank values keep previous credentials only when provider and base URL match.
		if next.Provider == config.Provider && next.BaseURL == config.BaseURL {
			if next.Key == "" {
				next.Key = config.Key
			}
			if next.AccessToken == "" {
				next.AccessToken = config.AccessToken
				if next.UpstreamUserID == 0 {
					next.UpstreamUserID = config.UpstreamUserID
				}
			}
		}
		if !hosted {
			next.AccessToken, next.UpstreamUserID = "", 0
		}
		if next.Enabled || next.BaseURL != "" || config.Key != "" {
			if _, err := core.BalanceEndpoint(next); err != nil {
				return err
			}
		}
		if (next.Enabled && next.Key == "" && next.AccessToken == "") ||
			len(next.Key) > 4096 || len(next.AccessToken) > 4096 ||
			strings.ContainsAny(next.Key+next.AccessToken, "\r\n") ||
			next.UpstreamUserID < 0 ||
			(next.Provider == "newapi" && next.AccessToken != "" && next.UpstreamUserID < 1) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		// Trial fetch before holding the balance lock.
		if next.Enabled {
			if _, err := h.s.Balances.TrialFetch(r.Context(), next); err != nil {
				return balanceFetchError(err)
			}
		}
		h.s.Balances.Lock()
		defer h.s.Balances.Unlock()
		current, _, err := h.s.FindBalanceConfig(r.Context(), id)
		if err != nil {
			return err
		}
		if (current == nil) != (row == nil) || (current != nil && current.Value != row.Value) {
			return platform.Fail(http.StatusConflict, "invalid_input")
		}
		if err := h.s.SaveBalanceConfig(r.Context(), id, row, next); err != nil {
			return err
		}
		h.s.Balances.DeleteStateLocked(id)
		config = next
	case http.MethodPost:
		if row == nil || (config.Key == "" && config.AccessToken == "") {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		completed := h.s.Balances.SampleIfDue(r.Context(), id, row.Value, config, true)
		if completed == nil {
			return platform.Fail(http.StatusTooManyRequests, "rate_limited")
		}
		select {
		case err := <-completed:
			if err != nil {
				return balanceFetchError(err)
			}
		case <-r.Context().Done():
			return r.Context().Err()
		}
	}
	baseURL := config.BaseURL
	if baseURL == "" {
		baseURL = accountBase
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Enabled       bool   `json:"enabled"`
		Provider      string `json:"provider"`
		Base          string `json:"base_url"`
		Configured    bool   `json:"configured"`
		HasAccountKey bool   `json:"has_account_key"`
	}{config.Enabled, config.Provider, baseURL, config.Key != "" || config.AccessToken != "", hasAccountKey})
	return nil
}
