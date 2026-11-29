package pool

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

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
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	in, err := platform.DecodeBody[cooldownRuleInput](r)
	if err != nil {
		return platform.Fail(400, "invalid_input")
	}
	if in.ErrorCode < 100 || in.ErrorCode > 599 || in.DurationMinutes < 1 || in.DurationMinutes > 43200 {
		return platform.Fail(400, "invalid_input")
	}
	scope := strings.TrimSpace(in.Scope)
	if scope != "" && scope != "account" && scope != "model" {
		return platform.Fail(400, "invalid_input")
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
		return platform.Fail(400, "invalid_input")
	}
	desc := strings.TrimSpace(in.Description)
	if len([]rune(desc)) > 160 {
		return platform.Fail(400, "invalid_input")
	}

	path := fmt.Sprintf("/admin/accounts/%d", id)
	current, err := platform.Upstream[AccountDetailWire](r.Context(), h.s.Upstream, http.MethodGet, path, a.Tokens.Access, "", "", nil)
	if err != nil {
		return err
	}
	var existing []map[string]any
	if rawRules, ok := current.Credentials["temp_unschedulable_rules"]; ok && len(rawRules) > 0 {
		_ = json.Unmarshal(rawRules, &existing)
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
	nextRules := append(existing, rule)
	merged := mergeAccountCredentials(current.Credentials, map[string]any{
		"temp_unschedulable_enabled": true,
		"temp_unschedulable_rules":   nextRules,
	})
	if _, err := platform.Upstream[AccountDetailWire](r.Context(), h.s.Upstream, http.MethodPut, path, a.Tokens.Access, "", "", map[string]any{
		"credentials": merged,
	}); err != nil {
		return err
	}
	if in.PauseNow {
		if _, err := platform.Upstream[struct{}](r.Context(), h.s.Upstream, http.MethodPost, path+"/schedulable", a.Tokens.Access, "", "", map[string]any{
			"schedulable": false,
		}); err != nil {
			return err
		}
	}
	return platform.Send(w, http.StatusOK, cooldownRuleResult{
		Enabled:    true,
		RulesCount: len(nextRules),
		Paused:     in.PauseNow,
	}, nil)
}
