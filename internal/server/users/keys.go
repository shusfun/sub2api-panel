package users

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type KeyWire struct {
	platform.NamedItem
	Key        string `json:"key"`
	Status     string `json:"status"`
	Group      *int64 `json:"group_id"`
	BatchGroup *struct {
		Platform string `json:"platform"`
		Enabled  bool   `json:"allow_batch_image_generation"`
	} `json:"group"`
	Owner       int64      `json:"user_id"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	Expires     *time.Time `json:"expires_at"`
	LastUsed    *time.Time `json:"last_used_at"`
	LastIP      *string    `json:"last_used_ip"`
	Concurrency int64      `json:"current_concurrency"`
	Limit5h     float64    `json:"rate_limit_5h"`
	Limit1d     float64    `json:"rate_limit_1d"`
	Limit7d     float64    `json:"rate_limit_7d"`
	Usage5h     float64    `json:"usage_5h"`
	Usage1d     float64    `json:"usage_1d"`
	Usage7d     float64    `json:"usage_7d"`
	TodayCost   *float64   `json:"today_actual_cost"`
	TotalCost   *float64   `json:"total_actual_cost"`
}

type KeyView struct {
	platform.NamedItem
	Masked      string     `json:"masked"`
	Status      string     `json:"status"`
	GroupID     *int64     `json:"group_id"`
	BatchImage  bool       `json:"batch_image,omitempty"`
	IPWhitelist []string   `json:"ip_whitelist"`
	IPBlacklist []string   `json:"ip_blacklist"`
	Quota       float64    `json:"quota"`
	QuotaUsed   float64    `json:"quota_used"`
	Expires     *time.Time `json:"expires_at"`
	LastUsed    *time.Time `json:"last_used_at"`
	LastIP      *string    `json:"last_used_ip"`
	Concurrency int64      `json:"current_concurrency"`
	Limit5h     float64    `json:"rate_limit_5h"`
	Limit1d     float64    `json:"rate_limit_1d"`
	Limit7d     float64    `json:"rate_limit_7d"`
	Usage5h     float64    `json:"usage_5h"`
	Usage1d     float64    `json:"usage_1d"`
	Usage7d     float64    `json:"usage_7d"`
	TodayCost   *float64   `json:"today_actual_cost"`
	TotalCost   *float64   `json:"total_actual_cost"`
}

func ProjectKey(k KeyWire, owner int64) (KeyView, error) {
	if k.Owner != owner {
		return KeyView{}, platform.Fail(502, "invalid_upstream")
	}
	if k.IPWhitelist == nil {
		k.IPWhitelist = []string{}
	}
	if k.IPBlacklist == nil {
		k.IPBlacklist = []string{}
	}
	masked := "••••••••"
	if len(k.Key) > 12 {
		masked += k.Key[len(k.Key)-4:]
	}
	if k.Name == "" || k.Quota < 0 || k.QuotaUsed < 0 || k.Concurrency < 0 ||
		k.Limit5h < 0 || k.Limit1d < 0 || k.Limit7d < 0 || k.Usage5h < 0 || k.Usage1d < 0 || k.Usage7d < 0 {
		return KeyView{}, platform.Fail(502, "invalid_upstream")
	}
	return KeyView{
		NamedItem: k.NamedItem, Masked: masked, Status: k.Status, GroupID: k.Group,
		BatchImage:  k.BatchGroup != nil && k.BatchGroup.Platform == "gemini" && k.BatchGroup.Enabled,
		IPWhitelist: k.IPWhitelist, IPBlacklist: k.IPBlacklist,
		Quota: k.Quota, QuotaUsed: k.QuotaUsed, Expires: k.Expires,
		LastUsed: k.LastUsed, LastIP: k.LastIP, Concurrency: k.Concurrency,
		Limit5h: k.Limit5h, Limit1d: k.Limit1d, Limit7d: k.Limit7d,
		Usage5h: k.Usage5h, Usage1d: k.Usage1d, Usage7d: k.Usage7d,
	}, platform.RequiredID(k.ID)
}

type keyUsageStats struct {
	Today float64 `json:"today_actual_cost"`
	Total float64 `json:"total_actual_cost"`
}

func (h *handler) registerKeyRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/users/{user}/keys", true, h.adminUserKeys)
}

func (h *handler) withKeyUsage(ctx context.Context, token string, keys []KeyView, admin bool) []KeyView {
	if len(keys) == 0 {
		return keys
	}
	ids := make([]int64, 0, len(keys))
	for _, key := range keys {
		ids = append(ids, key.ID)
	}
	path := "/usage/dashboard/api-keys-usage"
	if admin {
		path = "/admin/dashboard/api-keys-usage"
	}
	result, err := platform.Upstream[struct {
		Stats map[string]keyUsageStats `json:"stats"`
	}](ctx, h.s.Upstream, "POST", path, token, "", "", struct {
		IDs []int64 `json:"api_key_ids"`
	}{ids})
	if err != nil {
		return keys
	}
	for index := range keys {
		if stats, ok := result.Stats[strconv.FormatInt(keys[index].ID, 10)]; ok && stats.Today >= 0 && stats.Total >= 0 {
			today, total := stats.Today, stats.Total
			keys[index].TodayCost, keys[index].TotalCost = &today, &total
		}
	}
	return keys
}

func (h *handler) adminUserKeys(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	userID, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	rows, err := core.QueryPage(r.Context(), h.s.Upstream, a.Tokens.Access, fmt.Sprintf("/admin/users/%d/api-keys", userID), page, nil,
		func(key KeyWire) (KeyView, error) { return ProjectKey(key, userID) })
	if err == nil {
		rows.Items = h.withKeyUsage(r.Context(), a.Tokens.Access, rows.Items, true)
	}
	return platform.Send(w, 200, rows, err)
}

type keyInput struct {
	CustomKey           string    `json:"custom_key,omitempty"`
	Name                string    `json:"name,omitempty"`
	Group               *int64    `json:"group_id,omitempty"`
	ClearGroup          bool      `json:"clear_group,omitempty"`
	Status              string    `json:"status,omitempty"`
	IPWhitelist         *[]string `json:"ip_whitelist,omitempty"`
	IPBlacklist         *[]string `json:"ip_blacklist,omitempty"`
	Quota               *float64  `json:"quota,omitempty"`
	ExpiresInDays       *int64    `json:"expires_in_days,omitempty"`
	ExpiresAt           *string   `json:"expires_at,omitempty"`
	ClearExpires        bool      `json:"clear_expires,omitempty"`
	ResetQuota          bool      `json:"reset_quota,omitempty"`
	Limit5h             *float64  `json:"rate_limit_5h,omitempty"`
	Limit1d             *float64  `json:"rate_limit_1d,omitempty"`
	Limit7d             *float64  `json:"rate_limit_7d,omitempty"`
	ResetRateLimitUsage bool      `json:"reset_rate_limit_usage,omitempty"`
}

func validKeyIPRules(rules *[]string) bool {
	if rules == nil {
		return true
	}
	if len(*rules) > 100 {
		return false
	}
	for _, rule := range *rules {
		if len(rule) > 64 {
			return false
		}
		if _, err := netip.ParsePrefix(rule); err != nil {
			if _, addressErr := netip.ParseAddr(rule); addressErr != nil {
				return false
			}
		}
	}
	return true
}
