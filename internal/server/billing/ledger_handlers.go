package billing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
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
		if samples[0].BalanceUsd != nil {
			bm := usdToMicros(*samples[0].BalanceUsd)
			card.BalanceMicros = &bm
		}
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
		// catalog:history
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
	card.ExpectedTodayMicros = usdToMicros(today.expected)
	var actualPtr *float64
	if today.hasActual {
		actual := usdToMicros(today.actual)
		card.ActualTodayMicros = &actual
		actualPtr = &today.actual
	}
	card.Estimated = !today.hasActual
	devUSD, devPct := ledgerDeviation(actualPtr, today.expected)
	if devUSD != nil {
		dm := usdToMicros(*devUSD)
		card.DeviationMicros = &dm
	}
	card.DeviationPct = devPct
	if card.BalanceMicros != nil {
		hourly, err := ledgerRecentHourlySpend(ctx, lc.db, acct.AccountID, lc.now, lc.loc)
		if err != nil {
			return card, err
		}
		card.RunwayHours = ledgerRunwayHours(microsToUSD(*card.BalanceMicros), hourly)
	}
	if lc.settings.ShowProfit {
		revenue, err := ledgerRevenueToday(ctx, lc, acct.AccountID)
		if err != nil {
			return card, err
		}
		profit, _ := ledgerProfit(revenue, actualPtr, today.expected)
		revM, profM := usdToMicros(revenue), usdToMicros(profit)
		card.RevenueTodayMicros, card.ProfitTodayMicros = &revM, &profM
	}
	return card, nil
}

// ledgerSummary returns ledger account cards and totals.
// When ?site_key is provided, only ledger accounts mapped to that site's SiteAccount
// snapshots are included; legacy ?site/?site_id are rejected with 400 by ResolveSiteID.
// When ?site_key is omitted (matching the frontend's "全部站点" global scope), totals
// are aggregated across all sites authorized for the operator.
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
	emptyView := func() LedgerSummaryView {
		return LedgerSummaryView{ShowProfit: lc.settings.ShowProfit, Accounts: []LedgerAccountCard{}}
	}
	q := db.LedgerAccount.Query().Where(ledgeraccount.DeletedAtIsNil())
	if !allSites {
		if len(siteIDs) == 0 {
			return platform.Send(w, http.StatusOK, emptyView(), nil)
		}
		// catalog:history
		saRows, err := db.SiteAccount.Query().
			Where(siteaccount.SiteIDIn(siteIDs...)).
			Select(siteaccount.FieldAccountID).
			All(ctx)
		if err != nil {
			return err
		}
		if len(saRows) == 0 {
			return platform.Send(w, http.StatusOK, emptyView(), nil)
		}
		accIDs := make([]int64, 0, len(saRows))
		seen := make(map[int64]struct{}, len(saRows))
		for _, sa := range saRows {
			if _, ok := seen[sa.AccountID]; !ok {
				seen[sa.AccountID] = struct{}{}
				accIDs = append(accIDs, sa.AccountID)
			}
		}
		q = q.Where(ledgeraccount.AccountIDIn(accIDs...))
	}
	accounts, err := q.Order(ent.Asc(ledgeraccount.FieldAccountID)).Limit(core.BalanceConfigLimit).All(ctx)
	if err != nil {
		return err
	}
	if len(accounts) == 0 {
		return platform.Send(w, http.StatusOK, emptyView(), nil)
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
		if card.BalanceMicros != nil {
			balMicros += *card.BalanceMicros
		}
		if card.ActualTodayMicros != nil {
			costMicros += *card.ActualTodayMicros
		} else {
			costMicros += card.ExpectedTodayMicros
		}
		if card.RevenueTodayMicros != nil && card.ProfitTodayMicros != nil {
			revMicros += *card.RevenueTodayMicros
			profitMicros += *card.ProfitTodayMicros
		}
		for _, al := range card.Alerts {
			if al.Severity == "warn" || al.Severity == "bad" {
				view.Totals.AttentionAccounts++
				break
			}
		}
	}
	view.Totals.BalanceMicros = balMicros
	view.Totals.UpstreamCostTodayMicros = costMicros
	if lc.settings.ShowProfit {
		rev := revMicros
		prof := profitMicros
		view.Totals.RevenueTodayMicros, view.Totals.ProfitTodayMicros = &rev, &prof
	}
	return platform.Send(w, http.StatusOK, view, nil)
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
		p := LedgerPointView{
			Bucket:                         ledgerTime(bucket, lc.loc),
			Requests:                       requests,
			ExpectedBalanceCostMicros:      usdToMicros(expBal),
			ExpectedSubscriptionCostMicros: usdToMicros(expSub),
		}
		if actual != nil {
			am := usdToMicros(*actual)
			p.ActualCostMicros = &am
		}
		if lc.settings.ShowProfit {
			rm := usdToMicros(revenue)
			p.RevenueMicros = &rm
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
