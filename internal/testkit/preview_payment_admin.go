package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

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
