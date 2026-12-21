package observe

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"sub2api-panel/ent/issue"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type overviewGroupStat struct {
	GroupID    int64  `json:"group_id"`
	Name       string `json:"group_name"`
	Requests   int64  `json:"requests"`
	Tokens     int64  `json:"total_tokens"`
	CostMicros int64  `json:"actual_cost_micros"`
}

type overviewUserRank struct {
	UserID     int64  `json:"user_id"`
	Email      string `json:"email"`
	Requests   int64  `json:"requests"`
	Tokens     int64  `json:"tokens"`
	CostMicros int64  `json:"actual_cost_micros"`
}

type adminOverviewView struct {
	Users struct {
		Total    int64 `json:"total"`
		NewToday int64 `json:"new_today"`
		Active   int64 `json:"active"`
	} `json:"users"`
	Accounts struct {
		Total       int64 `json:"total"`
		Normal      int64 `json:"normal"`
		Error       int64 `json:"error"`
		RateLimited int64 `json:"rate_limited"`
		Overloaded  int64 `json:"overloaded"`
	} `json:"accounts"`
	Keys struct {
		Total  int64 `json:"total"`
		Active int64 `json:"active"`
	} `json:"keys"`
	Codes struct {
		Total   int64 `json:"total"`
		Active  int64 `json:"active"`
		Used    int64 `json:"used"`
		Expired int64 `json:"expired"`
	} `json:"codes"`
	Subscriptions struct {
		Total  int64 `json:"total"`
		Active int64 `json:"active"`
	} `json:"subscriptions"`
	Announcements int64 `json:"announcements"`
	Groups        int64 `json:"groups"`
	Proxies       struct {
		Total  int64 `json:"total"`
		Active int64 `json:"active"`
	} `json:"proxies"`
	Traffic struct {
		TodayRequests   int64   `json:"today_requests"`
		TotalRequests   int64   `json:"total_requests"`
		TodayTokens     int64   `json:"today_tokens"`
		TotalTokens     int64   `json:"total_tokens"`
		TodayCostMicros int64   `json:"today_cost_micros"`
		TotalCostMicros int64   `json:"total_cost_micros"`
		AvgDurationMs   float64 `json:"average_duration_ms"`
		Uptime          int64   `json:"uptime"`
		RPM             float64 `json:"rpm"`
		TPM             float64 `json:"tpm"`
	} `json:"traffic"`
	Trend     []UsageDay          `json:"trend"`
	TopGroups []overviewGroupStat `json:"top_groups"`
	TopModels []UsageModel        `json:"top_models"`
	TopUsers  []overviewUserRank  `json:"top_users"`
}

func adminOverview(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, r.URL.Query())
		if err != nil {
			return err
		}
		result, err := buildAdminOverview(r.Context(), s, allSites, siteIDs)
		return platform.Send(w, http.StatusOK, result, err)
	}
}

func buildAdminOverview(ctx context.Context, s *core.Server, allSites bool, siteIDs []int64) (adminOverviewView, error) {
	result := adminOverviewView{
		Trend:     []UsageDay{},
		TopGroups: []overviewGroupStat{},
		TopModels: []UsageModel{},
		TopUsers:  []overviewUserRank{},
	}
	if s == nil || s.Database == nil {
		return result, nil
	}
	if !allSites && len(siteIDs) == 0 {
		return result, nil
	}

	// Users snapshot counts.
	uq := s.Database.SiteUser.Query().Where(siteuser.DeletedEQ(false))
	if !allSites {
		uq = uq.Where(siteuser.SiteIDIn(siteIDs...))
	}
	if total, err := uq.Clone().Count(ctx); err == nil {
		result.Users.Total = int64(total)
	}
	if active, err := uq.Clone().Where(siteuser.StatusEQ("active")).Count(ctx); err == nil {
		result.Users.Active = int64(active)
	}

	// Accounts snapshot breakdown (exclude soft-deleted tombstones).
	aq := s.Database.SiteAccount.Query().Where(siteaccount.StatusNEQ("deleted"))
	if !allSites {
		aq = aq.Where(siteaccount.SiteIDIn(siteIDs...))
	}
	if accs, err := aq.Select(siteaccount.FieldStatus, siteaccount.FieldSchedulable).Limit(10000).All(ctx); err == nil {
		result.Accounts.Total = int64(len(accs))
		for _, acc := range accs {
			switch strings.ToLower(strings.TrimSpace(acc.Status)) {
			case "active", "normal":
				if acc.Schedulable {
					result.Accounts.Normal++
				}
			case "error", "disabled":
				result.Accounts.Error++
			case "rate_limit", "rate_limited", "ratelimit":
				result.Accounts.RateLimited++
			case "overload", "overloaded":
				result.Accounts.Overloaded++
			}
		}
	}

	// API Keys snapshot counts (exclude soft-deleted tombstones).
	kq := s.Database.SiteAPIKey.Query().Where(siteapikey.StatusNEQ("deleted"))
	if !allSites {
		kq = kq.Where(siteapikey.SiteIDIn(siteIDs...))
	}
	if total, err := kq.Clone().Count(ctx); err == nil {
		result.Keys.Total = int64(total)
	}
	if active, err := kq.Clone().Where(siteapikey.StatusEQ("active")).Count(ctx); err == nil {
		result.Keys.Active = int64(active)
	}

	// Groups snapshot counts exclude soft-deleted tombstones while preserving names for historical TopGroups attribution.
	// catalog:history
	gq := s.Database.SiteGroup.Query()
	if !allSites {
		gq = gq.Where(sitegroup.SiteIDIn(siteIDs...))
	}
	groupNames := make(map[fleetstore.KeyRef]string)
	if grps, err := gq.Select(sitegroup.FieldSiteID, sitegroup.FieldGroupID, sitegroup.FieldName, sitegroup.FieldStatus).Limit(5000).All(ctx); err == nil {
		for _, g := range grps {
			ref := fleetstore.KeyRef{SiteID: g.SiteID, KeyID: g.GroupID}
			if g.Status == "deleted" {
				if g.Name != "" {
					groupNames[ref] = g.Name + "（已删除）"
				} else {
					groupNames[ref] = "（已删除）"
				}
				continue
			}
			result.Groups++
			groupNames[ref] = g.Name
		}
	}

	// Issue ledger stats (replaces forbidden mock /admin/redeem-codes/stats).
	if issues, err := s.Database.Issue.Query().Select(issue.FieldState, issue.FieldRefunded).Limit(20000).All(ctx); err == nil {
		result.Codes.Total = int64(len(issues))
		for _, it := range issues {
			switch strings.ToLower(strings.TrimSpace(it.State)) {
			case "issued", "succeeded", "ok":
				result.Codes.Used++
			case "pending", "reserved":
				result.Codes.Active++
			case "expired", "failed", "rejected":
				result.Codes.Expired++
			}
		}
	}

	// Site gateway latency average from center health snapshots.
	sq := s.Database.Site.Query().Where(site.LastHealthAtGT(0))
	if !allSites {
		intIDs := make([]int, 0, len(siteIDs))
		for _, id := range siteIDs {
			intIDs = append(intIDs, int(id))
		}
		sq = sq.Where(site.IDIn(intIDs...))
	}
	if sites, err := sq.Select(site.FieldGatewayLatencyMs).Limit(1000).All(ctx); err == nil && len(sites) > 0 {
		var sum int64
		for _, st := range sites {
			sum += st.GatewayLatencyMs
		}
		result.Traffic.AvgDurationMs = float64(sum) / float64(len(sites))
	}

	// 7-day trend & totals from UsageDay (account dimension avoids double counting with key dimension).
	now := time.Now().In(s.UsageZone())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	startDay := today.AddDate(0, 0, -6).Format(UsageDateLayout)
	endDay := today.Format(UsageDateLayout)

	dq := s.Database.UsageDay.Query().Where(
		usageday.DimensionEQ(usageday.DimensionAccount),
		usageday.DayGTE(startDay),
		usageday.DayLTE(endDay),
	)
	if !allSites {
		dq = dq.Where(usageday.SiteIDIn(siteIDs...))
	}
	dayRows, err := dq.Limit(50000).All(ctx)
	if err != nil {
		return result, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	type dayAgg struct {
		in, out, cacheRead, cacheWrite, reqs, actualMicros int64
	}
	byDay := make(map[string]*dayAgg, 7)
	type modelAgg struct {
		reqs, tokens, actualMicros int64
	}
	byModel := make(map[string]*modelAgg)

	var totalReqs, totalTok, totalMicros int64
	var todayReqs, todayTok, todayMicros int64
	for _, row := range dayRows {
		da := byDay[row.Day]
		if da == nil {
			da = &dayAgg{}
			byDay[row.Day] = da
		}
		tok := row.InputTokens + row.OutputTokens + row.CacheReadTokens + row.CacheWriteTokens
		da.in += row.InputTokens
		da.out += row.OutputTokens
		da.cacheRead += row.CacheReadTokens
		da.cacheWrite += row.CacheWriteTokens
		da.reqs += row.Requests
		da.actualMicros += row.ActualMicros

		totalReqs += row.Requests
		totalTok += tok
		totalMicros += row.ActualMicros
		if row.Day == endDay {
			todayReqs += row.Requests
			todayTok += tok
			todayMicros += row.ActualMicros
		}

		if row.Model != "" {
			ma := byModel[row.Model]
			if ma == nil {
				ma = &modelAgg{}
				byModel[row.Model] = ma
			}
			ma.reqs += row.Requests
			ma.tokens += tok
			ma.actualMicros += row.ActualMicros
		}
	}

	for d := today.AddDate(0, 0, -6); !d.After(today); d = d.AddDate(0, 0, 1) {
		label := d.Format(UsageDateLayout)
		da := byDay[label]
		if da == nil {
			result.Trend = append(result.Trend, UsageDay{Date: label})
			continue
		}
		result.Trend = append(result.Trend, UsageDay{
			Date:        label,
			UsageTokens: UsageTokens{Input: da.in, Output: da.out, CacheRead: da.cacheRead, CacheWrite: da.cacheWrite},
			Requests:    da.reqs,
			CostMicros:  da.actualMicros,
		})
	}
	result.Traffic.TodayRequests = todayReqs
	result.Traffic.TotalRequests = totalReqs
	result.Traffic.TodayTokens = todayTok
	result.Traffic.TotalTokens = totalTok
	result.Traffic.TodayCostMicros = todayMicros
	result.Traffic.TotalCostMicros = totalMicros

	minutesToday := max(1.0, time.Since(today).Minutes())
	result.Traffic.RPM = float64(todayReqs) / minutesToday
	result.Traffic.TPM = float64(todayTok) / minutesToday

	for model, ma := range byModel {
		result.TopModels = append(result.TopModels, UsageModel{
			Model:      model,
			Requests:   ma.reqs,
			Tokens:     ma.tokens,
			CostMicros: ma.actualMicros,
		})
	}
	sort.Slice(result.TopModels, func(i, j int) bool {
		if result.TopModels[i].Tokens != result.TopModels[j].Tokens {
			return result.TopModels[i].Tokens > result.TopModels[j].Tokens
		}
		return result.TopModels[i].Model < result.TopModels[j].Model
	})
	if len(result.TopModels) > 10 {
		result.TopModels = result.TopModels[:10]
	}

	// Top groups from UsageHour (last 7 days).
	startHour := today.AddDate(0, 0, -6).UTC().Truncate(time.Hour).Unix()
	hq := s.Database.UsageHour.Query().Where(usagehour.HourGTE(startHour))
	if !allSites {
		hq = hq.Where(usagehour.SiteIDIn(siteIDs...))
	}
	if hourRows, hErr := hq.Limit(50000).All(ctx); hErr == nil {
		byGrp := make(map[fleetstore.KeyRef]*overviewGroupStat)
		for _, hr := range hourRows {
			if hr.GroupID < 1 {
				continue
			}
			ref := fleetstore.KeyRef{SiteID: hr.SiteID, KeyID: hr.GroupID}
			gs := byGrp[ref]
			if gs == nil {
				gs = &overviewGroupStat{
					GroupID: hr.GroupID,
					Name:    groupNames[ref],
				}
				byGrp[ref] = gs
			}
			gs.Requests += hr.Requests
			gs.Tokens += hr.InputTokens + hr.OutputTokens + hr.CacheReadTokens + hr.CacheWriteTokens
			gs.CostMicros += hr.ActualMicros
		}
		for _, gs := range byGrp {
			result.TopGroups = append(result.TopGroups, *gs)
		}
		sort.Slice(result.TopGroups, func(i, j int) bool {
			if result.TopGroups[i].CostMicros != result.TopGroups[j].CostMicros {
				return result.TopGroups[i].CostMicros > result.TopGroups[j].CostMicros
			}
			return result.TopGroups[i].GroupID < result.TopGroups[j].GroupID
		})
		if len(result.TopGroups) > 8 {
			result.TopGroups = result.TopGroups[:8]
		}
	}

	// Top users from UsageDay (key dimension) mapped via SiteAPIKey -> SiteUser.
	if users, uErr := computeTopUsers(ctx, s, allSites, siteIDs, startDay, endDay, 8); uErr == nil {
		result.TopUsers = users
	}

	return result, nil
}

func computeTopUsers(ctx context.Context, s *core.Server, allSites bool, siteIDs []int64, startDay, endDay string, limit int) ([]overviewUserRank, error) {
	rows, _, err := computeUserRankingAndTotals(ctx, s, allSites, siteIDs, startDay, endDay, limit)
	return rows, err
}

func computeUserRankingAndTotals(ctx context.Context, s *core.Server, allSites bool, siteIDs []int64, startDay, endDay string, limit int) ([]overviewUserRank, UsageUserTotals, error) {
	dq := s.Database.UsageDay.Query().Where(
		usageday.DimensionEQ(usageday.DimensionKey),
		usageday.DayGTE(startDay),
		usageday.DayLTE(endDay),
	)
	if !allSites {
		dq = dq.Where(usageday.SiteIDIn(siteIDs...))
	}
	keyDays, err := dq.Limit(50000).All(ctx)
	if err != nil || len(keyDays) == 0 {
		return []overviewUserRank{}, UsageUserTotals{}, err
	}
	// catalog:history
	kq := s.Database.SiteAPIKey.Query()
	if !allSites {
		kq = kq.Where(siteapikey.SiteIDIn(siteIDs...))
	}
	keys, err := kq.Select(siteapikey.FieldSiteID, siteapikey.FieldKeyID, siteapikey.FieldUserID).Limit(20000).All(ctx)
	if err != nil {
		return []overviewUserRank{}, UsageUserTotals{}, err
	}
	keyOwner := make(map[fleetstore.KeyRef]int64, len(keys))
	for _, k := range keys {
		keyOwner[fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.KeyID}] = k.UserID
	}
	// catalog:history
	uq := s.Database.SiteUser.Query()
	if !allSites {
		uq = uq.Where(siteuser.SiteIDIn(siteIDs...))
	}
	users, err := uq.Select(siteuser.FieldSiteID, siteuser.FieldUserID, siteuser.FieldEmail, siteuser.FieldUsername, siteuser.FieldDeleted).Limit(20000).All(ctx)
	if err != nil {
		return []overviewUserRank{}, UsageUserTotals{}, err
	}
	userLabels := make(map[fleetstore.KeyRef]string, len(users))
	for _, u := range users {
		label := strings.TrimSpace(u.Email)
		if label == "" {
			label = strings.TrimSpace(u.Username)
		}
		if u.Deleted {
			if label == "" {
				label = "未知用户（已删除）"
			} else {
				label += "（已删除）"
			}
		}
		userLabels[fleetstore.KeyRef{SiteID: u.SiteID, KeyID: u.UserID}] = label
	}

	var totals UsageUserTotals
	byUser := make(map[fleetstore.KeyRef]*overviewUserRank)
	for _, d := range keyDays {
		uid := keyOwner[fleetstore.KeyRef{SiteID: d.SiteID, KeyID: d.RefID}]
		if uid < 1 {
			continue
		}
		tokens := d.InputTokens + d.OutputTokens + d.CacheReadTokens + d.CacheWriteTokens
		uref := fleetstore.KeyRef{SiteID: d.SiteID, KeyID: uid}
		item := byUser[uref]
		if item == nil {
			item = &overviewUserRank{
				UserID: uid,
				Email:  userLabels[uref],
			}
			byUser[uref] = item
		}
		item.Requests += d.Requests
		item.Tokens += tokens
		item.CostMicros += d.ActualMicros
		totals.Requests += d.Requests
		totals.Tokens += tokens
		totals.CostMicros += d.ActualMicros
	}
	out := make([]overviewUserRank, 0, len(byUser))
	for _, item := range byUser {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CostMicros != out[j].CostMicros {
			return out[i].CostMicros > out[j].CostMicros
		}
		return out[i].UserID < out[j].UserID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, totals, nil
}
