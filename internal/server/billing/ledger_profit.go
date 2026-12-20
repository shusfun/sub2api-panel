package billing

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const gateProfitUnavailableReason = "数据由站点 Gate 提供，尚未接入"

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

func ledgerProfitDegradedReason(_ bool) string {
	return gateProfitUnavailableReason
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
	if raw := q.Get("exclude_self"); raw != "" {
		if _, err = strconv.ParseBool(raw); err != nil {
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
	view := LedgerProfitSummary{
		Degraded:           true,
		DegradedReason:     gateProfitUnavailableReason,
		Start:              start.Format("2006-01-02"),
		End:                end.Format("2006-01-02"),
		ExcludeSelf:        false,
		ExcludedUserIDs:    excludedIDs,
		UpstreamCostSource: "unavailable",
		ByAccount:          []LedgerProfitAccountRow{},
		ByUser:             []LedgerProfitUserRow{},
	}
	_ = endExclusive
	return platform.Send(w, 200, view, nil)
}

func isLedgerSelfUser(userID int64, excludedIDs []int64) bool {
	for _, excludedID := range excludedIDs {
		if userID == excludedID {
			return true
		}
	}
	return false
}
