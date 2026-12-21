package fleetapi

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *Handler) getGroups(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	ctx := r.Context()
	groups, err := h.repo.ListGroups(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	accounts, err := h.repo.ListAccounts(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	ags, err := h.repo.ListAccountGroups(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devices, err := h.repo.ListGateDevices(ctx, scope.siteKeys)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devByKey := h.resolveDeviceStates(ctx, devices)
	startHour, endHour := h.todayUTCHourWindow()
	todayHours, err := h.repo.ListUsageHours(ctx, scope.siteIDs, startHour, endHour)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	accByRef := make(map[fleetstore.KeyRef]fleetstore.SiteAccountRecord, len(accounts))
	for _, acc := range accounts {
		accByRef[fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: acc.AccountID}] = acc
	}
	groupAccCount := make(map[fleetstore.KeyRef]int)
	groupUsableCount := make(map[fleetstore.KeyRef]int)
	groupCap := make(map[fleetstore.KeyRef]int)
	for _, ag := range ags {
		acc, ok := accByRef[fleetstore.KeyRef{SiteID: ag.SiteID, KeyID: ag.AccountID}]
		if !ok {
			continue
		}
		gRef := fleetstore.KeyRef{SiteID: ag.SiteID, KeyID: ag.GroupID}
		groupAccCount[gRef]++
		if acc.Schedulable && strings.EqualFold(acc.Status, "active") {
			groupUsableCount[gRef]++
			groupCap[gRef] += acc.Concurrency
		}
	}
	todayRev := make(map[fleetstore.KeyRef]int64)
	hasToday := make(map[fleetstore.KeyRef]bool)
	for _, hr := range todayHours {
		gRef := fleetstore.KeyRef{SiteID: hr.SiteID, KeyID: hr.GroupID}
		todayRev[gRef] += hr.ActualMicros
		hasToday[gRef] = true
	}

	items := make([]GroupView, 0, len(groups))
	for _, g := range groups {
		gRef := fleetstore.KeyRef{SiteID: g.SiteID, KeyID: g.GroupID}
		health := "ok"
		if groupUsableCount[gRef] == 0 {
			health = "bad"
		}
		siteRow := scope.siteByID[g.SiteID]
		st := devByKey[siteRow.SiteKey]
		items = append(items, GroupView{
			SiteKey:            siteRow.SiteKey,
			SiteName:           siteRow.Name,
			GroupID:            formatInt64(g.GroupID),
			Name:               g.Name,
			Platform:           g.Platform,
			RateMicros:         g.RateMicros,
			AccountCount:       groupAccCount[gRef],
			Health:             health,
			TodayRevenueMicros: resolveTodayRevenue(siteRow, st.online, hasToday[gRef], todayRev[gRef]),
			Concurrency:        0,
			ConcurrencyCap:     groupCap[gRef],
			HourlyConcurrency:  make([]int64, 24),
			TemplateDrift:      siteRow.ConfigDriftCount > 0,
		})
	}
	platform.WriteJSON(w, http.StatusOK, GroupsListView{Items: items})
	return nil
}

func (h *Handler) getUsers(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionUserRead)
	if err != nil {
		return err
	}
	page, err := platform.RequestedPage(r)
	if err != nil {
		return err
	}
	pageSize := platform.PageSize
	if rawSize := strings.TrimSpace(r.URL.Query().Get("page_size")); rawSize != "" {
		parsed, pErr := strconv.Atoi(rawSize)
		if pErr != nil || parsed < 1 || parsed > 100 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		pageSize = parsed
	}
	q := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("q")))
	purposeFilter := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("purpose")))
	if purposeFilter != "" && purposeFilter != fleetstore.PurposeUser && purposeFilter != fleetstore.PurposeDownstream && purposeFilter != fleetstore.PurposeSelf {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	merge := r.URL.Query().Get("merge") == "1" || strings.EqualFold(r.URL.Query().Get("merge"), "true")
	sortBy := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("sort")))

	ctx := r.Context()
	users, err := h.repo.ListUsers(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	// Include deleted keys only for historical usage owner attribution; catalog KeyCount/purpose exclude deleted rows below.
	apiKeys, err := h.repo.ListAPIKeysIncludingDeleted(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	purposeRecords, err := h.repo.ListKeyPurposeRecords(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	days7 := h.lastNDays(7)
	dayIdx := make(map[string]int, 7)
	for i, d := range days7 {
		dayIdx[d] = i
	}
	keyDays, err := h.repo.ListUsageDays(ctx, scope.siteIDs, days7[0], days7[len(days7)-1], fleetstore.DimensionKey)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	purposeByKey := make(map[fleetstore.KeyRef]string, len(purposeRecords))
	for _, p := range purposeRecords {
		purposeByKey[fleetstore.KeyRef{SiteID: p.SiteID, KeyID: p.KeyID}] = p.Purpose
	}
	userKeys := make(map[fleetstore.KeyRef][]fleetstore.SiteAPIKeyRecord)
	keyOwner := make(map[fleetstore.KeyRef]fleetstore.KeyRef, len(apiKeys))
	for _, k := range apiKeys {
		uRef := fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.UserID}
		keyOwner[fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.KeyID}] = uRef
		if k.Status != "deleted" {
			userKeys[uRef] = append(userKeys[uRef], k)
		}
	}

	type userUsage struct {
		spend   int64
		profit  int64
		daily   [7]int64
		hasData bool
	}
	usageByUser := make(map[fleetstore.KeyRef]*userUsage)
	for _, d := range keyDays {
		uRef, ok := keyOwner[fleetstore.KeyRef{SiteID: d.SiteID, KeyID: d.RefID}]
		if !ok {
			continue
		}
		uu, ok := usageByUser[uRef]
		if !ok {
			uu = &userUsage{}
			usageByUser[uRef] = uu
		}
		uu.hasData = true
		uu.spend += d.ActualMicros
		// Align profit with Overview / fleetstore.ComputeProfit: self-use keys count cost only (zero revenue).
		row := [1]fleetstore.KeyUsageRow{{
			SiteID:            d.SiteID,
			KeyID:             d.RefID,
			ActualMicros:      d.ActualMicros,
			AccountCostMicros: d.AccountCostMicros,
		}}
		uu.profit += fleetstore.ComputeProfit(row[:], purposeByKey, true).ProfitMicros
		if idx, ok := dayIdx[d.Day]; ok {
			uu.daily[idx] += d.ActualMicros
		}
	}

	pickPurpose := func(cur, next string) string {
		rank := map[string]int{fleetstore.PurposeUser: 0, fleetstore.PurposeSelf: 1, fleetstore.PurposeDownstream: 2}
		if rank[next] > rank[cur] {
			return next
		}
		return cur
	}

	rawItems := make([]UserView, 0, len(users))
	if !merge {
		for _, u := range users {
			if q != "" && !strings.Contains(strings.ToLower(u.Email+" "+u.Username), q) {
				continue
			}
			uRef := fleetstore.KeyRef{SiteID: u.SiteID, KeyID: u.UserID}
			keys := userKeys[uRef]
			purpose := fleetstore.PurposeUser
			for _, k := range keys {
				purpose = pickPurpose(purpose, fleetstore.EffectivePurpose(purposeByKey[fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.KeyID}]))
			}
			daily := make([]int64, 7)
			var spend int64
			var profit *int64
			if uu := usageByUser[uRef]; uu != nil && uu.hasData {
				spend = uu.spend
				p := uu.profit
				profit = &p
				copy(daily, uu.daily[:])
			}
			sKey := scope.siteByID[u.SiteID].SiteKey
			sName := scope.siteByID[u.SiteID].Name
			uidStr := formatInt64(u.UserID)
			rawItems = append(rawItems, UserView{
				SiteKey:          &sKey,
				SiteName:         &sName,
				SiteCount:        1,
				UserID:           &uidStr,
				Email:            u.Email,
				Purpose:          purpose,
				BalanceMicros:    u.BalanceMicros,
				Spend7dMicros:    spend,
				Profit7dMicros:   profit,
				DailySpend7dMicr: daily,
				LastUsedAt:       formatUnixRFC3339Ptr(u.SiteUpdatedAt),
				KeyCount:         len(keys),
				Status:           u.Status,
			})
		}
	} else {
		type mergedAgg struct {
			email       string
			sites       map[int64]struct{}
			purpose     string
			balance     int64
			spend       int64
			profit      int64
			hasData     bool
			daily       [7]int64
			lastUpdated int64
			keyCount    int
			status      string
		}
		merged := make(map[string]*mergedAgg)
		order := make([]string, 0)
		for _, u := range users {
			if q != "" && !strings.Contains(strings.ToLower(u.Email+" "+u.Username), q) {
				continue
			}
			normEmail := strings.ToLower(strings.TrimSpace(u.Email))
			mergeKey := normEmail
			if mergeKey == "" {
				mergeKey = "__uid:" + scope.siteByID[u.SiteID].SiteKey + ":" + strconv.FormatInt(u.UserID, 10)
			}
			agg, ok := merged[mergeKey]
			if !ok {
				agg = &mergedAgg{
					email:   u.Email,
					sites:   make(map[int64]struct{}),
					purpose: fleetstore.PurposeUser,
					status:  u.Status,
				}
				merged[mergeKey] = agg
				order = append(order, mergeKey)
			}
			agg.sites[u.SiteID] = struct{}{}
			agg.balance += u.BalanceMicros
			if u.SiteUpdatedAt > agg.lastUpdated {
				agg.lastUpdated = u.SiteUpdatedAt
			}
			if strings.EqualFold(u.Status, "active") {
				agg.status = u.Status
			}
			uRef := fleetstore.KeyRef{SiteID: u.SiteID, KeyID: u.UserID}
			keys := userKeys[uRef]
			agg.keyCount += len(keys)
			for _, k := range keys {
				agg.purpose = pickPurpose(agg.purpose, fleetstore.EffectivePurpose(purposeByKey[fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.KeyID}]))
			}
			if uu := usageByUser[uRef]; uu != nil && uu.hasData {
				agg.hasData = true
				agg.spend += uu.spend
				agg.profit += uu.profit
				for i := 0; i < 7; i++ {
					agg.daily[i] += uu.daily[i]
				}
			}
		}
		for _, k := range order {
			agg := merged[k]
			daily := make([]int64, 7)
			copy(daily, agg.daily[:])
			var profit *int64
			if agg.hasData {
				p := agg.profit
				profit = &p
			}
			rawItems = append(rawItems, UserView{
				SiteKey:          nil,
				SiteName:         nil,
				SiteCount:        len(agg.sites),
				UserID:           nil,
				Email:            agg.email,
				Purpose:          agg.purpose,
				BalanceMicros:    agg.balance,
				Spend7dMicros:    agg.spend,
				Profit7dMicros:   profit,
				DailySpend7dMicr: daily,
				LastUsedAt:       formatUnixRFC3339Ptr(agg.lastUpdated),
				KeyCount:         agg.keyCount,
				Status:           agg.status,
			})
		}
	}

	switch sortBy {
	case "balance":
		sort.Slice(rawItems, func(i, j int) bool { return rawItems[i].BalanceMicros > rawItems[j].BalanceMicros })
	case "email":
		sort.Slice(rawItems, func(i, j int) bool { return strings.ToLower(rawItems[i].Email) < strings.ToLower(rawItems[j].Email) })
	case "last_used":
		sort.Slice(rawItems, func(i, j int) bool {
			li, lj := "", ""
			if rawItems[i].LastUsedAt != nil {
				li = *rawItems[i].LastUsedAt
			}
			if rawItems[j].LastUsedAt != nil {
				lj = *rawItems[j].LastUsedAt
			}
			return li > lj
		})
	default:
		sort.Slice(rawItems, func(i, j int) bool { return rawItems[i].Spend7dMicros > rawItems[j].Spend7dMicros })
	}

	if purposeFilter != "" {
		filtered := make([]UserView, 0, len(rawItems))
		for _, item := range rawItems {
			if item.Purpose == purposeFilter {
				filtered = append(filtered, item)
			}
		}
		rawItems = filtered
	}

	total := len(rawItems)
	pages := (total + pageSize - 1) / pageSize
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	paged := rawItems[start:end]
	if paged == nil {
		paged = []UserView{}
	}
	platform.WriteJSON(w, http.StatusOK, UsersListView{
		Items: paged,
		Total: total,
		More:  end < total,
		Pages: pages,
	})
	return nil
}

func (h *Handler) getUserKeys(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteRow, err := h.resolveSiteByKey(r.Context(), a.Operator, platform.ActionPoolWrite, r.PathValue("site_key"))
	if err != nil {
		return err
	}
	userID, err := platform.ParsePositiveIDString(r.PathValue("user_id"))
	if err != nil {
		return err
	}
	ctx := r.Context()
	apiKeys, err := h.repo.ListUserAPIKeys(ctx, siteRow.ID, userID)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if len(apiKeys) == 0 {
		platform.WriteJSON(w, http.StatusOK, UserKeysListView{Items: []UserKeyView{}})
		return nil
	}
	purposeRecords, err := h.repo.ListKeyPurposeRecords(ctx, []int64{siteRow.ID})
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	purposeByKey := make(map[int64]fleetstore.KeyPurposeRecord, len(purposeRecords))
	for _, p := range purposeRecords {
		if p.SiteID == siteRow.ID {
			purposeByKey[p.KeyID] = p
		}
	}
	sort.Slice(apiKeys, func(i, j int) bool { return apiKeys[i].KeyID < apiKeys[j].KeyID })
	items := make([]UserKeyView, 0, len(apiKeys))
	for _, k := range apiKeys {
		pRec := purposeByKey[k.KeyID]
		purpose := fleetstore.EffectivePurpose(pRec.Purpose)
		downstream := ""
		if purpose == fleetstore.PurposeDownstream {
			downstream = pRec.DownstreamName
		}
		items = append(items, UserKeyView{
			SiteKey:        siteRow.SiteKey,
			KeyID:          formatInt64(k.KeyID),
			Name:           k.Name,
			Prefix:         k.Prefix,
			Mask:           k.Mask,
			Status:         k.Status,
			Purpose:        purpose,
			DownstreamName: downstream,
			UpdatedAt:      formatUnixRFC3339Ptr(k.UpdatedAt),
		})
	}
	platform.WriteJSON(w, http.StatusOK, UserKeysListView{Items: items})
	return nil
}
