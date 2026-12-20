package users

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/center/sitecall"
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
		return KeyView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if k.IPWhitelist == nil {
		k.IPWhitelist = []string{}
	}
	if k.IPBlacklist == nil {
		k.IPBlacklist = []string{}
	}
	masked := sitecall.MaskAPIKeySecret(k.Key)
	if k.Name == "" || k.Quota < 0 || k.QuotaUsed < 0 || k.Concurrency < 0 ||
		k.Limit5h < 0 || k.Limit1d < 0 || k.Limit7d < 0 || k.Usage5h < 0 || k.Usage1d < 0 || k.Usage7d < 0 {
		return KeyView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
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

type maskedKeyHelper = sitecall.MaskedUserKeyView

func maskOrFallback(m string) string {
	if m == "" {
		return "••••••••"
	}
	return m
}

func (h *handler) registerKeyRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/users/{user}/keys", false, h.adminUserKeys)
}

func (h *handler) withCenterKeyUsage(ctx context.Context, siteID int64, keys []KeyView) []KeyView {
	if h.s == nil || h.s.Database == nil || len(keys) == 0 {
		return keys
	}
	ids := make([]int64, 0, len(keys))
	for _, key := range keys {
		ids = append(ids, key.ID)
	}
	loc := h.s.UsageZone()
	now := time.Now().In(loc)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc).Unix()

	todayMicros := make(map[int64]int64, len(keys))
	hasToday := make(map[int64]bool, len(keys))
	if rows, err := h.s.Database.UsageKeyHour.Query().
		Where(usagekeyhour.SiteIDEQ(siteID), usagekeyhour.KeyIDIn(ids...), usagekeyhour.HourGTE(dayStart)).
		All(ctx); err == nil {
		for _, r := range rows {
			todayMicros[r.KeyID] += r.ActualMicros
			hasToday[r.KeyID] = true
		}
	}

	totalMicros := make(map[int64]int64, len(keys))
	hasTotal := make(map[int64]bool, len(keys))
	if rows, err := h.s.Database.UsageDay.Query().
		Where(usageday.SiteIDEQ(siteID), usageday.DimensionEQ(usageday.DimensionKey), usageday.RefIDIn(ids...)).
		All(ctx); err == nil {
		for _, r := range rows {
			totalMicros[r.RefID] += r.ActualMicros
			hasTotal[r.RefID] = true
		}
	}

	for i := range keys {
		kid := keys[i].ID
		if hasToday[kid] {
			v := microsToFloat(todayMicros[kid])
			keys[i].TodayCost = &v
		}
		if hasTotal[kid] {
			v := microsToFloat(totalMicros[kid])
			keys[i].TotalCost = &v
		}
	}
	return keys
}

func (h *handler) listKeysFromSnapshot(ctx context.Context, siteID, userID int64, page int) (platform.PageResult[KeyView], bool, error) {
	if h.s == nil || h.s.Database == nil {
		return platform.PageResult[KeyView]{}, false, nil
	}
	q := h.s.Database.SiteAPIKey.Query().
		Where(siteapikey.SiteIDEQ(siteID), siteapikey.UserIDEQ(userID))
	total, err := q.Clone().Count(ctx)
	if err != nil || total == 0 {
		return platform.PageResult[KeyView]{}, false, err
	}
	rows, err := q.Order(ent.Desc(siteapikey.FieldKeyID)).
		Offset((page - 1) * platform.PageSize).
		Limit(platform.PageSize).
		All(ctx)
	if err != nil {
		return platform.PageResult[KeyView]{}, false, err
	}
	items := make([]KeyView, 0, len(rows))
	for _, r := range rows {
		var exp *time.Time
		if r.ExpiresAt != nil && *r.ExpiresAt > 0 {
			t := time.Unix(*r.ExpiresAt, 0).UTC()
			exp = &t
		}
		items = append(items, KeyView{
			NamedItem:   platform.NamedItem{ID: r.KeyID, Name: r.Name},
			Masked:      maskOrFallback(r.Mask),
			Status:      r.Status,
			GroupID:     r.GroupID,
			IPWhitelist: []string{},
			IPBlacklist: []string{},
			Quota:       microsToFloat(r.QuotaMicros),
			QuotaUsed:   microsToFloat(r.QuotaUsedMicros),
			Expires:     exp,
		})
	}
	tot := int64(total)
	pages := (total + platform.PageSize - 1) / platform.PageSize
	return platform.PageResult[KeyView]{
		Items: items,
		More:  page < pages,
		Pages: pages,
		Total: &tot,
	}, true, nil
}

func (h *handler) adminUserKeys(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.authorizeSite(r, a, platform.ActionUserRead)
	if err != nil {
		return err
	}
	userID, err := platform.PathID(r, "user")
	if err != nil {
		return err
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	if snap, ok, snapErr := h.listKeysFromSnapshot(r.Context(), siteID, userID, page); snapErr != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	} else if ok {
		snap.Items = h.withCenterKeyUsage(r.Context(), siteID, snap.Items)
		return platform.Send(w, http.StatusOK, snap, nil)
	}
	rows, err := siteQueryPageWithPath(r.Context(), h.s, siteID, "users.keys.list", idParam(userID), page, nil,
		func(key maskedKeyHelper) (KeyView, error) {
			if key.Owner != userID {
				return KeyView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
			}
			return KeyView{
				NamedItem:   platform.NamedItem{ID: key.ID, Name: key.Name},
				Masked:      maskOrFallback(key.Masked),
				Status:      key.Status,
				GroupID:     key.GroupID,
				BatchImage:  key.BatchImage,
				IPWhitelist: key.IPWhitelist,
				IPBlacklist: key.IPBlacklist,
				Quota:       key.Quota,
				QuotaUsed:   key.QuotaUsed,
				Expires:     key.Expires,
				LastUsed:    key.LastUsed,
				LastIP:      key.LastIP,
				Concurrency: key.Concurrency,
				Limit5h:     key.Limit5h,
				Limit1d:     key.Limit1d,
				Limit7d:     key.Limit7d,
				Usage5h:     key.Usage5h,
				Usage1d:     key.Usage1d,
				Usage7d:     key.Usage7d,
			}, platform.RequiredID(key.ID)
		})
	if err == nil {
		rows.Items = h.withCenterKeyUsage(r.Context(), siteID, rows.Items)
	}
	return platform.Send(w, http.StatusOK, rows, err)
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
