package observe

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteaccountgroup"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type opsPlatformConcurrency struct {
	Platform       string  `json:"platform"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
	TotalAccounts  int64   `json:"total_accounts"`
	AvailableCount int64   `json:"available_count"`
	RateLimitCount int64   `json:"rate_limit_count"`
	ErrorCount     int64   `json:"error_count"`
}

type opsGroupConcurrency struct {
	GroupID        int64   `json:"group_id"`
	GroupName      string  `json:"group_name"`
	Platform       string  `json:"platform"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
	TotalAccounts  int64   `json:"total_accounts"`
	AvailableCount int64   `json:"available_count"`
	RateLimitCount int64   `json:"rate_limit_count"`
	ErrorCount     int64   `json:"error_count"`
}

type opsAccountRuntime struct {
	AccountID              int64    `json:"account_id"`
	AccountName            string   `json:"account_name"`
	Platform               string   `json:"platform"`
	GroupID                int64    `json:"group_id"`
	GroupName              string   `json:"group_name"`
	Status                 string   `json:"status"`
	CurrentInUse           int64    `json:"current_in_use"`
	MaxCapacity            int64    `json:"max_capacity"`
	LoadPercentage         float64  `json:"load_percentage"`
	WaitingInQueue         int64    `json:"waiting_in_queue"`
	IsAvailable            bool     `json:"is_available"`
	IsRateLimited          bool     `json:"is_rate_limited"`
	RateLimitResetAt       string   `json:"rate_limit_reset_at,omitempty"`
	RateLimitRemainingSec  int64    `json:"rate_limit_remaining_sec"`
	IsOverloaded           bool     `json:"is_overloaded"`
	OverloadUntil          string   `json:"overload_until,omitempty"`
	OverloadRemainingSec   int64    `json:"overload_remaining_sec"`
	TempUnschedulableUntil string   `json:"temp_unschedulable_until,omitempty"`
	TrafficSharePct        *float64 `json:"traffic_share_pct"`
	HasError               bool     `json:"has_error"`
}

type opsUserConcurrency struct {
	UserID         int64   `json:"user_id"`
	UserEmail      string  `json:"user_email"`
	Username       string  `json:"username"`
	CurrentInUse   int64   `json:"current_in_use"`
	MaxCapacity    int64   `json:"max_capacity"`
	LoadPercentage float64 `json:"load_percentage"`
	WaitingInQueue int64   `json:"waiting_in_queue"`
}

type opsConcurrencyView struct {
	Enabled   bool                     `json:"enabled"`
	Timestamp string                   `json:"timestamp"`
	QPS       opsRateView              `json:"qps"`
	TPS       opsRateView              `json:"tps"`
	Platforms []opsPlatformConcurrency `json:"platforms"`
	Groups    []opsGroupConcurrency    `json:"groups"`
	Accounts  []opsAccountRuntime      `json:"accounts"`
	Users     []opsUserConcurrency     `json:"users"`
}

func opsConcurrency(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		params, err := parseOpsScopeQuery(r.URL.Query())
		if err != nil {
			return err
		}
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, params)
		if err != nil {
			return err
		}
		result, err := fetchOpsConcurrency(s, r.Context(), allSites, siteIDs, params)
		return platform.Send(w, http.StatusOK, result, err)
	}
}

// fetchOpsConcurrency merges live Gate real-time ops samples from GateHub's bounded
// in-memory cache with center catalog snapshots (SiteAccount, SiteGroup, SiteAccountGroup).
func fetchOpsConcurrency(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, params url.Values) (opsConcurrencyView, error) {
	result := opsConcurrencyView{
		Enabled:   s != nil && (s.Database != nil || s.GateHub != nil),
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Platforms: []opsPlatformConcurrency{},
		Groups:    []opsGroupConcurrency{},
		Accounts:  []opsAccountRuntime{},
		Users:     []opsUserConcurrency{},
	}
	if s == nil || (!allSites && len(siteIDs) == 0) {
		return result, nil
	}
	platFilter := strings.ToLower(strings.TrimSpace(params.Get("platform")))
	var groupFilter int64
	if raw := params.Get("group_id"); raw != "" {
		groupFilter, _ = strconv.ParseInt(raw, 10, 64)
	}

	// Prefer fresh Gate real-time samples when present.
	if live := lookupOpsRealtimeEntries(s, ctx, allSites, siteIDs); len(live) > 0 {
		return mergeLiveOpsConcurrency(live, platFilter, groupFilter), nil
	}
	if s.Database == nil {
		return result, nil
	}

	gq := s.Database.SiteGroup.Query().Where(sitegroup.StatusNEQ("deleted"))
	if !allSites {
		gq = gq.Where(sitegroup.SiteIDIn(siteIDs...))
	}
	groups, _ := gq.Limit(5000).All(ctx)
	groupByRef := make(map[fleetstore.KeyRef]string, len(groups))
	groupPlatByRef := make(map[fleetstore.KeyRef]string, len(groups))
	for _, g := range groups {
		ref := fleetstore.KeyRef{SiteID: g.SiteID, KeyID: g.GroupID}
		groupByRef[ref] = g.Name
		groupPlatByRef[ref] = g.Platform
	}

	agq := s.Database.SiteAccountGroup.Query()
	if !allSites {
		agq = agq.Where(siteaccountgroup.SiteIDIn(siteIDs...))
	}
	memberships, _ := agq.Limit(20000).All(ctx)
	accGroups := make(map[fleetstore.KeyRef][]int64)
	for _, m := range memberships {
		if _, ok := groupByRef[fleetstore.KeyRef{SiteID: m.SiteID, KeyID: m.GroupID}]; !ok {
			continue
		}
		ref := fleetstore.KeyRef{SiteID: m.SiteID, KeyID: m.AccountID}
		accGroups[ref] = append(accGroups[ref], m.GroupID)
	}

	aq := s.Database.SiteAccount.Query().Where(siteaccount.StatusNEQ("deleted"))
	if !allSites {
		aq = aq.Where(siteaccount.SiteIDIn(siteIDs...))
	}
	accounts, err := aq.Limit(10000).All(ctx)
	if err != nil {
		return result, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	platMap := make(map[string]*opsPlatformConcurrency)
	grpMap := make(map[fleetstore.KeyRef]*opsGroupConcurrency)
	for _, acc := range accounts {
		plat := strings.TrimSpace(acc.Platform)
		if plat == "" {
			plat = "unknown"
		}
		if platFilter != "" && strings.ToLower(plat) != platFilter {
			continue
		}
		accRef := fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: acc.AccountID}
		gids := accGroups[accRef]
		if groupFilter > 0 {
			found := false
			for _, gid := range gids {
				if gid == groupFilter {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		status := strings.ToLower(strings.TrimSpace(acc.Status))
		isRateLimited := status == "rate_limit" || status == "rate_limited" || status == "ratelimit"
		isOverloaded := status == "overload" || status == "overloaded"
		hasError := status == "error"
		isAvailable := acc.Schedulable && (status == "active" || status == "normal")

		var primaryGID int64
		var primaryGName string
		if len(gids) > 0 {
			primaryGID = gids[0]
			primaryGName = groupByRef[fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: primaryGID}]
		}
		result.Accounts = append(result.Accounts, opsAccountRuntime{
			AccountID:     acc.AccountID,
			AccountName:   acc.Name,
			Platform:      plat,
			GroupID:       primaryGID,
			GroupName:     primaryGName,
			Status:        acc.Status,
			MaxCapacity:   int64(acc.Concurrency),
			IsAvailable:   isAvailable,
			IsRateLimited: isRateLimited,
			IsOverloaded:  isOverloaded,
			HasError:      hasError,
		})

		pm := platMap[plat]
		if pm == nil {
			pm = &opsPlatformConcurrency{Platform: plat}
			platMap[plat] = pm
		}
		pm.TotalAccounts++
		pm.MaxCapacity += int64(acc.Concurrency)
		if isAvailable {
			pm.AvailableCount++
		}
		if isRateLimited {
			pm.RateLimitCount++
		}
		if hasError {
			pm.ErrorCount++
		}

		for _, gid := range gids {
			if groupFilter > 0 && gid != groupFilter {
				continue
			}
			gref := fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: gid}
			gm := grpMap[gref]
			if gm == nil {
				gp := groupPlatByRef[gref]
				if gp == "" {
					gp = plat
				}
				gm = &opsGroupConcurrency{
					GroupID:   gid,
					GroupName: groupByRef[gref],
					Platform:  gp,
				}
				grpMap[gref] = gm
			}
			gm.TotalAccounts++
			gm.MaxCapacity += int64(acc.Concurrency)
			if isAvailable {
				gm.AvailableCount++
			}
			if isRateLimited {
				gm.RateLimitCount++
			}
			if hasError {
				gm.ErrorCount++
			}
		}
	}

	for _, pm := range platMap {
		result.Platforms = append(result.Platforms, *pm)
	}
	sort.Slice(result.Platforms, func(i, j int) bool { return result.Platforms[i].Platform < result.Platforms[j].Platform })

	for _, gm := range grpMap {
		result.Groups = append(result.Groups, *gm)
	}
	sort.Slice(result.Groups, func(i, j int) bool { return result.Groups[i].GroupID < result.Groups[j].GroupID })

	sort.Slice(result.Accounts, func(i, j int) bool {
		if result.Accounts[i].HasError != result.Accounts[j].HasError {
			return result.Accounts[i].HasError
		}
		if result.Accounts[i].IsRateLimited != result.Accounts[j].IsRateLimited {
			return result.Accounts[i].IsRateLimited
		}
		return result.Accounts[i].AccountID < result.Accounts[j].AccountID
	})
	return result, nil
}

func lookupOpsRealtimeEntries(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64) []gatehub.OpsRealtimeEntry {
	if s == nil || s.GateHub == nil {
		return nil
	}
	if allSites {
		return s.GateHub.ListOpsRealtime(nil)
	}
	if s.Database == nil || len(siteIDs) == 0 {
		return nil
	}
	intIDs := make([]int, 0, len(siteIDs))
	for _, id := range siteIDs {
		intIDs = append(intIDs, int(id))
	}
	rows, err := s.Database.Site.Query().Where(site.IDIn(intIDs...)).Select(site.FieldSiteKey).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil
	}
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.SiteKey != "" {
			keys = append(keys, r.SiteKey)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	return s.GateHub.ListOpsRealtime(keys)
}

func mergeLiveOpsConcurrency(entries []gatehub.OpsRealtimeEntry, platFilter string, groupFilter int64) opsConcurrencyView {
	out := opsConcurrencyView{
		Enabled:   false,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Platforms: []opsPlatformConcurrency{},
		Groups:    []opsGroupConcurrency{},
		Accounts:  []opsAccountRuntime{},
		Users:     []opsUserConcurrency{},
	}
	platMap := make(map[string]*opsPlatformConcurrency)
	grpMap := make(map[int64]*opsGroupConcurrency)
	userMap := make(map[int64]*opsUserConcurrency)
	var latest time.Time

	for _, e := range entries {
		sm := e.Sample
		if sm == nil {
			continue
		}
		if sm.Enabled {
			out.Enabled = true
		}
		if sm.ObservedAt.After(latest) {
			latest = sm.ObservedAt
		}
		out.QPS.Current += sm.QPS.Current
		out.QPS.Peak += sm.QPS.Peak
		out.QPS.Avg += sm.QPS.Avg
		out.TPS.Current += sm.TPS.Current
		out.TPS.Peak += sm.TPS.Peak
		out.TPS.Avg += sm.TPS.Avg

		for _, p := range sm.Platforms {
			if platFilter != "" && strings.ToLower(p.Platform) != platFilter {
				continue
			}
			pm := platMap[p.Platform]
			if pm == nil {
				pm = &opsPlatformConcurrency{Platform: p.Platform}
				platMap[p.Platform] = pm
			}
			pm.CurrentInUse += p.CurrentInUse
			pm.MaxCapacity += p.MaxCapacity
			pm.WaitingInQueue += p.WaitingInQueue
			pm.TotalAccounts += p.TotalAccounts
			pm.AvailableCount += p.AvailableCount
			pm.RateLimitCount += p.RateLimitCount
			pm.ErrorCount += p.ErrorCount
		}
		for _, g := range sm.Groups {
			if platFilter != "" && strings.ToLower(g.Platform) != platFilter {
				continue
			}
			if groupFilter > 0 && g.GroupID != groupFilter {
				continue
			}
			gm := grpMap[g.GroupID]
			if gm == nil {
				gm = &opsGroupConcurrency{
					GroupID:   g.GroupID,
					GroupName: g.GroupName,
					Platform:  g.Platform,
				}
				grpMap[g.GroupID] = gm
			}
			gm.CurrentInUse += g.CurrentInUse
			gm.MaxCapacity += g.MaxCapacity
			gm.WaitingInQueue += g.WaitingInQueue
			gm.TotalAccounts += g.TotalAccounts
			gm.AvailableCount += g.AvailableCount
			gm.RateLimitCount += g.RateLimitCount
			gm.ErrorCount += g.ErrorCount
		}
		for _, a := range sm.Accounts {
			if platFilter != "" && strings.ToLower(a.Platform) != platFilter {
				continue
			}
			if groupFilter > 0 && a.GroupID != groupFilter {
				continue
			}
			out.Accounts = append(out.Accounts, opsAccountRuntime{
				AccountID:              a.AccountID,
				AccountName:            a.AccountName,
				Platform:               a.Platform,
				GroupID:                a.GroupID,
				GroupName:              a.GroupName,
				Status:                 a.Status,
				CurrentInUse:           a.CurrentInUse,
				MaxCapacity:            a.MaxCapacity,
				LoadPercentage:         a.LoadPercentage,
				WaitingInQueue:         a.WaitingInQueue,
				IsAvailable:            a.IsAvailable,
				IsRateLimited:          a.IsRateLimited,
				RateLimitResetAt:       a.RateLimitResetAt,
				RateLimitRemainingSec:  a.RateLimitRemainingSec,
				IsOverloaded:           a.IsOverloaded,
				OverloadUntil:          a.OverloadUntil,
				OverloadRemainingSec:   a.OverloadRemainingSec,
				TempUnschedulableUntil: a.TempUnschedulableUntil,
				HasError:               a.HasError,
			})
		}
		for _, u := range sm.Users {
			um := userMap[u.UserID]
			if um == nil {
				um = &opsUserConcurrency{
					UserID:    u.UserID,
					UserEmail: u.UserEmail,
					Username:  u.Username,
				}
				userMap[u.UserID] = um
			}
			um.CurrentInUse += u.CurrentInUse
			um.MaxCapacity += u.MaxCapacity
			um.WaitingInQueue += u.WaitingInQueue
		}
	}

	if !latest.IsZero() {
		out.Timestamp = latest.UTC().Format(time.RFC3339)
	}
	for _, pm := range platMap {
		if pm.MaxCapacity > 0 {
			pm.LoadPercentage = float64(pm.CurrentInUse) * 100.0 / float64(pm.MaxCapacity)
		}
		out.Platforms = append(out.Platforms, *pm)
	}
	sort.Slice(out.Platforms, func(i, j int) bool { return out.Platforms[i].Platform < out.Platforms[j].Platform })

	for _, gm := range grpMap {
		if gm.MaxCapacity > 0 {
			gm.LoadPercentage = float64(gm.CurrentInUse) * 100.0 / float64(gm.MaxCapacity)
		}
		out.Groups = append(out.Groups, *gm)
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		if out.Groups[i].CurrentInUse != out.Groups[j].CurrentInUse {
			return out.Groups[i].CurrentInUse > out.Groups[j].CurrentInUse
		}
		return out.Groups[i].GroupID < out.Groups[j].GroupID
	})

	sort.Slice(out.Accounts, func(i, j int) bool {
		if out.Accounts[i].HasError != out.Accounts[j].HasError {
			return out.Accounts[i].HasError
		}
		if out.Accounts[i].IsRateLimited != out.Accounts[j].IsRateLimited {
			return out.Accounts[i].IsRateLimited
		}
		if out.Accounts[i].CurrentInUse != out.Accounts[j].CurrentInUse {
			return out.Accounts[i].CurrentInUse > out.Accounts[j].CurrentInUse
		}
		return out.Accounts[i].AccountID < out.Accounts[j].AccountID
	})

	for _, um := range userMap {
		if um.MaxCapacity > 0 {
			um.LoadPercentage = float64(um.CurrentInUse) * 100.0 / float64(um.MaxCapacity)
		}
		out.Users = append(out.Users, *um)
	}
	sort.Slice(out.Users, func(i, j int) bool {
		if out.Users[i].CurrentInUse != out.Users[j].CurrentInUse {
			return out.Users[i].CurrentInUse > out.Users[j].CurrentInUse
		}
		return out.Users[i].UserID < out.Users[j].UserID
	})
	return out
}
