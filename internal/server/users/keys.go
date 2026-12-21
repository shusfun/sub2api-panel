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
	Masked          string     `json:"masked"`
	Status          string     `json:"status"`
	GroupID         *int64     `json:"group_id"`
	BatchImage      bool       `json:"batch_image,omitempty"`
	IPWhitelist     []string   `json:"ip_whitelist"`
	IPBlacklist     []string   `json:"ip_blacklist"`
	QuotaMicros     int64      `json:"quota_micros"`
	QuotaUsedMicros int64      `json:"quota_used_micros"`
	Expires         *time.Time `json:"expires_at"`
	LastUsed        *time.Time `json:"last_used_at"`
	LastIP          *string    `json:"last_used_ip"`
	Concurrency     int64      `json:"current_concurrency"`
	Limit5hMicros   int64      `json:"rate_limit_5h_micros"`
	Limit1dMicros   int64      `json:"rate_limit_1d_micros"`
	Limit7dMicros   int64      `json:"rate_limit_7d_micros"`
	Usage5hMicros   int64      `json:"usage_5h_micros"`
	Usage1dMicros   int64      `json:"usage_1d_micros"`
	Usage7dMicros   int64      `json:"usage_7d_micros"`
	TodayCostMicros *int64     `json:"today_actual_cost_micros"`
	TotalCostMicros *int64     `json:"total_actual_cost_micros"`
}

func keyFloatToNonNegMicros(v float64) (int64, error) {
	if v < 0 {
		return 0, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	m, err := sitecall.FloatToMicros(v)
	if err != nil {
		return 0, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return m, nil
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
	if k.Name == "" || k.Concurrency < 0 {
		return KeyView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	quotaMicros, err := keyFloatToNonNegMicros(k.Quota)
	if err != nil {
		return KeyView{}, err
	}
	quotaUsedMicros, err := keyFloatToNonNegMicros(k.QuotaUsed)
	if err != nil {
		return KeyView{}, err
	}
	limit5hMicros, err := keyFloatToNonNegMicros(k.Limit5h)
	if err != nil {
		return KeyView{}, err
	}
	limit1dMicros, err := keyFloatToNonNegMicros(k.Limit1d)
	if err != nil {
		return KeyView{}, err
	}
	limit7dMicros, err := keyFloatToNonNegMicros(k.Limit7d)
	if err != nil {
		return KeyView{}, err
	}
	usage5hMicros, err := keyFloatToNonNegMicros(k.Usage5h)
	if err != nil {
		return KeyView{}, err
	}
	usage1dMicros, err := keyFloatToNonNegMicros(k.Usage1d)
	if err != nil {
		return KeyView{}, err
	}
	usage7dMicros, err := keyFloatToNonNegMicros(k.Usage7d)
	if err != nil {
		return KeyView{}, err
	}
	return KeyView{
		NamedItem: k.NamedItem, Masked: masked, Status: k.Status, GroupID: k.Group,
		BatchImage:  k.BatchGroup != nil && k.BatchGroup.Platform == "gemini" && k.BatchGroup.Enabled,
		IPWhitelist: k.IPWhitelist, IPBlacklist: k.IPBlacklist,
		QuotaMicros: quotaMicros, QuotaUsedMicros: quotaUsedMicros, Expires: k.Expires,
		LastUsed: k.LastUsed, LastIP: platform.MaskClientIPPtr(k.LastIP), Concurrency: k.Concurrency,
		Limit5hMicros: limit5hMicros, Limit1dMicros: limit1dMicros, Limit7dMicros: limit7dMicros,
		Usage5hMicros: usage5hMicros, Usage1dMicros: usage1dMicros, Usage7dMicros: usage7dMicros,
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
			v := todayMicros[kid]
			keys[i].TodayCostMicros = &v
		}
		if hasTotal[kid] {
			v := totalMicros[kid]
			keys[i].TotalCostMicros = &v
		}
	}
	return keys
}

func (h *handler) listKeysFromSnapshot(ctx context.Context, siteID, userID int64, page int) (platform.PageResult[KeyView], bool, error) {
	if h.s == nil || h.s.Database == nil {
		return platform.PageResult[KeyView]{}, false, nil
	}
	q := h.s.Database.SiteAPIKey.Query().
		Where(siteapikey.SiteIDEQ(siteID), siteapikey.UserIDEQ(userID), siteapikey.StatusNEQ("deleted"))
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
			NamedItem:       platform.NamedItem{ID: r.KeyID, Name: r.Name},
			Masked:          maskOrFallback(r.Mask),
			Status:          r.Status,
			GroupID:         r.GroupID,
			IPWhitelist:     []string{},
			IPBlacklist:     []string{},
			QuotaMicros:     r.QuotaMicros,
			QuotaUsedMicros: r.QuotaUsedMicros,
			Expires:         exp,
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
				NamedItem:       platform.NamedItem{ID: key.ID, Name: key.Name},
				Masked:          maskOrFallback(key.Masked),
				Status:          key.Status,
				GroupID:         key.GroupID,
				BatchImage:      key.BatchImage,
				IPWhitelist:     key.IPWhitelist,
				IPBlacklist:     key.IPBlacklist,
				QuotaMicros:     key.QuotaMicros,
				QuotaUsedMicros: key.QuotaUsedMicros,
				Expires:         key.Expires,
				LastUsed:        key.LastUsed,
				LastIP:          platform.MaskClientIPPtr(key.LastIP),
				Concurrency:     key.Concurrency,
				Limit5hMicros:   key.Limit5hMicros,
				Limit1dMicros:   key.Limit1dMicros,
				Limit7dMicros:   key.Limit7dMicros,
				Usage5hMicros:   key.Usage5hMicros,
				Usage1dMicros:   key.Usage1dMicros,
				Usage7dMicros:   key.Usage7dMicros,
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
