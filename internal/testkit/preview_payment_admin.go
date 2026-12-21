package testkit

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func defaultPreviewPaymentConfig() map[string]any {
	return map[string]any{
		"enabled":                           true,
		"min_amount":                        1.0,
		"max_amount":                        1000.0,
		"daily_limit":                       5000.0,
		"order_timeout_minutes":             30,
		"max_pending_orders":                3,
		"enabled_payment_types":             []string{"alipay", "wxpay"},
		"balance_disabled":                  false,
		"balance_recharge_multiplier":       1.0,
		"subscription_usd_to_cny_rate":      7.2,
		"recharge_fee_rate":                 0.0,
		"recharge_bonus_tiers":              []map[string]any{},
		"recharge_bonus_mode":               "bonus",
		"recharge_bonus_notice":             "",
		"load_balance_strategy":             "round_robin",
		"product_name_prefix":               "",
		"product_name_suffix":               "",
		"help_image_url":                    "",
		"help_text":                         "",
		"cancel_rate_limit_enabled":         false,
		"cancel_rate_limit_max":             5,
		"cancel_rate_limit_window":          10,
		"cancel_rate_limit_unit":            "minute",
		"cancel_rate_limit_window_mode":     "sliding",
		"alipay_force_qrcode":               false,
		"alipay_mobile_precreate_deep_link": false,
	}
}

func defaultPreviewPaymentProviders() []map[string]any {
	return []map[string]any{
		{
			"id":                int64(1),
			"provider_key":      "stripe",
			"name":              "Stripe 主通道",
			"config":            map[string]string{"mode": "live", "secret_key": fixtureLeak, "webhook_secret": fixtureLeak},
			"supported_types":   []string{"stripe"},
			"limits":            "",
			"enabled":           true,
			"refund_enabled":    true,
			"allow_user_refund": false,
			"sort_order":        1,
			"payment_mode":      "checkout",
		},
		{
			"id":                int64(2),
			"provider_key":      "alipay",
			"name":              "支付宝直连",
			"config":            map[string]string{"app_id": "2026000011223344", "private_key": fixtureLeak},
			"supported_types":   []string{"alipay"},
			"limits":            "",
			"enabled":           true,
			"refund_enabled":    false,
			"allow_user_refund": false,
			"sort_order":        2,
			"payment_mode":      "qr",
		},
	}
}

func (f *fixture) ensurePreviewPaymentConfigLocked(siteKey string) map[string]any {
	if f.previewPaymentConfig == nil {
		f.previewPaymentConfig = map[string]map[string]any{}
	}
	if cfg, ok := f.previewPaymentConfig[siteKey]; ok {
		return cfg
	}
	cfg := defaultPreviewPaymentConfig()
	f.previewPaymentConfig[siteKey] = cfg
	return cfg
}

func (f *fixture) ensurePreviewPaymentProvidersLocked(siteKey string) []map[string]any {
	if f.previewPaymentProviders == nil {
		f.previewPaymentProviders = map[string][]map[string]any{}
	}
	if rows, ok := f.previewPaymentProviders[siteKey]; ok {
		return rows
	}
	rows := defaultPreviewPaymentProviders()
	f.previewPaymentProviders[siteKey] = rows
	return rows
}

func parseNonNegJSONNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		if err != nil || f < 0 {
			return 0, false
		}
		return f, true
	case float64:
		if n < 0 {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}

func (f *fixture) servePreviewPaymentConfigLocked(w http.ResponseWriter, r *http.Request) bool {
	siteKey := strings.TrimSpace(r.Header.Get("X-Preview-Site-Key"))
	cfg := f.ensurePreviewPaymentConfigLocked(siteKey)
	switch r.Method {
	case http.MethodGet:
		officialSuccess(w, maps.Clone(cfg))
		return true
	case http.MethodPut:
		var in map[string]any
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if dec.Decode(&in) != nil || in == nil {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid json")
			return true
		}
		next := maps.Clone(cfg)
		for _, key := range []string{"min_amount", "max_amount", "daily_limit"} {
			if raw, exists := in[key]; exists {
				val, ok := parseNonNegJSONNumber(raw)
				if !ok {
					officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid "+key)
					return true
				}
				next[key] = val
			}
		}
		minAmt, _ := next["min_amount"].(float64)
		maxAmt, _ := next["max_amount"].(float64)
		if maxAmt > 0 && minAmt > maxAmt {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "min_amount exceeds max_amount")
			return true
		}
		for key, val := range in {
			if key == "min_amount" || key == "max_amount" || key == "daily_limit" {
				continue
			}
			if num, ok := val.(json.Number); ok {
				if iv, err := num.Int64(); err == nil {
					next[key] = iv
					continue
				}
				if fv, err := num.Float64(); err == nil {
					next[key] = fv
					continue
				}
			}
			next[key] = val
		}
		f.previewPaymentConfig[siteKey] = next
		officialSuccess(w, maps.Clone(next))
		return true
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return true
	}
}

func (f *fixture) servePreviewPaymentProvidersLocked(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return true
	}
	siteKey := strings.TrimSpace(r.Header.Get("X-Preview-Site-Key"))
	officialSuccess(w, f.ensurePreviewPaymentProvidersLocked(siteKey))
	return true
}

func (f *fixture) ensurePreviewPaymentPlansLocked() {
	if f.previewPaymentPlans != nil {
		return
	}
	nowStr := time.Now().UTC().Format(time.RFC3339)
	orig := 29.9
	f.previewPlanSeq = 2
	f.previewPaymentPlans = []map[string]any{
		{
			"id":             int64(1),
			"group_id":       int64(previewGroupBase + 1),
			"group_name":     "Anthropic 编码直连池",
			"group_platform": "anthropic",
			"name":           "编码月卡 Pro",
			"description":    "30 天高频编码订阅额度",
			"price":          19.9,
			"original_price": orig,
			"currency":       "USD",
			"validity_days":  30,
			"validity_unit":  "day",
			"features":       "低倍率直连,优先调度",
			"product_name":   "Anthropic Pro Monthly",
			"for_sale":       true,
			"sort_order":     1,
			"created_at":     nowStr,
			"updated_at":     nowStr,
		},
		{
			"id":             int64(2),
			"group_id":       int64(previewGroupBase),
			"group_name":     "Example",
			"group_platform": "openai",
			"name":           "体验周卡",
			"description":    "7 天标准测试订阅",
			"price":          6.9,
			"currency":       "USD",
			"validity_days":  7,
			"validity_unit":  "day",
			"features":       "全模型可用",
			"product_name":   "Standard Weekly",
			"for_sale":       true,
			"sort_order":     2,
			"created_at":     nowStr,
			"updated_at":     nowStr,
		},
	}
}

func (f *fixture) servePreviewPaymentDashboardLocked(w http.ResponseWriter, r *http.Request) {
	days := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if d, err := strconv.Atoi(raw); err == nil && d >= 1 && d <= 365 {
			days = d
		}
	}
	now := time.Now().UTC()
	todayStr := now.Format("2006-01-02")
	cutoff := now.AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)

	todayAmt := map[string]float64{}
	totalAmt := map[string]float64{}
	todayCount, totalCount, pendingOrders := 0, 0, 0
	dailyByKey := map[string]struct {
		amount map[string]float64
		count  int
	}{}
	methodByKey := map[string]struct {
		amount map[string]float64
		count  int
	}{}
	topByCur := map[string]map[int64]float64{}

	for user, order := range f.previewPayment {
		if order.Status == "PENDING" {
			pendingOrders++
		}
		if order.Status != "PAID" && order.Status != "COMPLETED" {
			continue
		}
		ts := order.CreatedAt.UTC()
		if ts.Before(cutoff) {
			continue
		}
		cur := strings.TrimSpace(order.Currency)
		if cur == "" {
			cur = "USD"
		}
		amt := order.Paid
		if amt <= 0 {
			amt = order.Amount
		}
		totalCount++
		totalAmt[cur] += amt
		day := ts.Format("2006-01-02")
		if day == todayStr {
			todayCount++
			todayAmt[cur] += amt
		}
		dEntry := dailyByKey[day]
		if dEntry.amount == nil {
			dEntry.amount = map[string]float64{}
		}
		dEntry.amount[cur] += amt
		dEntry.count++
		dailyByKey[day] = dEntry

		mEntry := methodByKey[order.Method]
		if mEntry.amount == nil {
			mEntry.amount = map[string]float64{}
		}
		mEntry.amount[cur] += amt
		mEntry.count++
		methodByKey[order.Method] = mEntry

		if topByCur[cur] == nil {
			topByCur[cur] = map[int64]float64{}
		}
		topByCur[cur][user] += amt
	}

	avgAmt := map[string]float64{}
	if totalCount > 0 {
		for cur, sum := range totalAmt {
			avgAmt[cur] = sum / float64(totalCount)
		}
	}
	dailySeries := make([]map[string]any, 0, len(dailyByKey))
	for day, entry := range dailyByKey {
		dailySeries = append(dailySeries, map[string]any{"date": day, "amount": entry.amount, "count": entry.count})
	}
	slices.SortFunc(dailySeries, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["date"]), fmt.Sprint(b["date"]))
	})
	methods := make([]map[string]any, 0, len(methodByKey))
	for mType, entry := range methodByKey {
		methods = append(methods, map[string]any{"type": mType, "amount": entry.amount, "count": entry.count})
	}
	slices.SortFunc(methods, func(a, b map[string]any) int {
		return strings.Compare(fmt.Sprint(a["type"]), fmt.Sprint(b["type"]))
	})
	topUsers := map[string][]map[string]any{}
	for cur, byUser := range topByCur {
		rows := make([]map[string]any, 0, len(byUser))
		for uid, amt := range byUser {
			rows = append(rows, map[string]any{"user_id": uid, "email": f.previewUserEmail(uid), "amount": amt})
		}
		slices.SortFunc(rows, func(a, b map[string]any) int {
			af, bf := a["amount"].(float64), b["amount"].(float64)
			if af > bf {
				return -1
			}
			if af < bf {
				return 1
			}
			return 0
		})
		topUsers[cur] = rows
	}
	officialSuccess(w, map[string]any{
		"today_amount":    todayAmt,
		"total_amount":    totalAmt,
		"today_count":     todayCount,
		"total_count":     totalCount,
		"avg_amount":      avgAmt,
		"pending_orders":  pendingOrders,
		"daily_series":    dailySeries,
		"payment_methods": methods,
		"top_users":       topUsers,
	})
}

func (f *fixture) servePreviewPaymentPlansLocked(w http.ResponseWriter, r *http.Request, path string) bool {
	const plansPath = "/admin/payment/plans"
	if path != plansPath && !strings.HasPrefix(path, plansPath+"/") {
		return false
	}
	f.ensurePreviewPaymentPlansLocked()
	if path == plansPath {
		switch r.Method {
		case http.MethodGet:
			officialSuccess(w, f.previewPaymentPlans)
			return true
		case http.MethodPost:
			var in map[string]any
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			f.previewPlanSeq++
			nowStr := time.Now().UTC().Format(time.RFC3339)
			row := map[string]any{
				"id":            f.previewPlanSeq,
				"group_id":      int64(previewGroupBase),
				"name":          "",
				"description":   "",
				"price":         0.0,
				"currency":      "USD",
				"validity_days": 30,
				"validity_unit": "day",
				"features":      "",
				"product_name":  "",
				"for_sale":      true,
				"sort_order":    int(f.previewPlanSeq),
				"created_at":    nowStr,
				"updated_at":    nowStr,
			}
			mergePreviewRow(row, in)
			row["id"] = f.previewPlanSeq
			f.previewPaymentPlans = append(f.previewPaymentPlans, row)
			officialSuccess(w, row)
			return true
		}
	}
	idText := strings.TrimPrefix(path, plansPath+"/")
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil || id <= 0 {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	idx := slices.IndexFunc(f.previewPaymentPlans, func(row map[string]any) bool { return row["id"] == id })
	if idx < 0 {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	switch r.Method {
	case http.MethodPut:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		mergePreviewRow(f.previewPaymentPlans[idx], in)
		f.previewPaymentPlans[idx]["id"] = id
		f.previewPaymentPlans[idx]["updated_at"] = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, f.previewPaymentPlans[idx])
	case http.MethodDelete:
		f.previewPaymentPlans = slices.Delete(f.previewPaymentPlans, idx, idx+1)
		officialSuccess(w, map[string]any{"message": "deleted"})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
	return true
}
