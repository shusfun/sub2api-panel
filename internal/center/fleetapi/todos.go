package fleetapi

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func (h *Handler) getTodos(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	scope, err := h.resolveScope(r, a.Operator, platform.ActionSiteRead)
	if err != nil {
		return err
	}
	items, err := h.evaluateTodos(r, scope)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, TodosView{Items: items})
	return nil
}

func (h *Handler) evaluateTodos(r *http.Request, scope siteScope) ([]TodoItemView, error) {
	ctx := r.Context()
	now := h.nowFn()
	latest, latestKnown := h.latestRelease()

	devices, err := h.repo.ListGateDevices(ctx, scope.siteKeys)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	devByKey := latestDeviceBySiteKey(devices)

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
	for _, sup := range suppliers {
		supByHost[strings.ToLower(strings.TrimSpace(sup.Host))] = sup
	}

	monthPeriod, _ := h.resolvePeriod("month")
	monthAccDays, err := h.repo.ListUsageDays(ctx, scope.siteIDs, monthPeriod.startDay, monthPeriod.endDay, fleetstore.DimensionAccount)
	if err != nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	monthStdByAcc := make(map[fleetstore.KeyRef]int64)
	for _, d := range monthAccDays {
		monthStdByAcc[fleetstore.KeyRef{SiteID: d.SiteID, KeyID: d.RefID}] += d.StdMicros
	}

	var offlineSites, badSites, driftSites, upgradableSites []TodoSiteRefView
	for _, s := range scope.sites {
		ref := TodoSiteRefView{SiteKey: s.SiteKey, Name: s.Name}
		var dev *GateDeviceRow
		if d, ok := devByKey[s.SiteKey]; ok {
			cp := d
			dev = &cp
		}
		if !isGateOnline(dev, now) {
			offlineSites = append(offlineSites, ref)
		}
		if isBadHealth(s.HealthStatus) {
			badSites = append(badSites, ref)
		}
		if s.ConfigDriftCount > 0 {
			driftSites = append(driftSites, ref)
		}
		if avail := upgradeAvailability(s.Sub2APIVersion, latest, latestKnown); avail != nil && *avail {
			upgradableSites = append(upgradableSites, ref)
		}
	}

	// Rule: mismatch accounts and official effective rate deviation > 20%.
	mismatchSiteMap := make(map[int64]TodoSiteRefView)
	mismatchTotal := 0
	officialDevSiteMap := make(map[int64]TodoSiteRefView)
	officialDevTotal := 0
	accByRef := make(map[fleetstore.KeyRef]fleetstore.SiteAccountRecord, len(accounts))
	for _, acc := range accounts {
		if acc.Status == "deleted" {
			continue
		}
		ref := fleetstore.KeyRef{SiteID: acc.SiteID, KeyID: acc.AccountID}
		accByRef[ref] = acc
		siteRef := TodoSiteRefView{SiteKey: scope.siteByID[acc.SiteID].SiteKey, Name: scope.siteByID[acc.SiteID].Name}
		if isRateMismatch(acc) {
			mismatchTotal++
			mismatchSiteMap[acc.SiteID] = siteRef
		}
		if acc.Official && acc.UpstreamHost != nil {
			host := strings.ToLower(strings.TrimSpace(*acc.UpstreamHost))
			if sup, ok := supByHost[host]; ok {
				eff := effectiveOfficialRateMicros(sup.MonthlyFeeMicros, monthStdByAcc[ref])
				if isOfficialEffectiveRateDeviated(acc.RateMicros, eff) {
					officialDevTotal++
					officialDevSiteMap[acc.SiteID] = siteRef
				}
			}
		}
	}

	// Rule: groups without any available (active & schedulable) account.
	usableByGroup := make(map[fleetstore.KeyRef]int)
	for _, ag := range ags {
		acc, ok := accByRef[fleetstore.KeyRef{SiteID: ag.SiteID, KeyID: ag.AccountID}]
		if ok && acc.Schedulable && strings.EqualFold(acc.Status, "active") {
			usableByGroup[fleetstore.KeyRef{SiteID: ag.SiteID, KeyID: ag.GroupID}]++
		}
	}
	emptyGroupSiteMap := make(map[int64]TodoSiteRefView)
	emptyGroupTotal := 0
	for _, g := range groups {
		if g.Status == "deleted" || strings.EqualFold(g.Status, "disabled") {
			continue
		}
		if usableByGroup[fleetstore.KeyRef{SiteID: g.SiteID, KeyID: g.GroupID}] == 0 {
			emptyGroupTotal++
			emptyGroupSiteMap[g.SiteID] = TodoSiteRefView{SiteKey: scope.siteByID[g.SiteID].SiteKey, Name: scope.siteByID[g.SiteID].Name}
		}
	}

	items := make([]TodoItemView, 0, 8)
	if len(offlineSites) > 0 {
		items = append(items, TodoItemView{
			ID:       "gate_offline",
			Severity: "bad",
			Title:    fmt.Sprintf("%d 个站点 Gate 离线", len(offlineSites)),
			Detail:   "超过 90 秒未收到心跳，无法下发指令或实时采集",
			Sites:    offlineSites,
			Action:   TodoActionView{Label: "查看站点", Page: "sites", Params: todoParams(offlineSites, map[string]string{"filter": "offline"})},
		})
	}
	if len(badSites) > 0 {
		items = append(items, TodoItemView{
			ID:       "site_health_bad",
			Severity: "bad",
			Title:    fmt.Sprintf("%d 个站点健康异常", len(badSites)),
			Detail:   "站点报告为故障或不兼容状态，需立即排查",
			Sites:    badSites,
			Action:   TodoActionView{Label: "查看站点", Page: "sites", Params: todoParams(badSites, map[string]string{"filter": "attention"})},
		})
	}
	if emptyGroupTotal > 0 {
		sites := sortedSiteRefs(emptyGroupSiteMap)
		items = append(items, TodoItemView{
			ID:       "group_no_usable_account",
			Severity: "bad",
			Title:    fmt.Sprintf("%d 个分组没有可用账号", emptyGroupTotal),
			Detail:   "分组下缺少可调度且正常的账号，用户请求将失败",
			Sites:    sites,
			Action:   TodoActionView{Label: "查看分组", Page: "groups", Params: todoParams(sites, map[string]string{})},
		})
	}
	if mismatchTotal > 0 {
		sites := sortedSiteRefs(mismatchSiteMap)
		items = append(items, TodoItemView{
			ID:       "account_rate_mismatch",
			Severity: "warn",
			Title:    fmt.Sprintf("%d 个账号倍率与上游不一致", mismatchTotal),
			Detail:   "本地账号倍率与上游探测倍率不等，毛利统计可能失真",
			Sites:    sites,
			Action:   TodoActionView{Label: "核对账号", Page: "accounts", Params: todoParams(sites, map[string]string{"status": "warn"})},
		})
	}
	if officialDevTotal > 0 {
		sites := sortedSiteRefs(officialDevSiteMap)
		items = append(items, TodoItemView{
			ID:       "official_effective_rate_deviation",
			Severity: "warn",
			Title:    fmt.Sprintf("%d 个官号有效倍率偏差超过 20%%", officialDevTotal),
			Detail:   "按月费÷本月标准价计算的有效倍率与账号倍率差距过大",
			Sites:    sites,
			Action:   TodoActionView{Label: "查看官号", Page: "accounts", Params: todoParams(sites, map[string]string{})},
		})
	}
	// Note: balance runway <= 7d triggers once ledger wallet balances are linked to supplier hosts.
	if lowRunwaySites := h.evaluateLowRunwaySuppliers(accounts, supByHost, scope); len(lowRunwaySites) > 0 {
		items = append(items, TodoItemView{
			ID:       "supplier_low_runway",
			Severity: "warn",
			Title:    fmt.Sprintf("%d 个供应商余额可撑不超过 7 天", len(lowRunwaySites)),
			Detail:   "请及时充值或调整调度权重避免断流",
			Sites:    lowRunwaySites,
			Action:   TodoActionView{Label: "查看供应商", Page: "suppliers", Params: todoParams(lowRunwaySites, map[string]string{})},
		})
	}
	if len(driftSites) > 0 {
		items = append(items, TodoItemView{
			ID:       "config_drift",
			Severity: "warn",
			Title:    fmt.Sprintf("%d 个站点配置与模板存在偏差", len(driftSites)),
			Detail:   "站点实际配置偏离期望模板，建议核对并批量同步",
			Sites:    driftSites,
			Action:   TodoActionView{Label: "查看偏差", Page: "sites", Params: todoParams(driftSites, map[string]string{"filter": "drift"})},
		})
	}
	if len(upgradableSites) > 0 {
		items = append(items, TodoItemView{
			ID:       "upgrade_available",
			Severity: "info",
			Title:    fmt.Sprintf("%d 个站点可升级至 %s", len(upgradableSites), latest),
			Detail:   "新版本已进入兼容支持范围，可按灰度波次推进升级",
			Sites:    upgradableSites,
			Action:   TodoActionView{Label: "查看版本", Page: "sites", Params: todoParams(upgradableSites, map[string]string{"filter": "upgradable"})},
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		return severityRank(items[i].Severity) < severityRank(items[j].Severity)
	})
	return items, nil
}

// evaluateLowRunwaySuppliers checks optional supplier runway metadata.
// Supplier balance/runway ledger wiring is supplied via optional SupplierRunwayReader.
func (h *Handler) evaluateLowRunwaySuppliers(accounts []fleetstore.SiteAccountRecord, _ map[string]fleetstore.SupplierRecord, scope siteScope) []TodoSiteRefView {
	type runwayReader interface {
		SupplierRunwayDays() map[string]int
	}
	rr, ok := h.repo.(runwayReader)
	if !ok {
		return nil
	}
	runway := rr.SupplierRunwayDays()
	if len(runway) == 0 {
		return nil
	}
	impacted := make(map[int64]TodoSiteRefView)
	for _, acc := range accounts {
		if acc.Status == "deleted" || acc.UpstreamHost == nil {
			continue
		}
		host := strings.ToLower(strings.TrimSpace(*acc.UpstreamHost))
		if days, exists := runway[host]; exists && days <= 7 {
			impacted[acc.SiteID] = TodoSiteRefView{SiteKey: scope.siteByID[acc.SiteID].SiteKey, Name: scope.siteByID[acc.SiteID].Name}
		}
	}
	return sortedSiteRefs(impacted)
}

func todoParams(sites []TodoSiteRefView, base map[string]string) map[string]string {
	if len(sites) == 1 && sites[0].SiteKey != "" {
		base["site_key"] = sites[0].SiteKey
	}
	return base
}

func sortedSiteRefs(m map[int64]TodoSiteRefView) []TodoSiteRefView {
	out := make([]TodoSiteRefView, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SiteKey < out[j].SiteKey })
	return out
}

func severityRank(s string) int {
	switch s {
	case "bad":
		return 0
	case "warn":
		return 1
	default:
		return 2
	}
}
