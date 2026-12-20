package pool

import (
	"net/http"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type cooldownRuleInput struct {
	ErrorCode       int      `json:"error_code"`
	Keywords        []string `json:"keywords"`
	DurationMinutes int      `json:"duration_minutes"`
	Scope           string   `json:"scope"`
	Description     string   `json:"description"`
	PauseNow        bool     `json:"pause_now"`
}

type cooldownRuleResult struct {
	Enabled    bool `json:"enabled"`
	RulesCount int  `json:"rules_count"`
	Paused     bool `json:"paused"`
}

func (h *handler) addAccountCooldownRule(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	in, err := platform.DecodeBody[cooldownRuleInput](r)
	if err != nil {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if in.ErrorCode < 100 || in.ErrorCode > 599 || in.DurationMinutes < 1 || in.DurationMinutes > 43200 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	scope := strings.TrimSpace(in.Scope)
	if scope != "" && scope != "account" && scope != "model" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	keywords := make([]string, 0, len(in.Keywords))
	seen := make(map[string]struct{}, len(in.Keywords))
	for _, raw := range in.Keywords {
		kw := strings.TrimSpace(raw)
		if kw == "" || len([]rune(kw)) > 120 {
			continue
		}
		lower := strings.ToLower(kw)
		if _, exists := seen[lower]; exists {
			continue
		}
		seen[lower] = struct{}{}
		keywords = append(keywords, kw)
	}
	if len(keywords) == 0 || len(keywords) > 10 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	desc := strings.TrimSpace(in.Description)
	if len([]rune(desc)) > 160 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}

	params := idPathParams(id)
	current, err := siteQueryAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.get", params, nil, poolReadTimeout)
	if err != nil {
		return err
	}
	nextRules := make([]map[string]any, 0, len(current.TempUnschedulableRules)+1)
	for _, r0 := range current.TempUnschedulableRules {
		entry := map[string]any{
			"error_code":       r0.ErrorCode,
			"keywords":         r0.Keywords,
			"duration_minutes": r0.DurationMinutes,
		}
		if r0.Scope != "" {
			entry["scope"] = r0.Scope
		}
		if r0.Description != "" {
			entry["description"] = r0.Description
		}
		nextRules = append(nextRules, entry)
	}
	rule := map[string]any{
		"error_code":       in.ErrorCode,
		"keywords":         keywords,
		"duration_minutes": in.DurationMinutes,
	}
	if scope == "model" {
		rule["scope"] = "model"
	}
	if desc != "" {
		rule["description"] = desc
	}
	nextRules = append(nextRules, rule)

	credsPatch := map[string]any{
		"temp_unschedulable_enabled": true,
		"temp_unschedulable_rules":   nextRules,
	}
	if _, err := siteMutateAs[sitecall.PoolAccountView](h, r.Context(), siteID, "pool.account.update", params, nil, map[string]any{
		"credentials": credsPatch,
	}, "", poolWriteTimeout); err != nil {
		return err
	}
	if in.PauseNow {
		if _, err := siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.account.schedule", params, nil, map[string]any{
			"schedulable": false,
		}, "", poolWriteTimeout); err != nil {
			return err
		}
	}
	return platform.Send(w, http.StatusOK, cooldownRuleResult{
		Enabled:    true,
		RulesCount: len(nextRules),
		Paused:     in.PauseNow,
	}, nil)
}
