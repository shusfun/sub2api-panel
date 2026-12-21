package fleetapi

import (
	"net/http"
	"sort"
	"strings"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *Handler) getOverview(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionSiteRead)
	if err != nil {
		return err
	}
	period, err := h.resolvePeriod(r.URL.Query().Get("period"))
	if err != nil {
		return err
	}
	includeSelfCost := true
	switch strings.TrimSpace(strings.ToLower(r.URL.Query().Get("self_cost"))) {
	case "0", "false":
		includeSelfCost = false
	}

	ctx := r.Context()
	devices, err := h.repo.ListGateDevices(ctx, scope.siteKeys)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devByKey := h.resolveDeviceStates(ctx, devices)

	siteCounts := SiteCountsView{Total: len(scope.sites)}
	var errRateSum int64
	var errRateCount int64
	for _, s := range scope.sites {
		st := devByKey[s.SiteKey]
		if st.online {
			siteCounts.GateOnline++
		}
		health, _ := normalizeSiteHealth(s, st.online)
		if health != "ok" {
			siteCounts.Attention++
		}
		if s.LastHealthAt > 0 {
			errRateSum += s.GatewayErrorRatePPM
			errRateCount++
		}
	}
	var errorRatePct *float64
	if errRateCount > 0 {
		avgPPM := errRateSum / errRateCount
		v := float64(avgPPM) / 10000
		errorRatePct = &v
	}

	keyRows, err := h.repo.ListUsageDays(ctx, scope.siteIDs, period.startDay, period.endDay, fleetstore.DimensionKey)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	prevKeyRows, err := h.repo.ListUsageDays(ctx, scope.siteIDs, period.prevStart, period.prevEnd, fleetstore.DimensionKey)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	accDays, err := h.repo.ListUsageDays(ctx, scope.siteIDs, period.startDay, period.endDay, fleetstore.DimensionAccount)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	purposeRecords, err := h.repo.ListKeyPurposeRecords(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	purposeMap := make(map[fleetstore.KeyRef]string, len(purposeRecords))
	downstreamNames := make(map[fleetstore.KeyRef]string, len(purposeRecords))
	for _, p := range purposeRecords {
		ref := fleetstore.KeyRef{SiteID: p.SiteID, KeyID: p.KeyID}
		purposeMap[ref] = p.Purpose
		if strings.TrimSpace(p.DownstreamName) != "" {
			downstreamNames[ref] = strings.TrimSpace(p.DownstreamName)
		}
	}

	summary := fleetstore.ComputeProfit(toKeyUsageRows(keyRows), purposeMap, includeSelfCost)
	prevSummary := fleetstore.ComputeProfit(toKeyUsageRows(prevKeyRows), purposeMap, includeSelfCost)

	// Live accounts only so mismatch/unsynced counts and inflated cost stay aligned.
	accounts, err := h.repo.ListAccounts(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	accByRef := make(map[fleetstore.KeyRef]fleetstore.SiteAccountRecord, len(accounts))
	mismatchCount := 0
	unsyncedCount := 0
	for _, acc := range accounts {
		accByRef[fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: acc.AccountID}] = acc
		if isRateMismatch(acc) {
			mismatchCount++
		} else if isDefaultRateUnsynced(acc) {
			unsyncedCount++
		}
	}
	var inflatedCost int64
	for _, d := range accDays {
		acc, ok := accByRef[fleetstore.KeyRef{SiteID: d.SiteID, KeyID: d.RefID}]
		if !ok || !isRateMismatch(acc) || acc.RateMicros <= 0 {
			continue
		}
		syncedCost := computeScaledCostMicros(d.AccountCostMicros, acc.RateMicros, *acc.UpstreamRateMicros)
		inflatedCost += d.AccountCostMicros - syncedCost
	}

	// Build daily trend series for the requested period.
	dayRev := make(map[string]int64, len(period.days))
	dayCost := make(map[string]int64, len(period.days))
	for _, row := range keyRows {
		purpose := fleetstore.EffectivePurpose(purposeMap[fleetstore.KeyRef{SiteID: row.SiteID, KeyID: row.RefID}])
		if purpose == fleetstore.PurposeSelf {
			if includeSelfCost {
				dayCost[row.Day] += row.AccountCostMicros
			}
			continue
		}
		dayRev[row.Day] += row.ActualMicros
		dayCost[row.Day] += row.AccountCostMicros
	}
	trend := make([]TrendPointView, 0, len(period.days))
	for _, day := range period.days {
		trend = append(trend, TrendPointView{
			Date:          day,
			RevenueMicros: dayRev[day],
			CostMicros:    dayCost[day],
		})
	}

	// Build top payers from non-self keys; include deleted keys and users so historical usage keeps owner attribution.
	apiKeys, err := h.repo.ListAPIKeysIncludingDeleted(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	users, err := h.repo.ListUsersIncludingDeleted(ctx, scope.siteIDs)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	userByRef := make(map[fleetstore.KeyRef]fleetstore.SiteUserRecord, len(users))
	for _, u := range users {
		userByRef[fleetstore.KeyRef{SiteID: u.SiteID, KeyID: u.UserID}] = u
	}
	keyOwner := make(map[fleetstore.KeyRef]int64, len(apiKeys))
	for _, k := range apiKeys {
		keyOwner[fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.KeyID}] = k.UserID
	}

	type payerKey struct {
		kind   string
		name   string
		siteID int64
	}
	type payerAgg struct {
		actual int64
		cost   int64
		keys   map[fleetstore.KeyRef]struct{}
	}
	payersMap := make(map[payerKey]*payerAgg)
	for _, row := range keyRows {
		ref := fleetstore.KeyRef{SiteID: row.SiteID, KeyID: row.RefID}
		purpose := fleetstore.EffectivePurpose(purposeMap[ref])
		if purpose == fleetstore.PurposeSelf {
			continue
		}
		var pk payerKey
		if purpose == fleetstore.PurposeDownstream {
			name := downstreamNames[ref]
			if name == "" {
				name = "下游渠道"
			}
			pk = payerKey{kind: fleetstore.PurposeDownstream, name: name, siteID: 0}
		} else {
			uid := keyOwner[ref]
			label := "未知用户"
			if u, ok := userByRef[fleetstore.KeyRef{SiteID: row.SiteID, KeyID: uid}]; ok {
				if strings.TrimSpace(u.Email) != "" {
					label = strings.TrimSpace(u.Email)
				} else if strings.TrimSpace(u.Username) != "" {
					label = strings.TrimSpace(u.Username)
				}
				if u.Deleted {
					label += "（已删除）"
				}
			}
			pk = payerKey{kind: fleetstore.PurposeUser, name: label, siteID: row.SiteID}
		}
		agg, ok := payersMap[pk]
		if !ok {
			agg = &payerAgg{keys: make(map[fleetstore.KeyRef]struct{})}
			payersMap[pk] = agg
		}
		agg.actual += row.ActualMicros
		agg.cost += row.AccountCostMicros
		agg.keys[ref] = struct{}{}
	}
	payers := make([]PayerView, 0, len(payersMap))
	for pk, agg := range payersMap {
		var sk *string
		if pk.siteID > 0 {
			if row, ok := scope.siteByID[pk.siteID]; ok && row.SiteKey != "" {
				v := row.SiteKey
				sk = &v
			}
		}
		payers = append(payers, PayerView{
			Kind:         pk.kind,
			Name:         pk.name,
			SiteKey:      sk,
			KeyCount:     len(agg.keys),
			ActualMicros: agg.actual,
			ProfitMicros: agg.actual - agg.cost,
		})
	}
	sort.Slice(payers, func(i, j int) bool {
		if payers[i].ActualMicros != payers[j].ActualMicros {
			return payers[i].ActualMicros > payers[j].ActualMicros
		}
		if payers[i].Kind != payers[j].Kind {
			return payers[i].Kind < payers[j].Kind
		}
		return payers[i].Name < payers[j].Name
	})
	if len(payers) > 20 {
		payers = payers[:20]
	}

	var deltaPct *float64
	if len(prevKeyRows) > 0 {
		deltaPct = computeDeltaPct(summary.ProfitMicros, prevSummary.ProfitMicros)
	}

	platform.WriteJSON(w, http.StatusOK, OverviewView{
		Period: period.name,
		Revenue: RevenueView{
			UsersMicros:      summary.UsersMicros,
			DownstreamMicros: summary.DownstreamMicros,
			SelfMicros:       summary.SelfMicros,
		},
		CostMicros:         summary.CostMicros,
		SelfCostMicros:     summary.SelfCostMicros,
		ProfitMicros:       summary.ProfitMicros,
		MarginPct:          roundPct(summary.ProfitMicros, summary.RevenueMicros),
		DeltaPct:           deltaPct,
		InflatedCostMicros: inflatedCost,
		MismatchAccounts:   mismatchCount,
		UnsyncedAccounts:   unsyncedCount,
		Requests:           summary.Requests,
		ErrorRatePct:       errorRatePct,
		Sites:              siteCounts,
		Trend:              trend,
		Payers:             payers,
	})
	return nil
}

func (h *Handler) getSites(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionSiteRead)
	if err != nil {
		return err
	}
	filter := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("filter")))
	if filter == "" {
		filter = "all"
	}
	switch filter {
	case "all", "attention", "drift", "upgradable", "offline":
	default:
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	q := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("q")))

	summaries, err := h.buildSiteSummaries(r, scope)
	if err != nil {
		return err
	}
	items := make([]SiteSummaryView, 0, len(summaries))
	for _, s := range summaries {
		if q != "" {
			hay := strings.ToLower(s.Name + " " + s.Domain + " " + s.Region + " " + strings.Join(s.Tags, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		switch filter {
		case "attention":
			if s.Health == "ok" {
				continue
			}
		case "drift":
			if s.DriftCount <= 0 {
				continue
			}
		case "upgradable":
			if s.UpgradeAvailable == nil || !*s.UpgradeAvailable {
				continue
			}
		case "offline":
			if s.Gate.Online {
				continue
			}
		}
		items = append(items, s)
	}
	platform.WriteJSON(w, http.StatusOK, SitesListView{Items: items})
	return nil
}

func (h *Handler) getSiteDetail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	row, err := h.resolveSiteByKey(r.Context(), a.Operator, platform.ActionSiteRead, r.PathValue("site_key"))
	if err != nil {
		return err
	}
	view, err := h.buildSiteDetailView(r, *row)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, view)
	return nil
}

func (h *Handler) buildSiteSummaries(r *http.Request, scope siteScope) ([]SiteSummaryView, error) {
	ctx := r.Context()
	days7 := h.lastNDays(7)
	today := days7[len(days7)-1]
	latest, latestKnown := h.latestRelease()

	devices, err := h.repo.ListGateDevices(ctx, scope.siteKeys)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devByKey := h.resolveDeviceStates(ctx, devices)

	usageRows, err := h.repo.ListUsageDays(ctx, scope.siteIDs, days7[0], today, fleetstore.DimensionKey)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	purposes, err := h.repo.ListKeyPurposeRecords(ctx, scope.siteIDs)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	purposeMap := make(map[fleetstore.KeyRef]string, len(purposes))
	for _, p := range purposes {
		purposeMap[fleetstore.KeyRef{SiteID: p.SiteID, KeyID: p.KeyID}] = p.Purpose
	}

	type dayAgg struct{ rev, cost int64 }
	perSiteDay := make(map[int64]map[string]*dayAgg)
	perSiteReq := make(map[int64]int64)
	perSiteHasToday := make(map[int64]bool)
	for _, u := range usageRows {
		byDay, ok := perSiteDay[u.SiteID]
		if !ok {
			byDay = make(map[string]*dayAgg)
			perSiteDay[u.SiteID] = byDay
		}
		agg, ok := byDay[u.Day]
		if !ok {
			agg = &dayAgg{}
			byDay[u.Day] = agg
		}
		purpose := fleetstore.EffectivePurpose(purposeMap[fleetstore.KeyRef{SiteID: u.SiteID, KeyID: u.RefID}])
		if purpose != fleetstore.PurposeSelf {
			agg.rev += u.ActualMicros
		}
		agg.cost += u.AccountCostMicros
		perSiteReq[u.SiteID] += u.Requests
		if u.Day == today {
			perSiteHasToday[u.SiteID] = true
		}
	}

	out := make([]SiteSummaryView, 0, len(scope.sites))
	for _, s := range scope.sites {
		st, hasDev := devByKey[s.SiteKey]
		health, issue := normalizeSiteHealth(s, st.online)
		var lastSeen *string
		if hasDev {
			lastSeen = formatUnixRFC3339Ptr(st.lastSeenAt)
		}
		var errPct *float64
		if s.LastHealthAt > 0 {
			v := float64(s.GatewayErrorRatePPM) / 10000
			errPct = &v
		}
		var rev7d, cost7d, todaySum int64
		trend := make([]SiteTrendPointView, 0, len(days7))
		byDay := perSiteDay[s.ID]
		for _, day := range days7 {
			var rMicro, cMicro int64
			if agg := byDay[day]; agg != nil {
				rMicro = agg.rev
				cMicro = agg.cost
			}
			rev7d += rMicro
			cost7d += cMicro
			if day == today {
				todaySum = rMicro
			}
			trend = append(trend, SiteTrendPointView{RevenueMicros: rMicro, CostMicros: cMicro})
		}
		todayRev := resolveTodayRevenue(s, st.online, perSiteHasToday[s.ID], todaySum)
		tags := s.Tags
		if tags == nil {
			tags = []string{}
		}
		missingCaps := make([]string, len(st.row.MissingCapabilities))
		copy(missingCaps, st.row.MissingCapabilities)
		out = append(out, SiteSummaryView{
			SiteKey:            s.SiteKey,
			Name:               s.Name,
			Domain:             s.Domain,
			Region:             s.Region,
			Tags:               tags,
			Deploy:             s.DeployMode,
			Version:            s.Sub2APIVersion,
			VersionSource:      s.Sub2APIVersionSource,
			UpgradeAvailable:   upgradeAvailability(s.Sub2APIVersion, latest, latestKnown),
			Supported:          isVersionSupported(s.Sub2APIVersion),
			Health:             health,
			Issue:              issue,
			Gate:               SiteGateSummaryView{Online: st.online, LastSeen: lastSeen, MissingCapabilities: missingCaps},
			TodayRevenueMicros: todayRev,
			Revenue7dMicros:    rev7d,
			Profit7dMicros:     rev7d - cost7d,
			Requests7d:         perSiteReq[s.ID],
			ErrorRatePct:       errPct,
			DriftCount:         s.ConfigDriftCount,
			Trend7d:            trend,
		})
	}
	return out, nil
}

func (h *Handler) buildSiteDetailView(r *http.Request, row SiteRow) (SiteDetailView, error) {
	scope := siteScope{
		sites:    []SiteRow{row},
		siteIDs:  []int64{row.ID},
		siteByID: map[int64]SiteRow{row.ID: row},
		siteKeys: []string{row.SiteKey},
	}
	summaries, err := h.buildSiteSummaries(r, scope)
	if err != nil {
		return SiteDetailView{}, err
	}
	base := summaries[0]
	devices, err := h.repo.ListGateDevices(r.Context(), []string{row.SiteKey})
	if err != nil {
		return SiteDetailView{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devByKey := h.resolveDeviceStates(r.Context(), devices)
	gateVer := ""
	if st, ok := devByKey[row.SiteKey]; ok {
		gateVer = st.row.Version
	}
	accs, err := h.repo.ListAccounts(r.Context(), []int64{row.ID})
	if err != nil {
		return SiteDetailView{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	accSummary := make([]SiteAccountSummaryView, 0, len(accs))
	for _, acc := range accs {
		accSummary = append(accSummary, SiteAccountSummaryView{
			SiteKey:            row.SiteKey,
			AccountID:          formatInt64(acc.AccountID),
			Name:               acc.Name,
			Official:           acc.Official,
			RateMicros:         acc.RateMicros,
			UpstreamRateMicros: cloneInt64Ptr(acc.UpstreamRateMicros),
		})
	}
	return SiteDetailView{
		SiteKey:          base.SiteKey,
		Name:             base.Name,
		Domain:           base.Domain,
		Region:           base.Region,
		Tags:             base.Tags,
		Deploy:           base.Deploy,
		Version:          base.Version,
		VersionSource:    base.VersionSource,
		UpgradeAvailable: base.UpgradeAvailable,
		Supported:        base.Supported,
		Health:           base.Health,
		Issue:            base.Issue,
		Gate: SiteGateDetailView{
			Online:              base.Gate.Online,
			LastSeen:            base.Gate.LastSeen,
			Version:             gateVer,
			MissingCapabilities: base.Gate.MissingCapabilities,
			CollectorState:      row.CollectorState,
			CollectorReason:     row.CollectorReason,
			DBCursorAt:          formatUnixRFC3339Ptr(row.DBCursorAt),
			UsageCursor:         row.UsageCursor,
		},
		TodayRevenueMicros: base.TodayRevenueMicros,
		Revenue7dMicros:    base.Revenue7dMicros,
		Profit7dMicros:     base.Profit7dMicros,
		Requests7d:         base.Requests7d,
		ErrorRatePct:       base.ErrorRatePct,
		DriftCount:         base.DriftCount,
		Trend7d:            base.Trend7d,
		Drift:              []SiteDriftItemView{},
		AccountsSummary:    accSummary,
	}, nil
}

func (h *Handler) getCommand(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathFleetID(r, "id")
	if err != nil || len(id) < 8 || len(id) > 80 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if h.repo == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	cmd, err := h.repo.GetCommand(r.Context(), id)
	if err != nil {
		if err == ErrNotFound {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	siteRow, err := h.repo.GetSiteByKey(r.Context(), cmd.SiteKey)
	if err != nil {
		if err == ErrNotFound {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if !platform.Can(a.Operator, platform.ActionSiteRead, siteRow.ID) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	var errMsg *string
	if strings.TrimSpace(cmd.ErrorMessage) != "" {
		m := strings.TrimSpace(cmd.ErrorMessage)
		errMsg = &m
	} else if strings.TrimSpace(cmd.ErrorCode) != "" {
		m := strings.TrimSpace(cmd.ErrorCode)
		errMsg = &m
	}
	result := cmd.Result
	if len(result) == 0 {
		result = nil
	}
	platform.WriteJSON(w, http.StatusOK, CommandStatusView{
		ID:        cmd.CommandID,
		SiteKey:   siteRow.SiteKey,
		Kind:      cmd.Kind,
		Status:    cmd.Status,
		Result:    result,
		Error:     errMsg,
		UpdatedAt: formatUnixValue(cmd.UpdatedAt),
	})
	return nil
}

func formatUnixValue(ts int64) string {
	if s := formatUnixRFC3339Ptr(ts); s != nil {
		return *s
	}
	return ""
}

func toKeyUsageRows(rows []fleetstore.UsageDayRecord) []fleetstore.KeyUsageRow {
	out := make([]fleetstore.KeyUsageRow, len(rows))
	for i, r := range rows {
		out[i] = fleetstore.KeyUsageRow{
			SiteID:            r.SiteID,
			KeyID:             r.RefID,
			Requests:          r.Requests,
			InputTokens:       r.InputTokens,
			OutputTokens:      r.OutputTokens,
			CacheReadTokens:   r.CacheReadTokens,
			CacheWriteTokens:  r.CacheWriteTokens,
			StdMicros:         r.StdMicros,
			ActualMicros:      r.ActualMicros,
			AccountCostMicros: r.AccountCostMicros,
		}
	}
	return out
}
