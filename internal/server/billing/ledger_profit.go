package billing

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/keypurpose"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const centerProfitUnavailableReason = "中心库暂无该时段用量汇总数据"

type LedgerProfitSummary struct {
	Degraded            bool                     `json:"degraded"`
	DegradedReason      string                   `json:"degraded_reason"`
	Start               string                   `json:"start"`
	End                 string                   `json:"end"`
	ExcludeSelf         bool                     `json:"exclude_self"`
	ExcludedUserIDs     []int64                  `json:"excluded_user_ids"`
	ExternalRevenueUSD  float64                  `json:"external_revenue_usd"`
	ExternalStdCostUSD  float64                  `json:"external_std_cost_usd"`
	UpstreamCostUSD     float64                  `json:"upstream_cost_usd"`
	UpstreamCostSource  string                   `json:"upstream_cost_source"`
	NetProfitUSD        float64                  `json:"net_profit_usd"`
	ProfitMarginPct     *float64                 `json:"profit_margin_pct"`
	SelfRevenueUSD      float64                  `json:"self_revenue_usd"`
	SelfUpstreamCostUSD float64                  `json:"self_upstream_cost_usd"`
	RedeemTopupUSD      float64                  `json:"redeem_topup_usd"`
	ByAccount           []LedgerProfitAccountRow `json:"by_account"`
	ByUser              []LedgerProfitUserRow    `json:"by_user"`
}

type LedgerProfitAccountRow struct {
	AccountID           int64    `json:"account_id"`
	AccountName         string   `json:"account_name"`
	Platform            string   `json:"platform"`
	EffectiveMultiplier *float64 `json:"effective_multiplier"`
	Requests            int64    `json:"requests"`
	StdCostUSD          float64  `json:"std_cost_usd"`
	ExternalRevenueUSD  float64  `json:"external_revenue_usd"`
	UpstreamCostUSD     float64  `json:"upstream_cost_usd"`
	NetProfitUSD        float64  `json:"net_profit_usd"`
	BalanceUSD          *float64 `json:"balance_usd"`
	RunwayHours         *float64 `json:"runway_hours"`
}

type LedgerProfitUserRow struct {
	UserID          int64   `json:"user_id"`
	UserEmail       string  `json:"user_email"`
	IsSelf          bool    `json:"is_self"`
	Requests        int64   `json:"requests"`
	RevenueUSD      float64 `json:"revenue_usd"`
	StdCostUSD      float64 `json:"std_cost_usd"`
	UpstreamCostUSD float64 `json:"upstream_cost_usd"`
	NetProfitUSD    float64 `json:"net_profit_usd"`
}

type ledgerProfitUserTotals struct {
	requests int64
	revenue  float64
	stdCost  float64
	upstream float64
}

type ledgerProfitScopeAmounts struct {
	externalRevenue  float64
	externalStdCost  float64
	externalUpstream float64
	selfRevenue      float64
	selfUpstream     float64
}

func ledgerProfitScope(userTotals map[int64]*ledgerProfitUserTotals, excludedIDs []int64, excludeSelf bool) ledgerProfitScopeAmounts {
	var amounts ledgerProfitScopeAmounts
	for userID, totals := range userTotals {
		self := isLedgerSelfUser(userID, excludedIDs)
		if self {
			amounts.selfRevenue += totals.revenue
			amounts.selfUpstream += totals.upstream
		}
		if !excludeSelf || !self {
			amounts.externalRevenue += totals.revenue
			amounts.externalStdCost += totals.stdCost
			amounts.externalUpstream += totals.upstream
		}
	}
	return amounts
}

func validExcludedSelfUserIDs(ids []int64) bool {
	if len(ids) > 200 {
		return false
	}
	for _, id := range ids {
		if id < 1 {
			return false
		}
	}
	return true
}

func uniqueLedgerUserIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func parseLedgerUserIDs(values []string) ([]int64, bool) {
	var ids []int64
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			id, err := strconv.ParseInt(part, 10, 64)
			if err != nil || id < 1 {
				return nil, false
			}
			ids = append(ids, id)
		}
	}
	ids = uniqueLedgerUserIDs(ids)
	return ids, len(ids) <= 200
}

func parseLedgerProfitDate(raw string, fallback time.Time, loc *time.Location) (time.Time, bool) {
	if raw == "" {
		return fallback, true
	}
	day, err := time.ParseInLocation("2006-01-02", raw, loc)
	if err != nil || day.Format("2006-01-02") != raw {
		return time.Time{}, false
	}
	return day, true
}

func (h *handler) ledgerProfit(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	allSites, siteIDs, err := h.resolveOptionalSites(r, a, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	loc := h.s.UsageZone()
	today := ledgerDayStart(time.Now(), loc)
	q := r.URL.Query()
	end, ok := parseLedgerProfitDate(q.Get("end"), today, loc)
	if !ok {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	startDefault := end.AddDate(0, 0, -6)
	start, ok := parseLedgerProfitDate(q.Get("start"), startDefault, loc)
	if !ok || start.After(end) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	startUTC := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	endUTC := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	if int(endUTC.Sub(startUTC).Hours()/24)+1 > 90 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	excludeSelf := true
	if raw := q.Get("exclude_self"); raw != "" {
		parsed, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		excludeSelf = parsed
	}
	settings := LoadLedgerSettings(r.Context(), db)
	excludedIDs := uniqueLedgerUserIDs(settings.ExcludedSelfUserIDs)
	if values, exists := q["exclude_user_ids"]; exists {
		excludedIDs, ok = parseLedgerUserIDs(values)
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if !validExcludedSelfUserIDs(excludedIDs) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}

	endExclusive := end.AddDate(0, 0, 1)
	view := LedgerProfitSummary{
		Start:              start.Format("2006-01-02"),
		End:                end.Format("2006-01-02"),
		ExcludeSelf:        excludeSelf,
		ExcludedUserIDs:    excludedIDs,
		UpstreamCostSource: "center_usage",
		ByAccount:          []LedgerProfitAccountRow{},
		ByUser:             []LedgerProfitUserRow{},
	}

	ctx := r.Context()
	hasCenterData, err := h.computeCenterProfit(ctx, db, allSites, siteIDs, start, endExclusive, loc, excludeSelf, excludedIDs, &view)
	if err != nil {
		return err
	}
	if !hasCenterData {
		view.Degraded = true
		view.DegradedReason = centerProfitUnavailableReason
		view.UpstreamCostSource = "unavailable"
		view.ExcludeSelf = false
		if err := h.ledgerProfitFallback(ctx, db, view.Start, endExclusive, loc, &view); err != nil {
			return err
		}
		if len(view.ByAccount) > 0 {
			view.Degraded = false
			view.DegradedReason = ""
		} else {
			view.UpstreamCostSource = "unavailable"
		}
	}
	if view.ExternalRevenueUSD > 0 {
		margin := view.NetProfitUSD / view.ExternalRevenueUSD * 100
		view.ProfitMarginPct = &margin
	}
	return platform.Send(w, http.StatusOK, view, nil)
}

type centerKeyUsageMicros struct {
	siteID            int64
	keyID             int64
	requests          int64
	stdMicros         int64
	actualMicros      int64
	accountCostMicros int64
}

type centerAcctUsageMicros struct {
	accountID         int64
	requests          int64
	stdMicros         int64
	actualMicros      int64
	accountCostMicros int64
}

// computeCenterProfit aggregates revenue, cost, and profit exclusively in int64
// micro-units from center DB UsageKeyHour/UsageHour (falling back to UsageDay).
func (h *handler) computeCenterProfit(
	ctx context.Context,
	db *ent.Client,
	allSites bool,
	siteIDs []int64,
	start, endExclusive time.Time,
	loc *time.Location,
	excludeSelf bool,
	excludedIDs []int64,
	view *LedgerProfitSummary,
) (bool, error) {
	startHour := start.Unix()
	endHour := endExclusive.Unix()
	startDay := start.Format("2006-01-02")
	endDay := endExclusive.AddDate(0, 0, -1).Format("2006-01-02")

	var keyRows []centerKeyUsageMicros
	var acctRows []centerAcctUsageMicros

	// Query hourly buckets first; fall back to daily rollups when outside hour retention or empty.
	khQ := db.UsageKeyHour.Query().Where(usagekeyhour.HourGTE(startHour), usagekeyhour.HourLT(endHour))
	uhQ := db.UsageHour.Query().Where(usagehour.HourGTE(startHour), usagehour.HourLT(endHour))
	if !allSites {
		if len(siteIDs) == 0 {
			return false, nil
		}
		khQ = khQ.Where(usagekeyhour.SiteIDIn(siteIDs...))
		uhQ = uhQ.Where(usagehour.SiteIDIn(siteIDs...))
	}
	khEntities, err := khQ.All(ctx)
	if err != nil {
		return false, err
	}
	uhEntities, err := uhQ.All(ctx)
	if err != nil {
		return false, err
	}

	if len(khEntities) > 0 || len(uhEntities) > 0 {
		for _, r := range khEntities {
			keyRows = append(keyRows, centerKeyUsageMicros{
				siteID:            r.SiteID,
				keyID:             r.KeyID,
				requests:          r.Requests,
				stdMicros:         r.StdMicros,
				actualMicros:      r.ActualMicros,
				accountCostMicros: r.AccountCostMicros,
			})
		}
		for _, r := range uhEntities {
			acctRows = append(acctRows, centerAcctUsageMicros{
				accountID:         r.AccountID,
				requests:          r.Requests,
				stdMicros:         r.StdMicros,
				actualMicros:      r.ActualMicros,
				accountCostMicros: r.AccountCostMicros,
			})
		}
	} else {
		dkQ := db.UsageDay.Query().Where(
			usageday.DimensionEQ(usageday.DimensionKey),
			usageday.DayGTE(startDay),
			usageday.DayLTE(endDay),
		)
		daQ := db.UsageDay.Query().Where(
			usageday.DimensionEQ(usageday.DimensionAccount),
			usageday.DayGTE(startDay),
			usageday.DayLTE(endDay),
		)
		if !allSites {
			dkQ = dkQ.Where(usageday.SiteIDIn(siteIDs...))
			daQ = daQ.Where(usageday.SiteIDIn(siteIDs...))
		}
		dkEntities, err := dkQ.All(ctx)
		if err != nil {
			return false, err
		}
		daEntities, err := daQ.All(ctx)
		if err != nil {
			return false, err
		}
		if len(dkEntities) == 0 && len(daEntities) == 0 {
			return false, nil
		}
		for _, r := range dkEntities {
			keyRows = append(keyRows, centerKeyUsageMicros{
				siteID:            r.SiteID,
				keyID:             r.RefID,
				requests:          r.Requests,
				stdMicros:         r.StdMicros,
				actualMicros:      r.ActualMicros,
				accountCostMicros: r.AccountCostMicros,
			})
		}
		for _, r := range daEntities {
			acctRows = append(acctRows, centerAcctUsageMicros{
				accountID:         r.RefID,
				requests:          r.Requests,
				stdMicros:         r.StdMicros,
				actualMicros:      r.ActualMicros,
				accountCostMicros: r.AccountCostMicros,
			})
		}
	}

	// Load KeyPurpose attributions.
	kpQ := db.KeyPurpose.Query()
	if !allSites {
		kpQ = kpQ.Where(keypurpose.SiteIDIn(siteIDs...))
	}
	kpEntities, err := kpQ.All(ctx)
	if err != nil {
		return false, err
	}
	purposes := make(map[fleetstore.KeyRef]string, len(kpEntities))
	for _, p := range kpEntities {
		purposes[fleetstore.KeyRef{SiteID: p.SiteID, KeyID: p.KeyID}] = string(p.Purpose)
	}

	// Load SiteAPIKey -> userID and SiteUser -> email mappings.
	keyToUser := make(map[fleetstore.KeyRef]int64)
	userEmail := make(map[int64]string)
	if len(keyRows) > 0 {
		akQ := db.SiteAPIKey.Query()
		suQ := db.SiteUser.Query()
		if !allSites {
			akQ = akQ.Where(siteapikey.SiteIDIn(siteIDs...))
			suQ = suQ.Where(siteuser.SiteIDIn(siteIDs...))
		}
		if akRows, err := akQ.All(ctx); err == nil {
			for _, ak := range akRows {
				keyToUser[fleetstore.KeyRef{SiteID: ak.SiteID, KeyID: ak.KeyID}] = ak.UserID
			}
		}
		if suRows, err := suQ.All(ctx); err == nil {
			for _, su := range suRows {
				if su.Email != "" {
					userEmail[su.UserID] = su.Email
				} else if su.Username != "" && userEmail[su.UserID] == "" {
					userEmail[su.UserID] = su.Username
				}
			}
		}
	}

	// Aggregate by user (or key owner) and compute totals in int64 micro-units.
	type userAgg struct {
		requests   int64
		revMicros  int64
		stdMicros  int64
		costMicros int64
		isSelf     bool
	}
	byUser := make(map[int64]*userAgg)
	var extRevMicros, extStdMicros, extCostMicros int64
	var selfRevMicros, selfCostMicros int64

	for _, kr := range keyRows {
		ref := fleetstore.KeyRef{SiteID: kr.siteID, KeyID: kr.keyID}
		purpose := purposes[ref]
		if purpose == "" {
			purpose = fleetstore.PurposeUser
		}
		uid := keyToUser[ref]
		isSelf := purpose == fleetstore.PurposeSelf || (uid > 0 && isLedgerSelfUser(uid, excludedIDs))

		agg := byUser[uid]
		if agg == nil {
			agg = &userAgg{isSelf: isSelf}
			byUser[uid] = agg
		} else if isSelf {
			agg.isSelf = true
		}
		agg.requests += kr.requests
		agg.revMicros += kr.actualMicros
		agg.stdMicros += kr.stdMicros
		agg.costMicros += kr.accountCostMicros

		if isSelf {
			selfRevMicros += kr.actualMicros
			selfCostMicros += kr.accountCostMicros
			if !excludeSelf {
				extStdMicros += kr.stdMicros
				extCostMicros += kr.accountCostMicros
			}
		} else {
			extRevMicros += kr.actualMicros
			extStdMicros += kr.stdMicros
			extCostMicros += kr.accountCostMicros
		}
	}

	// Aggregate by account in int64 micro-units.
	type acctAgg struct {
		requests   int64
		revMicros  int64
		stdMicros  int64
		costMicros int64
	}
	byAcct := make(map[int64]*acctAgg)
	for _, ar := range acctRows {
		agg := byAcct[ar.accountID]
		if agg == nil {
			agg = &acctAgg{}
			byAcct[ar.accountID] = agg
		}
		agg.requests += ar.requests
		agg.revMicros += ar.actualMicros
		agg.stdMicros += ar.stdMicros
		agg.costMicros += ar.accountCostMicros
	}

	// If key rows were absent, fall back to account-level totals so summary is never blank.
	if len(keyRows) == 0 && len(byAcct) > 0 {
		for _, agg := range byAcct {
			extRevMicros += agg.revMicros
			extStdMicros += agg.stdMicros
			extCostMicros += agg.costMicros
		}
	}

	// Enrich account metadata from SiteAccount snapshots.
	acctMeta := make(map[int64]*ent.SiteAccount)
	if len(byAcct) > 0 {
		saQ := db.SiteAccount.Query()
		if !allSites {
			saQ = saQ.Where(siteaccount.SiteIDIn(siteIDs...))
		}
		if saRows, err := saQ.Order(ent.Desc(siteaccount.FieldUpdatedAt)).All(ctx); err == nil {
			for _, sa := range saRows {
				if _, ok := acctMeta[sa.AccountID]; !ok {
					acctMeta[sa.AccountID] = sa
				}
			}
		}
	}

	view.ExternalRevenueUSD = microsToUSD(extRevMicros)
	view.ExternalStdCostUSD = microsToUSD(extStdMicros)
	view.UpstreamCostUSD = microsToUSD(extCostMicros)
	view.NetProfitUSD = microsToUSD(extRevMicros - extCostMicros)
	view.SelfRevenueUSD = microsToUSD(selfRevMicros)
	view.SelfUpstreamCostUSD = microsToUSD(selfCostMicros)
	view.UpstreamCostSource = "estimated"

	view.ByAccount = make([]LedgerProfitAccountRow, 0, len(byAcct))
	for aid, agg := range byAcct {
		row := LedgerProfitAccountRow{
			AccountID:          aid,
			AccountName:        "上游账号 " + strconv.FormatInt(aid, 10),
			Requests:           agg.requests,
			StdCostUSD:         microsToUSD(agg.stdMicros),
			ExternalRevenueUSD: microsToUSD(agg.revMicros),
			UpstreamCostUSD:    microsToUSD(agg.costMicros),
			NetProfitUSD:       microsToUSD(agg.revMicros - agg.costMicros),
		}
		if sa := acctMeta[aid]; sa != nil {
			if sa.Name != "" {
				row.AccountName = sa.Name
			}
			row.Platform = sa.Platform
			mult := microsToUSD(sa.RateMicros)
			row.EffectiveMultiplier = &mult
		}
		view.ByAccount = append(view.ByAccount, row)
	}
	if err := h.ledgerProfitAccountDetails(ctx, db, loc, view); err != nil {
		return false, err
	}

	view.ByUser = make([]LedgerProfitUserRow, 0, len(byUser))
	for uid, agg := range byUser {
		rev := agg.revMicros
		if agg.isSelf {
			rev = 0
		}
		view.ByUser = append(view.ByUser, LedgerProfitUserRow{
			UserID:          uid,
			UserEmail:       userEmail[uid],
			IsSelf:          agg.isSelf,
			Requests:        agg.requests,
			RevenueUSD:      microsToUSD(rev),
			StdCostUSD:      microsToUSD(agg.stdMicros),
			UpstreamCostUSD: microsToUSD(agg.costMicros),
			NetProfitUSD:    microsToUSD(rev - agg.costMicros),
		})
	}
	sort.Slice(view.ByUser, func(i, j int) bool {
		if view.ByUser[i].UpstreamCostUSD != view.ByUser[j].UpstreamCostUSD {
			return view.ByUser[i].UpstreamCostUSD > view.ByUser[j].UpstreamCostUSD
		}
		return view.ByUser[i].UserID < view.ByUser[j].UserID
	})

	if err := h.ledgerProfitTopups(ctx, db, startHour, endHour, view); err != nil {
		return false, err
	}
	return true, nil
}

func isLedgerSelfUser(userID int64, excludedIDs []int64) bool {
	for _, excludedID := range excludedIDs {
		if userID == excludedID {
			return true
		}
	}
	return false
}
