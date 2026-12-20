package observe

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteaccountgroup"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/internal/center/fleetstore"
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

// fetchOpsConcurrency builds platform/group/account capacity and availability views
// strictly from center catalog snapshots (SiteAccount, SiteGroup, SiteAccountGroup).
func fetchOpsConcurrency(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, params url.Values) (opsConcurrencyView, error) {
	result := opsConcurrencyView{
		Enabled:   s != nil && s.Database != nil,
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Platforms: []opsPlatformConcurrency{},
		Groups:    []opsGroupConcurrency{},
		Accounts:  []opsAccountRuntime{},
		Users:     []opsUserConcurrency{},
	}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return result, nil
	}
	platFilter := strings.ToLower(strings.TrimSpace(params.Get("platform")))
	var groupFilter int64
	if raw := params.Get("group_id"); raw != "" {
		groupFilter, _ = strconv.ParseInt(raw, 10, 64)
	}

	gq := s.Database.SiteGroup.Query()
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
		ref := fleetstore.KeyRef{SiteID: m.SiteID, KeyID: m.AccountID}
		accGroups[ref] = append(accGroups[ref], m.GroupID)
	}

	aq := s.Database.SiteAccount.Query()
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
