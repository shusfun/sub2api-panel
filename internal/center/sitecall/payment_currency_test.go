package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMapPaymentDashboardCollapsesCurrencyBuckets(t *testing.T) {
	raw := json.RawMessage(`{"code":0,"data":{
		"today_amount":{"CNY":19.9,"USD":5.1},
		"total_amount":{"CNY":19.9,"USD":25.1},
		"today_count":2,
		"total_count":3,
		"avg_amount":{"CNY":19.9,"USD":12.55},
		"pending_orders":1,
		"daily_series":[{"date":"2026-12-20","amount":{"CNY":19.9,"USD":5.1},"count":2}],
		"payment_methods":[{"type":"alipay","amount":{"CNY":19.9},"count":1},{"type":"stripe","amount":{"USD":25.1},"count":2}],
		"top_users":{
			"CNY":[{"user_id":2,"email":"bob@example.test","amount":19.9}],
			"USD":[{"user_id":2,"email":"","amount":5.1},{"user_id":1,"email":"alice@example.test","amount":20}]
		}
	}}`)

	gotAny, err := mapPaymentDashboard(raw)
	if err != nil {
		t.Fatalf("mapPaymentDashboard: %v", err)
	}
	got, ok := gotAny.(PaymentDashboardView)
	if !ok {
		t.Fatalf("unexpected type %T", gotAny)
	}
	if got.TodayAmountMicros != 25_000_000 || got.TotalAmountMicros != 45_000_000 || got.AvgAmountMicros != 15_000_000 {
		t.Fatalf("unexpected totals: %+v", got)
	}
	if len(got.DailySeries) != 1 || got.DailySeries[0].AmountMicros != 25_000_000 {
		t.Fatalf("unexpected daily series: %+v", got.DailySeries)
	}
	if len(got.TopUsers) != 2 {
		t.Fatalf("expected 2 merged top users, got %+v", got.TopUsers)
	}
	if got.TopUsers[0].UserID != 2 || got.TopUsers[0].AmountMicros != 25_000_000 || got.TopUsers[0].Email != "bob@example.test" {
		t.Fatalf("expected merged user #2 first, got %+v", got.TopUsers[0])
	}
	if got.TopUsers[1].UserID != 1 || got.TopUsers[1].AmountMicros != 20_000_000 {
		t.Fatalf("expected user #1 second, got %+v", got.TopUsers[1])
	}

	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, forbidden := range []string{`"CNY"`, `"USD"`, `"currency"`} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("encoded dashboard leaked %s: %s", forbidden, string(encoded))
		}
	}
}

func TestMapPaymentDashboardEmptyAndInvalid(t *testing.T) {
	emptyRaw := json.RawMessage(`{"code":0,"data":{"today_count":0,"total_count":0,"pending_orders":0}}`)
	gotAny, err := mapPaymentDashboard(emptyRaw)
	if err != nil {
		t.Fatalf("empty dashboard error: %v", err)
	}
	got := gotAny.(PaymentDashboardView)
	if got.TodayAmountMicros != 0 || got.TotalAmountMicros != 0 || got.AvgAmountMicros != 0 || got.TopUsers == nil || len(got.TopUsers) != 0 {
		t.Fatalf("unexpected empty dashboard: %+v", got)
	}

	overflowRaw := json.RawMessage(`{"code":0,"data":{"total_amount":{"CNY":9e12,"USD":9e12}}}`)
	if _, err := mapPaymentDashboard(overflowRaw); err == nil {
		t.Fatalf("expected overflow error for total_amount")
	}
}

func TestMapPaymentOrderStripsCurrencyAndKeepsBonus(t *testing.T) {
	raw := json.RawMessage(`{"code":0,"data":{"order":{"id":101,"amount":19.9,"bonus_amount":2,"pay_amount":17.9,"currency":"CNY","payment_type":"alipay","order_type":"subscription","status":"PAID","created_at":"2026-12-20T01:00:00Z","expires_at":"2026-12-20T02:00:00Z","user_id":2,"user_email":"u@example.test","refund_amount":0}}}`)
	gotAny, err := mapPaymentOrderDetail(raw)
	if err != nil {
		t.Fatalf("mapPaymentOrderDetail: %v", err)
	}
	got := gotAny.(PaymentOrderView)
	if got.AmountMicros != 19_900_000 || got.BonusAmountMicros != 2_000_000 || got.PaidMicros != 17_900_000 {
		t.Fatalf("unexpected order amounts: %+v", got)
	}
	encoded, _ := json.Marshal(got)
	if strings.Contains(string(encoded), `"currency"`) {
		t.Fatalf("encoded order leaked currency: %s", string(encoded))
	}
}

func TestMapPaymentPlanStripsCurrency(t *testing.T) {
	raw := json.RawMessage(`{"code":0,"data":[{"id":1,"group_id":2,"name":"Pro","description":"","price":19.9,"currency":"CNY","validity_days":30,"validity_unit":"day","features":"","product_name":"","for_sale":true,"sort_order":1}]}`)
	gotAny, err := mapPaymentPlansList(raw)
	if err != nil {
		t.Fatalf("mapPaymentPlansList: %v", err)
	}
	encoded, _ := json.Marshal(gotAny)
	if strings.Contains(string(encoded), `"currency"`) {
		t.Fatalf("encoded plan leaked currency: %s", string(encoded))
	}
}
