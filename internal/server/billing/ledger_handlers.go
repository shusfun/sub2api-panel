package billing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgeralert"
	"sub2api-panel/ent/ledgerday"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/ledgersample"
	"sub2api-panel/ent/ledgerwallet"
	"sub2api-panel/ent/runtimesetting"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

// 账本接口：路由、汇总、单账号序列与设置。事件与告警接口见 ledger_alert_handlers.go。
// 响应结构只用 ledger_types.go 里定死的白名单类型。

func (h *handler) registerLedgerRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/billing/profit", false, h.ledgerProfit)
	h.s.Route(mux, "GET /api/admin/ledger/summary", false, h.ledgerSummary)
	h.s.Route(mux, "GET /api/admin/ledger/accounts/{id}", false, h.ledgerAccountSeries)
	h.s.Route(mux, "POST /api/admin/ledger/accounts/{id}/events", false, h.ledgerEventCreate)
	h.s.Route(mux, "PATCH /api/admin/ledger/accounts/{id}/events/{event}", false, h.ledgerEventUpdate)
	h.s.Route(mux, "DELETE /api/admin/ledger/accounts/{id}/events/{event}", false, h.ledgerEventVoid)
	h.s.Route(mux, "GET /api/admin/ledger/alerts", false, h.ledgerAlertList)
	h.s.Route(mux, "GET /api/admin/ledger/alerts/unread-count", false, h.ledgerAlertUnread)
	h.s.Route(mux, "POST /api/admin/ledger/alerts/read-all", false, h.ledgerAlertReadAll)
	h.s.Route(mux, "POST /api/admin/ledger/alerts/{id}/read", false, h.ledgerAlertRead)
	h.s.Route(mux, "POST /api/admin/ledger/alerts/{id}/dismiss", false, h.ledgerAlertDismiss)
	h.s.Route(mux, "GET /api/admin/ledger/settings", false, h.ledgerSettingsGet)
	h.s.Route(mux, "PUT /api/admin/ledger/settings", false, h.ledgerSettingsPut)
	h.s.Route(mux, "POST /api/admin/ledger/probe", false, h.ledgerProbe)
}

func (h *handler) ledgerDB() (*ent.Client, error) {
	if h.s == nil || h.s.Database == nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	return h.s.Database, nil
}

type ledgerCtx struct {
	db               *ent.Client
	loc              *time.Location
	now              time.Time
	settings         LedgerSettings
	centerUsage      bool
	siteID           int64
	localMultipliers map[int64]*int64 // rate_micros (1e-6) from SiteAccount
}

func (h *handler) newLedgerCtx(ctx context.Context, db *ent.Client, siteID int64) ledgerCtx {
	return ledgerCtx{
		db:          db,
		loc:         h.s.UsageZone(),
		now:         time.Now(),
		settings:    LoadLedgerSettings(ctx, db),
		centerUsage: db != nil,
		siteID:      siteID,
	}
}

func ledgerReconcilable(provider string) bool {
	return provider == "sub2api" || provider == "newapi" || provider == "oneapi"
}

func ledgerTime(unix int64, loc *time.Location) string {
	return time.Unix(unix, 0).In(loc).Format(time.RFC3339)
}

func ledgerRevenueToday(ctx context.Context, lc ledgerCtx, accountID int64) (float64, error) {
	dayStart := ledgerDayStart(lc.now, lc.loc).Unix()
	rows, err := lc.db.LedgerHour.Query().Where(ledgerhour.AccountIDEQ(accountID), ledgerhour.BucketGTE(dayStart)).All(ctx)
	if err != nil {
		return 0, err
	}
	if len(rows) > 0 {
		var sumMicros int64
		for _, r := range rows {
			sumMicros += usdToMicros(r.RevenueUsd)
		}
		return microsToUSD(sumMicros), nil
	}
	q := lc.db.UsageHour.Query().Where(usagehour.AccountIDEQ(accountID), usagehour.HourGTE(dayStart))
	if lc.siteID > 0 {
		q = q.Where(usagehour.SiteIDEQ(lc.siteID))
	}
	usageRows, err := q.All(ctx)
	if err != nil {
		return 0, err
	}
	var sumMicros int64
	for _, r := range usageRows {
		sumMicros += r.ActualMicros
	}
	return microsToUSD(sumMicros), nil
}

// ledgerCard builds an account card summary from center DB tables.
func ledgerCard(ctx context.Context, lc ledgerCtx, acct *ent.LedgerAccount, wallet *ent.LedgerWallet, open []*ent.LedgerAlert) (LedgerCardSummary, error) {
	card := LedgerCardSummary{Currency: "USD", Granularity: "day", Alerts: []LedgerAlertBadge{}}
	if lc.centerUsage {
		card.Granularity = "hour"
	}
	if wallet != nil {
		provider := wallet.Provider
		card.Provider = &provider
		card.Reconcile = lc.centerUsage && ledgerReconcilable(provider)
	}
	for _, al := range open {
		card.Alerts = append(card.Alerts, LedgerAlertBadge{Kind: al.Kind, Severity: al.Severity, Label: ledgerAlertLabel(al.Kind, al.Value)})
	}
	last, err := lc.db.LedgerSample.Query().Where(ledgersample.AccountIDEQ(acct.AccountID)).
		Order(ent.Desc(ledgersample.FieldLastSeen), ent.Desc(ledgersample.FieldID)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return card, err
	}
	if last != nil {
		at := ledgerTime(last.LastSeen, lc.loc)
		card.SampledAt = &at
		card.Stale = lc.now.Unix()-last.LastSeen > 2*ledgerHourSeconds
	}
	samples, err := lc.db.LedgerSample.Query().Where(ledgersample.AccountIDEQ(acct.AccountID), ledgersample.KindNEQ(ledgerKindFailure)).
		Order(ent.Desc(ledgersample.FieldLastSeen), ent.Desc(ledgersample.FieldID)).Limit(2).All(ctx)
	if err != nil {
		return card, err
	}
	if len(samples) > 0 {
		card.BalanceUSD = samples[0].BalanceUsd
		if len(samples) > 1 && ledgerMultiplierChanged(samples[1].Multiplier, samples[0].Multiplier) {
			card.PreviousMultiplier = samples[1].Multiplier
		}
	}
	latestMultiplier, err := lc.db.LedgerSample.Query().Where(ledgersample.AccountIDEQ(acct.AccountID), ledgersample.MultiplierNotNil(), ledgersample.KindNEQ(ledgerKindFailure)).
		Order(ent.Desc(ledgersample.FieldLastSeen), ent.Desc(ledgersample.FieldID)).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return card, err
	}
	if latestMultiplier != nil {
		card.Multiplier = latestMultiplier.Multiplier
	}
	localMicros := lc.localMultipliers[acct.AccountID]
	if lc.localMultipliers == nil && lc.db != nil {
		q := lc.db.SiteAccount.Query().Where(siteaccount.AccountIDEQ(acct.AccountID))
		if lc.siteID > 0 {
			q = q.Where(siteaccount.SiteIDEQ(lc.siteID))
		}
		sa, saErr := q.Order(ent.Desc(siteaccount.FieldUpdatedAt), ent.Desc(siteaccount.FieldID)).First(ctx)
		if saErr != nil && !ent.IsNotFound(saErr) {
			return card, saErr
		}
		if sa != nil {
			m := sa.RateMicros
			localMicros = &m
		}
	}
	if localMicros != nil {
		local := microsToUSD(*localMicros)
		card.LocalMultiplier = &local
		if card.Multiplier != nil {
			card.MultiplierMismatch = math.Abs(*card.Multiplier-local) > 1e-9
		}
	}
	today, err := ledgerTodayOf(ctx, lc.db, acct.AccountID, lc.now, lc.loc)
	if err != nil {
		return card, err
	}
	if today.expected == 0 && lc.centerUsage {
		q := lc.db.UsageHour.Query().Where(usagehour.AccountIDEQ(acct.AccountID), usagehour.HourGTE(ledgerDayStart(lc.now, lc.loc).Unix()))
		if lc.siteID > 0 {
			q = q.Where(usagehour.SiteIDEQ(lc.siteID))
		}
		if usageRows, uErr := q.All(ctx); uErr == nil && len(usageRows) > 0 {
			var expMicros int64
			for _, u := range usageRows {
				expMicros += u.AccountCostMicros
			}
			today.expected = microsToUSD(expMicros)
		}
	}
	card.ExpectedTodayUSD = today.expected
	if today.hasActual {
		actual := today.actual
		card.ActualTodayUSD = &actual
	}
	card.Estimated = !today.hasActual
	card.DeviationUSD, card.DeviationPct = ledgerDeviation(card.ActualTodayUSD, today.expected)
	if card.BalanceUSD != nil {
		hourly, err := ledgerRecentHourlySpend(ctx, lc.db, acct.AccountID, lc.now, lc.loc)
		if err != nil {
			return card, err
		}
		card.RunwayHours = ledgerRunwayHours(*card.BalanceUSD, hourly)
	}
	if lc.settings.ShowProfit {
		revenue, err := ledgerRevenueToday(ctx, lc, acct.AccountID)
		if err != nil {
			return card, err
		}
		profit, _ := ledgerProfit(revenue, card.ActualTodayUSD, today.expected)
		card.RevenueTodayUSD, card.ProfitTodayUSD = &revenue, &profit
	}
	return card, nil
}

func (h *handler) ledgerSummary(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	allSites, siteIDs, err := h.resolveOptionalSites(r, a, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	var scopedSiteID int64
	if !allSites && len(siteIDs) == 1 {
		scopedSiteID = siteIDs[0]
	}
	ctx := r.Context()
	lc := h.newLedgerCtx(ctx, db, scopedSiteID)
	accounts, err := db.LedgerAccount.Query().Where(ledgeraccount.DeletedAtIsNil()).
		Order(ent.Asc(ledgeraccount.FieldAccountID)).Limit(core.BalanceConfigLimit).All(ctx)
	if err != nil {
		return err
	}
	walletRows, err := db.LedgerWallet.Query().All(ctx)
	if err != nil {
		return err
	}
	wallets := make(map[int64]*ent.LedgerWallet, len(walletRows))
	for _, row := range walletRows {
		wallets[int64(row.ID)] = row
	}
	openRows, err := db.LedgerAlert.Query().Where(ledgeralert.StatusEQ(ledgerAlertOpen)).All(ctx)
	if err != nil {
		return err
	}
	open := map[int64][]*ent.LedgerAlert{}
	for _, row := range openRows {
		open[row.AccountID] = append(open[row.AccountID], row)
	}
	lc.localMultipliers, err = ledgerLocalMultipliers(ctx, db, scopedSiteID, accounts)
	if err != nil {
		return err
	}
	view := LedgerSummaryView{ShowProfit: lc.settings.ShowProfit, Accounts: make([]LedgerAccountCard, 0, len(accounts))}
	var balMicros, costMicros, revMicros, profitMicros int64
	for _, acct := range accounts {
		card, err := ledgerCard(ctx, lc, acct, wallets[acct.WalletID], open[acct.AccountID])
		if err != nil {
			return err
		}
		view.Accounts = append(view.Accounts, LedgerAccountCard{AccountID: acct.AccountID, LedgerCardSummary: card})
		if card.BalanceUSD != nil {
			balMicros += usdToMicros(*card.BalanceUSD)
		}
		if card.ActualTodayUSD != nil {
			costMicros += usdToMicros(*card.ActualTodayUSD)
		} else {
			costMicros += usdToMicros(card.ExpectedTodayUSD)
		}
		if card.RevenueTodayUSD != nil && card.ProfitTodayUSD != nil {
			revMicros += usdToMicros(*card.RevenueTodayUSD)
			profitMicros += usdToMicros(*card.ProfitTodayUSD)
		}
		for _, al := range card.Alerts {
			if al.Severity == "warn" || al.Severity == "bad" {
				view.Totals.AttentionAccounts++
				break
			}
		}
	}
	view.Totals.BalanceUSD = microsToUSD(balMicros)
	view.Totals.UpstreamCostTodayUSD = microsToUSD(costMicros)
	if lc.settings.ShowProfit {
		rev := microsToUSD(revMicros)
		prof := microsToUSD(profitMicros)
		view.Totals.RevenueTodayUSD, view.Totals.ProfitTodayUSD = &rev, &prof
	}
	return platform.Send(w, http.StatusOK, view, nil)
}

func parseLedgerTime(raw string, loc *time.Location) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func (h *handler) ledgerAccountOf(ctx context.Context, db *ent.Client, id int64) (*ent.LedgerAccount, error) {
	acct, err := db.LedgerAccount.Query().Where(ledgeraccount.AccountIDEQ(id)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, platform.Fail(http.StatusNotFound, "not_found")
	}
	return acct, err
}

func (h *handler) ledgerAccountSeries(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	allSites, siteIDs, err := h.resolveOptionalSites(r, a, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	var scopedSiteID int64
	if !allSites && len(siteIDs) == 1 {
		scopedSiteID = siteIDs[0]
	}
	ctx := r.Context()
	lc := h.newLedgerCtx(ctx, db, scopedSiteID)
	acct, err := db.LedgerAccount.Query().Where(ledgeraccount.AccountIDEQ(id)).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	tracked := acct != nil
	if !tracked {
		acct = &ent.LedgerAccount{AccountID: id}
	}
	lc.localMultipliers, err = ledgerLocalMultipliers(ctx, db, scopedSiteID, []*ent.LedgerAccount{acct})
	if err != nil {
		return err
	}
	q := r.URL.Query()
	gran := q.Get("granularity")
	if gran == "" {
		gran = "hour"
	}
	if gran != "hour" && gran != "day" {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	end, span := lc.now, 24*time.Hour
	maxSpan := 7 * 24 * time.Hour
	if gran == "day" {
		span, maxSpan = 30*24*time.Hour, 366*24*time.Hour
	}
	if raw := q.Get("end"); raw != "" {
		t, ok := parseLedgerTime(raw, lc.loc)
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		end = t
		if len(raw) == 10 {
			end = t.AddDate(0, 0, 1).Add(-time.Second)
		}
	}
	start := end.Add(-span)
	if raw := q.Get("start"); raw != "" {
		t, ok := parseLedgerTime(raw, lc.loc)
		if !ok {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		start = t
	}
	if end.Before(start) || end.Sub(start) > maxSpan {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	wallet, err := db.LedgerWallet.Query().Where(ledgerwallet.IDEQ(int(acct.WalletID))).Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	open, err := db.LedgerAlert.Query().Where(ledgeralert.AccountIDEQ(id), ledgeralert.StatusEQ(ledgerAlertOpen)).All(ctx)
	if err != nil {
		return err
	}
	summary, err := ledgerCard(ctx, lc, acct, wallet, open)
	if err != nil {
		return err
	}
	view := LedgerAccountSeriesView{AccountID: id, Tracked: tracked, Granularity: gran, ShowProfit: lc.settings.ShowProfit, Summary: summary, Points: []LedgerPointView{}, Events: []LedgerEventView{}}
	point := func(bucket, requests int64, revenue, expBal, expSub float64, actual *float64, source string) LedgerPointView {
		p := LedgerPointView{Bucket: ledgerTime(bucket, lc.loc), Requests: requests, ExpectedBalanceCostUSD: expBal, ExpectedSubscriptionCostUSD: expSub, ActualCostUSD: actual}
		if lc.settings.ShowProfit {
			p.RevenueUSD = &revenue
		}
		if source != "" {
			p.ActualSource = &source
		}
		return p
	}
	if gran == "hour" {
		rows, err := db.LedgerHour.Query().Where(ledgerhour.AccountIDEQ(id), ledgerhour.BucketGTE(ledgerHourStart(start, lc.loc)), ledgerhour.BucketLTE(end.Unix())).
			Order(ent.Asc(ledgerhour.FieldBucket)).All(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			view.Points = append(view.Points, point(row.Bucket, row.Requests, row.RevenueUsd, row.ExpectedBalanceCostUsd, row.ExpectedSubscriptionCostUsd, row.ActualCostUsd, row.ActualSource))
		}
		if len(view.Points) == 0 {
			view.Points = ledgerPointsFromUsageHour(ctx, db, siteIDs, allSites, id, ledgerHourStart(start, lc.loc), end.Unix(), lc.loc, lc.settings.ShowProfit)
		}
	} else {
		rows, err := db.LedgerDay.Query().Where(ledgerday.AccountIDEQ(id), ledgerday.BucketGTE(ledgerDayStart(start, lc.loc).Unix()), ledgerday.BucketLTE(end.Unix())).
			Order(ent.Asc(ledgerday.FieldBucket)).All(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			view.Points = append(view.Points, point(row.Bucket, row.Requests, row.RevenueUsd, row.ExpectedBalanceCostUsd, row.ExpectedSubscriptionCostUsd, row.ActualCostUsd, row.ActualSource))
		}
		if len(view.Points) == 0 {
			view.Points = ledgerPointsFromUsageDay(ctx, db, siteIDs, allSites, id, ledgerDayStart(start, lc.loc), ledgerDayStart(end, lc.loc), lc.loc, lc.settings.ShowProfit)
		}
	}
	if tracked {
		events, err := ledgerEventViews(ctx, db, acct.WalletID, lc.loc)
		if err != nil {
			return err
		}
		view.Events = events
	}
	view.Connection = LedgerConnectionView{}
	if _, config, err := h.s.FindBalanceConfig(ctx, id); err == nil {
		if config.Provider != "" {
			provider := config.Provider
			view.Connection.Provider = &provider
		}
		view.Connection.BaseURL = config.BaseURL
		view.Connection.APIKeyConfigured = config.Key != ""
		view.Connection.AccessTokenConfigured = config.AccessToken != ""
		view.Connection.APIKeyFromAccount = false
	}
	return platform.Send(w, http.StatusOK, view, nil)
}

func ledgerPointsFromUsageHour(ctx context.Context, db *ent.Client, siteIDs []int64, allSites bool, accountID, startUnix, endUnix int64, loc *time.Location, showProfit bool) []LedgerPointView {
	q := db.UsageHour.Query().Where(
		usagehour.AccountIDEQ(accountID),
		usagehour.HourGTE(startUnix),
		usagehour.HourLTE(endUnix),
	)
	if !allSites {
		if len(siteIDs) == 0 {
			return []LedgerPointView{}
		}
		q = q.Where(usagehour.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil || len(rows) == 0 {
		return []LedgerPointView{}
	}
	type bucketAgg struct {
		reqs      int64
		revMicros int64
		expMicros int64
	}
	buckets := make(map[int64]*bucketAgg)
	for _, r := range rows {
		b := ledgerHourStart(time.Unix(r.Hour, 0), loc)
		agg := buckets[b]
		if agg == nil {
			agg = &bucketAgg{}
			buckets[b] = agg
		}
		agg.reqs += r.Requests
		agg.revMicros += r.ActualMicros
		agg.expMicros += r.AccountCostMicros
	}
	keys := make([]int64, 0, len(buckets))
	for b := range buckets {
		keys = append(keys, b)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	out := make([]LedgerPointView, 0, len(keys))
	for _, b := range keys {
		agg := buckets[b]
		p := LedgerPointView{
			Bucket:                 ledgerTime(b, loc),
			Requests:               agg.reqs,
			ExpectedBalanceCostUSD: microsToUSD(agg.expMicros),
		}
		if showProfit {
			rev := microsToUSD(agg.revMicros)
			p.RevenueUSD = &rev
		}
		out = append(out, p)
	}
	return out
}

func ledgerPointsFromUsageDay(ctx context.Context, db *ent.Client, siteIDs []int64, allSites bool, accountID int64, startDay, endDay time.Time, loc *time.Location, showProfit bool) []LedgerPointView {
	q := db.UsageDay.Query().Where(
		usageday.DimensionEQ(usageday.DimensionAccount),
		usageday.RefIDEQ(accountID),
		usageday.DayGTE(startDay.Format("2006-01-02")),
		usageday.DayLTE(endDay.Format("2006-01-02")),
	)
	if !allSites {
		if len(siteIDs) == 0 {
			return []LedgerPointView{}
		}
		q = q.Where(usageday.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil || len(rows) == 0 {
		return []LedgerPointView{}
	}
	type dayAgg struct {
		reqs      int64
		revMicros int64
		expMicros int64
	}
	days := make(map[string]*dayAgg)
	for _, r := range rows {
		agg := days[r.Day]
		if agg == nil {
			agg = &dayAgg{}
			days[r.Day] = agg
		}
		agg.reqs += r.Requests
		agg.revMicros += r.ActualMicros
		agg.expMicros += r.AccountCostMicros
	}
	keys := make([]string, 0, len(days))
	for d := range days {
		keys = append(keys, d)
	}
	sort.Strings(keys)
	out := make([]LedgerPointView, 0, len(keys))
	for _, d := range keys {
		t, err := time.ParseInLocation("2006-01-02", d, loc)
		if err != nil {
			continue
		}
		agg := days[d]
		p := LedgerPointView{
			Bucket:                 ledgerTime(t.Unix(), loc),
			Requests:               agg.reqs,
			ExpectedBalanceCostUSD: microsToUSD(agg.expMicros),
		}
		if showProfit {
			rev := microsToUSD(agg.revMicros)
			p.RevenueUSD = &rev
		}
		out = append(out, p)
	}
	return out
}

func validLedgerSettings(s LedgerSettings) bool {
	return s.DeviationPct >= 0 && s.DeviationPct <= 1000 &&
		s.DeviationMinUSD >= 0 && s.DeviationMinUSD <= 1_000_000 &&
		s.RunwayHours >= 0 && s.RunwayHours <= 8760 &&
		s.FailureThreshold >= 1 && s.FailureThreshold <= 100 &&
		s.HourRetentionDays >= 7 && s.HourRetentionDays <= 3650 &&
		s.SampleRetentionDays >= 1 && s.SampleRetentionDays <= 365 && validExcludedSelfUserIDs(s.ExcludedSelfUserIDs)
}

func (h *handler) ledgerSettingsGet(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if !platform.CanAny(a.Operator, platform.ActionPoolRead) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	return platform.Send(w, http.StatusOK, LoadLedgerSettings(r.Context(), db), nil)
}

func (h *handler) ledgerSettingsPut(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if err := platform.CheckAccess(a.Operator, platform.ActionSystemSettings, 0); err != nil {
		return err
	}
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[LedgerSettings](r)
	if err != nil {
		return err
	}
	if !validLedgerSettings(input) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	input.ExcludedSelfUserIDs = uniqueLedgerUserIDs(input.ExcludedSelfUserIDs)
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	ctx, now := r.Context(), time.Now().Unix()
	row, err := db.RuntimeSetting.Query().Where(runtimesetting.KeyEQ(LedgerSettingsKey)).Only(ctx)
	switch {
	case ent.IsNotFound(err):
		err = db.RuntimeSetting.Create().SetKey(LedgerSettingsKey).SetValue(string(raw)).SetUpdated(now).Exec(ctx)
		if ent.IsConstraintError(err) {
			return platform.Fail(http.StatusConflict, "invalid_input")
		}
	case err == nil:
		err = row.Update().SetValue(string(raw)).SetUpdated(now).Exec(ctx)
	}
	h.auditWrite(r, a, "ledger.settings_update", 0, "runtime_setting", LedgerSettingsKey, err)
	return platform.Send(w, http.StatusOK, input, err)
}
