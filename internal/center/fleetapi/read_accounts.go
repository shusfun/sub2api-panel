package fleetapi

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *Handler) getSuppliers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	ctx := r.Context()
	days7 := h.lastNDays(7)
	accounts, err := h.repo.ListAccounts(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	suppliers, err := h.repo.ListSuppliers(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	accDays, err := h.repo.ListUsageDays(ctx, scope.siteIDs, days7[0], days7[len(days7)-1], fleetstore.DimensionAccount)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	type runwayReader interface {
		SupplierRunwayDays() map[string]int
	}
	var runwayMap map[string]int
	if rr, ok := h.repo.(runwayReader); ok {
		runwayMap = rr.SupplierRunwayDays()
	}

	supByHost := make(map[string]fleetstore.SupplierRecord, len(suppliers))
	for _, s := range suppliers {
		supByHost[strings.ToLower(strings.TrimSpace(s.Host))] = s
	}

	costByAccDay := make(map[fleetstore.KeyRef]map[string]int64)
	for _, d := range accDays {
		ref := fleetstore.KeyRef{SiteID: d.SiteID, KeyID: d.RefID}
		byDay, ok := costByAccDay[ref]
		if !ok {
			byDay = make(map[string]int64, 7)
			costByAccDay[ref] = byDay
		}
		byDay[d.Day] += d.AccountCostMicros
	}

	type hostAgg struct {
		host     string
		name     string
		kind     string
		sites    map[int64]struct{}
		daily    [7]int64
		cost7d   int64
		minRate  int64
		maxRate  int64
		hasRate  bool
		mismatch bool
	}
	aggs := make(map[string]*hostAgg)
	if scope.allSites {
		for host, sup := range supByHost {
			name := sup.DisplayName
			if strings.TrimSpace(name) == "" {
				name = host
			}
			aggs[host] = &hostAgg{host: host, name: name, kind: sup.Kind, sites: make(map[int64]struct{})}
		}
	}

	var totalCost7d int64
	dayIdx := make(map[string]int, 7)
	for i, d := range days7 {
		dayIdx[d] = i
	}
	for _, acc := range accounts {
		if acc.Status == "deleted" || acc.UpstreamHost == nil {
			continue
		}
		host := strings.ToLower(strings.TrimSpace(*acc.UpstreamHost))
		if host == "" {
			continue
		}
		agg, ok := aggs[host]
		if !ok {
			sup := supByHost[host]
			name := sup.DisplayName
			if strings.TrimSpace(name) == "" {
				name = host
			}
			kind := sup.Kind
			if kind == "" {
				if acc.Official {
					kind = fleetstore.SupplierKindOfficial
				} else {
					kind = fleetstore.SupplierKindRelay
				}
			}
			agg = &hostAgg{host: host, name: name, kind: kind, sites: make(map[int64]struct{})}
			aggs[host] = agg
		}
		agg.sites[acc.SiteID] = struct{}{}
		if isRateMismatch(acc) {
			agg.mismatch = true
		}
		if !agg.hasRate || acc.RateMicros < agg.minRate {
			agg.minRate = acc.RateMicros
		}
		if !agg.hasRate || acc.RateMicros > agg.maxRate {
			agg.maxRate = acc.RateMicros
		}
		agg.hasRate = true

		if byDay := costByAccDay[fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: acc.AccountID}]; byDay != nil {
			for d, c := range byDay {
				if idx, ok := dayIdx[d]; ok {
					agg.daily[idx] += c
					agg.cost7d += c
					totalCost7d += c
				}
			}
		}
	}

	items := make([]SupplierView, 0, len(aggs))
	for _, agg := range aggs {
		var rateLabel string
		if agg.hasRate {
			if agg.minRate == agg.maxRate {
				rateLabel = formatRateLabel(agg.minRate)
			} else {
				rateLabel = formatRateLabel(agg.minRate) + "~" + formatRateLabel(agg.maxRate)
			}
		}
		var runway *int
		if days, ok := runwayMap[agg.host]; ok {
			v := days
			runway = &v
		}
		daily := make([]int64, 7)
		copy(daily, agg.daily[:])
		items = append(items, SupplierView{
			Host:             agg.host,
			Name:             agg.name,
			Kind:             agg.kind,
			SiteCount:        len(agg.sites),
			BalanceMicros:    nil,
			RunwayDays:       runway,
			Cost7dMicros:     agg.cost7d,
			CostSharePct:     roundPct(agg.cost7d, totalCost7d),
			DailyCost7dMicro: daily,
			RateLabel:        rateLabel,
			Mismatch:         agg.mismatch,
			PatrolOKPct:      nil,
			Window5hPct:      nil,
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Cost7dMicros != items[j].Cost7dMicros {
			return items[i].Cost7dMicros > items[j].Cost7dMicros
		}
		return items[i].Host < items[j].Host
	})
	platform.WriteJSON(w, http.StatusOK, SuppliersListView{Items: items})
	return nil
}

func (h *Handler) getAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("q")))
	statusFilter := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("status")))
	if statusFilter != "" {
		switch statusFilter {
		case "ok", "warn", "bad", "off":
		default:
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}

	items, err := h.buildAccountViews(r, scope)
	if err != nil {
		return err
	}
	filtered := make([]AccountSummaryView, 0, len(items))
	for _, it := range items {
		if statusFilter != "" && it.Status != statusFilter {
			continue
		}
		if q != "" {
			hay := strings.ToLower(it.Name + " " + it.SiteName + " " + it.Platform + " " + it.GroupName)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, it)
	}
	platform.WriteJSON(w, http.StatusOK, AccountsListView{Items: filtered})
	return nil
}

func (h *Handler) getAccountDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := platform.PathID(r, "site_id")
	if err != nil {
		return err
	}
	accountID, err := platform.PathID(r, "account_id")
	if err != nil {
		return err
	}
	if !platform.Can(a.Operator, platform.ActionPoolRead, siteID) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	ctx := r.Context()
	siteRow, err := h.repo.GetSite(ctx, siteID)
	if err != nil {
		if err == ErrNotFound {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	acc, err := h.repo.GetAccount(ctx, siteID, accountID)
	if err != nil {
		if err == ErrNotFound {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	scope := siteScope{
		sites:    []SiteRow{*siteRow},
		siteIDs:  []int64{siteID},
		siteByID: map[int64]SiteRow{siteID: *siteRow},
		siteKeys: []string{siteRow.SiteKey},
	}
	views, err := h.buildAccountViews(r, scope)
	if err != nil {
		return err
	}
	var overview AccountSummaryView
	found := false
	for _, v := range views {
		if v.AccountID == accountID {
			overview = v
			found = true
			break
		}
	}
	if !found {
		return platform.Fail(http.StatusNotFound, "not_found")
	}

	groups, _ := h.repo.ListGroups(ctx, []int64{siteID})
	ags, _ := h.repo.ListAccountGroups(ctx, []int64{siteID})
	groupNamesByID := make(map[int64]string, len(groups))
	for _, g := range groups {
		groupNamesByID[g.GroupID] = g.Name
	}
	groupNames := make([]string, 0)
	for _, ag := range ags {
		if ag.AccountID == accountID {
			if name := groupNamesByID[ag.GroupID]; name != "" {
				groupNames = append(groupNames, name)
			}
		}
	}
	sort.Strings(groupNames)

	var monthlyFee *int64
	if acc.UpstreamHost != nil {
		suppliers, _ := h.repo.ListSuppliers(ctx)
		host := strings.ToLower(strings.TrimSpace(*acc.UpstreamHost))
		for _, sup := range suppliers {
			if strings.ToLower(strings.TrimSpace(sup.Host)) == host {
				monthlyFee = cloneInt64Ptr(sup.MonthlyFeeMicros)
				break
			}
		}
	}
	days7 := h.lastNDays(7)
	accDays7, _ := h.repo.ListUsageDays(ctx, []int64{siteID}, days7[0], days7[len(days7)-1], fleetstore.DimensionAccount)
	var cost7d int64
	for _, d := range accDays7 {
		if d.RefID == accountID {
			cost7d += d.AccountCostMicros
		}
	}

	platform.WriteJSON(w, http.StatusOK, AccountDetailView{
		Overview: overview,
		Access: AccountAccessView{
			Platform:     acc.Platform,
			AccountType:  acc.AccountType,
			Official:     acc.Official,
			UpstreamHost: cloneStringPtr(acc.UpstreamHost),
		},
		ModelCompare: AccountModelCompareView{
			RateMicros:          acc.RateMicros,
			UpstreamRateMicros:  cloneInt64Ptr(acc.UpstreamRateMicros),
			EffectiveRateMicros: overview.EffectiveRateMicros,
			RateSyncEnabled:     acc.RateSyncEnabled,
			Mismatch:            isRateMismatch(*acc),
		},
		Dispatch: AccountDispatchView{
			Priority:    acc.Priority,
			Concurrency: acc.Concurrency,
			Schedulable: acc.Schedulable,
			Groups:      groupNames,
		},
		HealthTests: []AccountHealthTestView{},
		Ledger: AccountLedgerView{
			BalanceMicros:  nil,
			MonthlyFeeMicr: monthlyFee,
			Cost7dMicros:   cost7d,
			RunwayDays:     nil,
		},
	})
	return nil
}

func (h *Handler) buildAccountViews(r *http.Request, scope siteScope) ([]AccountSummaryView, error) {
	ctx := r.Context()
	accounts, err := h.repo.ListAccounts(ctx, scope.siteIDs)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	groups, err := h.repo.ListGroups(ctx, scope.siteIDs)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	ags, err := h.repo.ListAccountGroups(ctx, scope.siteIDs)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	suppliers, err := h.repo.ListSuppliers(ctx)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	supByHost := make(map[string]fleetstore.SupplierRecord, len(suppliers))
	for _, s := range suppliers {
		supByHost[strings.ToLower(strings.TrimSpace(s.Host))] = s
	}

	monthPeriod, _ := h.resolvePeriod("month")
	monthAccDays, err := h.repo.ListUsageDays(ctx, scope.siteIDs, monthPeriod.startDay, monthPeriod.endDay, fleetstore.DimensionAccount)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	monthStd := make(map[fleetstore.KeyRef]int64)
	for _, d := range monthAccDays {
		monthStd[fleetstore.KeyRef{SiteID: d.SiteID, KeyID: d.RefID}] += d.StdMicros
	}

	startHour, endHour := h.todayUTCHourWindow()
	todayHours, err := h.repo.ListUsageHours(ctx, scope.siteIDs, startHour, endHour)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	loc := h.loc()
	type accToday struct {
		cost   int64
		reqs   int64
		hourly [24]int64
	}
	todayMap := make(map[fleetstore.KeyRef]*accToday)
	for _, hr := range todayHours {
		ref := fleetstore.KeyRef{SiteID: hr.SiteID, KeyID: hr.AccountID}
		st, ok := todayMap[ref]
		if !ok {
			st = &accToday{}
			todayMap[ref] = st
		}
		st.cost += hr.AccountCostMicros
		st.reqs += hr.Requests
		hourIdx := time.Unix(hr.Hour, 0).UTC().In(loc).Hour()
		if hourIdx >= 0 && hourIdx < 24 {
			st.hourly[hourIdx] += hr.Requests
		}
	}

	groupNameByRef := make(map[fleetstore.KeyRef]string, len(groups))
	for _, g := range groups {
		groupNameByRef[fleetstore.KeyRef{SiteID: g.SiteID, KeyID: g.GroupID}] = g.Name
	}
	firstGroup := make(map[fleetstore.KeyRef]string)
	for _, ag := range ags {
		ref := fleetstore.KeyRef{SiteID: ag.SiteID, KeyID: ag.AccountID}
		if _, exists := firstGroup[ref]; !exists {
			if gn := groupNameByRef[fleetstore.KeyRef{SiteID: ag.SiteID, KeyID: ag.GroupID}]; gn != "" {
				firstGroup[ref] = gn
			}
		}
	}

	out := make([]AccountSummaryView, 0, len(accounts))
	for _, acc := range accounts {
		ref := fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: acc.AccountID}
		st, stText := classifyAccountStatus(acc)
		var effRate *int64
		if acc.Official && acc.UpstreamHost != nil {
			host := strings.ToLower(strings.TrimSpace(*acc.UpstreamHost))
			if sup, ok := supByHost[host]; ok {
				effRate = effectiveOfficialRateMicros(sup.MonthlyFeeMicros, monthStd[ref])
			}
		}
		var todayCost, todayReqs int64
		hourly := make([]int64, 24)
		if t := todayMap[ref]; t != nil {
			todayCost = t.cost
			todayReqs = t.reqs
			copy(hourly, t.hourly[:])
		}
		syncedCost := todayCost
		if acc.UpstreamRateMicros != nil && acc.RateMicros > 0 {
			syncedCost = computeScaledCostMicros(todayCost, acc.RateMicros, *acc.UpstreamRateMicros)
		}
		out = append(out, AccountSummaryView{
			SiteID:                acc.SiteID,
			SiteName:              scope.siteByID[acc.SiteID].Name,
			AccountID:             acc.AccountID,
			Name:                  acc.Name,
			Official:              acc.Official,
			Platform:              acc.Platform,
			GroupName:             firstGroup[ref],
			Status:                st,
			StatusText:            stText,
			RateMicros:            acc.RateMicros,
			UpstreamRateMicros:    cloneInt64Ptr(acc.UpstreamRateMicros),
			EffectiveRateMicros:   effRate,
			TodayCostMicros:       todayCost,
			TodayCostSyncedMicros: syncedCost,
			TodayRequests:         todayReqs,
			HourlyRequests:        hourly,
			BalanceMicros:         nil,
			Window5hPct:           nil,
			Priority:              acc.Priority,
			Schedulable:           acc.Schedulable,
		})
	}
	return out, nil
}

func classifyAccountStatus(acc fleetstore.SiteAccountRecord) (status, text string) {
	raw := strings.ToLower(strings.TrimSpace(acc.Status))
	if !acc.Schedulable || raw == "disabled" || raw == "off" || raw == "deleted" || raw == "inactive" {
		return "off", "已停用"
	}
	if raw == "error" || raw == "bad" || raw == "banned" || raw == "expired" {
		return "bad", "异常"
	}
	if isRateMismatch(acc) {
		return "warn", "倍率不一致"
	}
	return "ok", "正常"
}
