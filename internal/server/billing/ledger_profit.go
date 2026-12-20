package billing

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/ledgersample"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/officialuser"
	"sub2api-panel/official/usagelog"
)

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

type ledgerProfitBucketKey struct {
	accountID int64
	bucket    int64
}

type ledgerProfitUserBucket struct {
	requests int64
	revenue  float64
	stdCost  float64
}

type ledgerProfitBucket struct {
	requests         int64
	revenue          float64
	stdCost          float64
	localMultiplier  *float64
	externalRequests int64
	externalRevenue  float64
	externalStdCost  float64
	externalUpstream float64
	users            map[int64]*ledgerProfitUserBucket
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

type ledgerProfitAccountTotals struct {
	requests int64
	revenue  float64
	stdCost  float64
	upstream float64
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

func ledgerProfitDegradedReason(officialAvailable bool) string {
	if officialAvailable {
		return ""
	}
	return "official_usage_unavailable"
}

func (h *handler) ledgerProfit(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
	db, err := h.ledgerDB()
	if err != nil {
		return err
	}
	loc := h.s.UsageZone()
	today := ledgerDayStart(time.Now(), loc)
	q := r.URL.Query()
	end, ok := parseLedgerProfitDate(q.Get("end"), today, loc)
	if !ok {
		return platform.Fail(400, "invalid_input")
	}
	startDefault := end.AddDate(0, 0, -6)
	start, ok := parseLedgerProfitDate(q.Get("start"), startDefault, loc)
	if !ok || start.After(end) {
		return platform.Fail(400, "invalid_input")
	}
	startUTC := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	endUTC := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	if int(endUTC.Sub(startUTC).Hours()/24)+1 > 90 {
		return platform.Fail(400, "invalid_input")
	}
	excludeSelf := true
	if raw := q.Get("exclude_self"); raw != "" {
		excludeSelf, err = strconv.ParseBool(raw)
		if err != nil {
			return platform.Fail(400, "invalid_input")
		}
	}
	settings := LoadLedgerSettings(r.Context(), db)
	excludedIDs := uniqueLedgerUserIDs(settings.ExcludedSelfUserIDs)
	if values, exists := q["exclude_user_ids"]; exists {
		excludedIDs, ok = parseLedgerUserIDs(values)
		if !ok {
			return platform.Fail(400, "invalid_input")
		}
	}
	if !validExcludedSelfUserIDs(excludedIDs) {
		return platform.Fail(400, "invalid_input")
	}
	endExclusive := end.AddDate(0, 0, 1)
	view := LedgerProfitSummary{Start: start.Format("2006-01-02"), End: end.Format("2006-01-02"), ExcludeSelf: excludeSelf,
		ExcludedUserIDs: excludedIDs, ByAccount: []LedgerProfitAccountRow{}, ByUser: []LedgerProfitUserRow{}}
	if view.DegradedReason = ledgerProfitDegradedReason(h.s.OfficialDB != nil); view.DegradedReason != "" {
		view.Degraded = true
		view.ExcludeSelf = false
		if err := h.ledgerProfitFallback(r.Context(), db, view.Start, endExclusive, loc, &view); err != nil {
			return err
		}
	} else if err := h.ledgerProfitOfficial(r.Context(), db, h.s.OfficialDB, start, endExclusive, loc, excludedIDs, excludeSelf, &view); err != nil {
		return err
	}
	view.NetProfitUSD = view.ExternalRevenueUSD - view.UpstreamCostUSD
	if view.ExternalRevenueUSD > 0 {
		margin := view.NetProfitUSD / view.ExternalRevenueUSD * 100
		view.ProfitMarginPct = &margin
	}
	return platform.Send(w, 200, view, nil)
}

func (h *handler) ledgerProfitOfficial(ctx context.Context, db *ent.Client, officialDB *officialent.Client, start, end time.Time, loc *time.Location, excludedIDs []int64, excludeSelf bool, view *LedgerProfitSummary) error {
	startUnix, endUnix := start.Unix(), end.Unix()
	var rows []struct {
		AccountID             int64     `json:"account_id"`
		UserID                *int64    `json:"user_id"`
		ActualCost            float64   `json:"actual_cost"`
		TotalCost             float64   `json:"total_cost"`
		AccountStatsCost      *float64  `json:"account_stats_cost"`
		AccountRateMultiplier *float64  `json:"account_rate_multiplier"`
		CreatedAt             time.Time `json:"created_at"`
	}
	err := officialDB.UsageLog.Query().Where(usagelog.CreatedAtGTE(start), usagelog.CreatedAtLT(end)).
		Order(ent.Asc(usagelog.FieldCreatedAt), ent.Asc(usagelog.FieldID)).
		Select(usagelog.FieldAccountID, usagelog.FieldUserID, usagelog.FieldActualCost, usagelog.FieldTotalCost,
			usagelog.FieldAccountStatsCost, usagelog.FieldAccountRateMultiplier, usagelog.FieldCreatedAt).
		Scan(ctx, &rows)
	if err != nil {
		return err
	}
	buckets := make(map[ledgerProfitBucketKey]*ledgerProfitBucket)
	accountIDs := make([]int64, 0)
	userIDs := make([]int64, 0)
	seenAccounts, seenUsers := map[int64]bool{}, map[int64]bool{}
	for _, row := range rows {
		if row.AccountID > 0 && !seenAccounts[row.AccountID] {
			seenAccounts[row.AccountID] = true
			accountIDs = append(accountIDs, row.AccountID)
		}
		userID := int64(0)
		if row.UserID != nil {
			userID = *row.UserID
			if userID > 0 && !seenUsers[userID] {
				seenUsers[userID] = true
				userIDs = append(userIDs, userID)
			}
		}
		key := ledgerProfitBucketKey{accountID: row.AccountID, bucket: ledgerHourStart(row.CreatedAt, loc)}
		bucket := buckets[key]
		if bucket == nil {
			bucket = &ledgerProfitBucket{users: make(map[int64]*ledgerProfitUserBucket)}
			buckets[key] = bucket
		}
		stdCost := row.TotalCost
		if row.AccountStatsCost != nil {
			stdCost = *row.AccountStatsCost
		}
		bucket.requests++
		bucket.revenue += row.ActualCost
		bucket.stdCost += stdCost
		user := bucket.users[userID]
		if user == nil {
			user = &ledgerProfitUserBucket{}
			bucket.users[userID] = user
		}
		user.requests++
		user.revenue += row.ActualCost
		user.stdCost += stdCost
		if row.AccountRateMultiplier != nil {
			bucket.localMultiplier = row.AccountRateMultiplier
		}
	}
	if len(accountIDs) == 0 {
		view.UpstreamCostSource = "estimated"
		return h.ledgerProfitTopups(ctx, db, startUnix, endUnix, view)
	}
	samples, err := db.LedgerSample.Query().Where(ledgersample.AccountIDIn(accountIDs...)).
		Order(ent.Asc(ledgersample.FieldLastSeen), ent.Asc(ledgersample.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	samplesByAccount := make(map[int64][]*ent.LedgerSample, len(accountIDs))
	for _, sample := range samples {
		if sample.Kind != ledgerKindFailure {
			samplesByAccount[sample.AccountID] = append(samplesByAccount[sample.AccountID], sample)
		}
	}
	hours, err := db.LedgerHour.Query().Where(ledgerhour.AccountIDIn(accountIDs...), ledgerhour.BucketGTE(ledgerHourStart(start, loc)), ledgerhour.BucketLT(endUnix)).All(ctx)
	if err != nil {
		return err
	}
	actualByBucket := make(map[ledgerProfitBucketKey]*float64, len(hours))
	for _, hour := range hours {
		actualByBucket[ledgerProfitBucketKey{accountID: hour.AccountID, bucket: hour.Bucket}] = hour.ActualCostUsd
	}
	accounts, err := db.LedgerAccount.Query().Where(ledgeraccount.AccountIDIn(accountIDs...)).All(ctx)
	if err != nil {
		return err
	}
	accountRows := make(map[int64]*ledgerProfitAccountTotals, len(accountIDs))
	userTotals := make(map[int64]*ledgerProfitUserTotals)
	actualUsed, estimatedUsed := false, false
	for key, bucket := range buckets {
		account := accountRows[key.accountID]
		if account == nil {
			account = &ledgerProfitAccountTotals{}
			accountRows[key.accountID] = account
		}
		upstream, actual := actualByBucket[key]
		cost := 0.0
		if actual && upstream != nil {
			cost = *upstream
			actualUsed = true
		} else {
			multiplier := ledgerEffectiveMultiplier(samplesByAccount[key.accountID], key.bucket+ledgerHourSeconds-1)
			if multiplier == nil {
				multiplier = bucket.localMultiplier
			}
			if multiplier == nil {
				multiplier = ledgerLatestLocalMultiplier(rows, key.accountID)
			}
			value := 1.0
			if multiplier != nil {
				value = *multiplier
			}
			cost = bucket.stdCost * value
			estimatedUsed = true
		}
		var stdTotal, requestTotal float64
		for _, user := range bucket.users {
			stdTotal += user.stdCost
			requestTotal += float64(user.requests)
		}
		for userID, user := range bucket.users {
			share := 0.0
			if stdTotal > 0 {
				share = user.stdCost / stdTotal
			} else if requestTotal > 0 {
				share = float64(user.requests) / requestTotal
			}
			total := userTotals[userID]
			if total == nil {
				total = &ledgerProfitUserTotals{}
				userTotals[userID] = total
			}
			total.requests += user.requests
			total.revenue += user.revenue
			total.stdCost += user.stdCost
			total.upstream += cost * share
			if !excludeSelf || !isLedgerSelfUser(userID, excludedIDs) {
				bucket.externalRequests += user.requests
				bucket.externalRevenue += user.revenue
				bucket.externalStdCost += user.stdCost
				bucket.externalUpstream += cost * share
			}
		}
		account.requests += bucket.externalRequests
		account.revenue += bucket.externalRevenue
		account.stdCost += bucket.externalStdCost
		account.upstream += bucket.externalUpstream
	}
	accountByID := make(map[int64]*ent.LedgerAccount, len(accounts))
	for _, account := range accounts {
		accountByID[account.AccountID] = account
	}
	for accountID, total := range accountRows {
		acct := accountByID[accountID]
		row := LedgerProfitAccountRow{AccountID: accountID, AccountName: "上游账号 " + strconv.FormatInt(accountID, 10), Requests: total.requests,
			StdCostUSD: total.stdCost, ExternalRevenueUSD: total.revenue, UpstreamCostUSD: total.upstream, NetProfitUSD: total.revenue - total.upstream}
		if acct != nil {
			if acct.Name != "" {
				row.AccountName = acct.Name
			}
			row.Platform = acct.Platform
		}
		for _, sample := range samplesByAccount[accountID] {
			if sample.Multiplier != nil {
				row.EffectiveMultiplier = sample.Multiplier
			}
			if sample.BalanceUsd != nil {
				row.BalanceUSD = sample.BalanceUsd
			}
		}
		if row.EffectiveMultiplier == nil {
			row.EffectiveMultiplier = ledgerLatestLocalMultiplier(rows, accountID)
		}
		if row.BalanceUSD != nil {
			hourly, err := ledgerRecentHourlySpend(ctx, db, accountID, time.Now(), loc)
			if err != nil {
				return err
			}
			row.RunwayHours = ledgerRunwayHours(*row.BalanceUSD, hourly)
		}
		view.ByAccount = append(view.ByAccount, row)
	}
	sort.Slice(view.ByAccount, func(i, j int) bool { return view.ByAccount[i].AccountID < view.ByAccount[j].AccountID })
	userEmails := make(map[int64]string, len(userIDs))
	if len(userIDs) > 0 {
		users, err := officialDB.OfficialUser.Query().Where(officialuser.IDIn(userIDs...)).All(ctx)
		if err != nil {
			return err
		}
		for _, user := range users {
			userEmails[user.ID] = user.Email
		}
	}
	excluded := make(map[int64]bool, len(excludedIDs))
	for _, userID := range excludedIDs {
		excluded[userID] = true
	}
	for userID, total := range userTotals {
		self := excluded[userID]
		row := LedgerProfitUserRow{UserID: userID, UserEmail: userEmails[userID], IsSelf: self, Requests: total.requests,
			RevenueUSD: total.revenue, StdCostUSD: total.stdCost, UpstreamCostUSD: total.upstream, NetProfitUSD: total.revenue - total.upstream}
		view.ByUser = append(view.ByUser, row)
	}
	amounts := ledgerProfitScope(userTotals, excludedIDs, excludeSelf)
	view.SelfRevenueUSD = amounts.selfRevenue
	view.SelfUpstreamCostUSD = amounts.selfUpstream
	view.ExternalRevenueUSD = amounts.externalRevenue
	view.ExternalStdCostUSD = amounts.externalStdCost
	view.UpstreamCostUSD = amounts.externalUpstream
	sort.Slice(view.ByUser, func(i, j int) bool { return view.ByUser[i].UserID < view.ByUser[j].UserID })
	view.UpstreamCostSource = ledgerProfitSource(actualUsed, estimatedUsed)
	return h.ledgerProfitTopups(ctx, db, startUnix, endUnix, view)
}

func isLedgerSelfUser(userID int64, excludedIDs []int64) bool {
	for _, excludedID := range excludedIDs {
		if userID == excludedID {
			return true
		}
	}
	return false
}

func ledgerLatestLocalMultiplier(rows []struct {
	AccountID             int64     `json:"account_id"`
	UserID                *int64    `json:"user_id"`
	ActualCost            float64   `json:"actual_cost"`
	TotalCost             float64   `json:"total_cost"`
	AccountStatsCost      *float64  `json:"account_stats_cost"`
	AccountRateMultiplier *float64  `json:"account_rate_multiplier"`
	CreatedAt             time.Time `json:"created_at"`
}, accountID int64) *float64 {
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].AccountID == accountID && rows[i].AccountRateMultiplier != nil {
			return rows[i].AccountRateMultiplier
		}
	}
	return nil
}
