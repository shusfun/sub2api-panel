package pool

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type accountBundleRow struct {
	Name        string         `json:"name"`
	Notes       *string        `json:"notes,omitempty"`
	Platform    string         `json:"platform"`
	Type        string         `json:"type"`
	Credentials map[string]any `json:"credentials,omitempty"`
	ProxyKey    *string        `json:"proxy_key,omitempty"`
	Concurrency int            `json:"concurrency"`
	Priority    int            `json:"priority"`
	Rate        *float64       `json:"rate_multiplier,omitempty"`
	Expires     *int64         `json:"expires_at,omitempty"`
	AutoPause   *bool          `json:"auto_pause_on_expired,omitempty"`
}

type accountBundle struct {
	Type           string             `json:"type"`
	Version        int                `json:"version"`
	ExportedAt     string             `json:"exported_at"`
	Accounts       []accountBundleRow `json:"accounts"`
	SkippedShadows int                `json:"skipped_shadows,omitempty"`
}

func (h *handler) exportAccountData(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs  []int64 `json:"ids"`
		TOTP string  `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	if len(input.IDs) > 1000 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	ids := make([]string, 0, len(input.IDs))
	for _, id := range input.IDs {
		if id <= 0 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		ids = append(ids, strconv.FormatInt(id, 10))
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	query := url.Values{"include_proxies": {"false"}}
	if len(ids) > 0 {
		query.Set("ids", strings.Join(ids, ","))
	}
	exported, err := siteQueryAs[sitecall.PoolAccountExportView](h, r.Context(), siteID, "pool.account.data_export", nil, query, poolReadTimeout)
	if err != nil {
		return err
	}
	out := accountBundle{
		Type:           "sub2api-data",
		Version:        1,
		ExportedAt:     exported.ExportedAt,
		SkippedShadows: exported.SkippedShadows,
		Accounts:       make([]accountBundleRow, 0, len(exported.Accounts)),
	}
	for _, item := range exported.Accounts {
		creds := make(map[string]any)
		if item.BaseURL != "" {
			creds["base_url"] = item.BaseURL
		}
		if len(item.ModelMapping) > 0 {
			creds["model_mapping"] = item.ModelMapping
		}
		out.Accounts = append(out.Accounts, accountBundleRow{
			Name:        item.Name,
			Notes:       item.Notes,
			Platform:    item.Platform,
			Type:        item.Type,
			Credentials: creds,
			Concurrency: item.Concurrency,
			Priority:    item.Priority,
			Rate:        item.Rate,
			Expires:     item.Expires,
			AutoPause:   item.AutoPause,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	return platform.Send(w, http.StatusOK, out, nil)
}

func (h *handler) importAccountData(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Data      accountBundle `json:"data"`
		SkipGroup bool          `json:"skip_default_group_bind"`
	}](r)
	if err != nil {
		return err
	}
	if input.Data.Type != "sub2api-data" || input.Data.Version != 1 || len(input.Data.Accounts) == 0 || len(input.Data.Accounts) > 1000 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	validPlatform := h.s.EnsurePlatforms().ValidAccountPlatform
	for _, row := range input.Data.Accounts {
		if _, err := (accountWriteInput{Name: row.Name, Platform: row.Platform, Type: row.Type, Credentials: row.Credentials,
			Concurrency: &row.Concurrency, Priority: &row.Priority, RateMultiplier: row.Rate}).toBody(true, validPlatform); err != nil || row.ProxyKey != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	payload := map[string]any{"data": map[string]any{
		"type": input.Data.Type, "version": input.Data.Version, "exported_at": input.Data.ExportedAt,
		"accounts": input.Data.Accounts, "proxies": []any{},
	}, "skip_default_group_bind": input.SkipGroup}
	res, err := siteMutateAs[sitecall.PoolAccountImportView](h, r.Context(), siteID, "pool.account.data_import", nil, nil, payload, "", poolSyncTimeout)
	return platform.Send(w, http.StatusOK, res, err)
}
