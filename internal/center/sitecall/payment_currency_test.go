package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMapPaymentDashboardOnlyReturnsPendingOrders(t *testing.T) {
	raw := json.RawMessage(`{"code":0,"data":{
		"today_amount":{"CNY":19.9,"USD":5.1},
		"total_amount":{"CNY":19.9,"USD":25.1},
		"today_count":2,
		"total_count":3,
		"avg_amount":{"CNY":19.9,"USD":12.55},
		"pending_orders":4,
		"daily_series":[{"date":"2026-12-20","amount":{"CNY":19.9},"count":2}],
		"payment_methods":[{"type":"alipay","amount":{"CNY":19.9},"count":1}],
		"top_users":{"CNY":[{"user_id":2,"email":"bob@example.test","amount":19.9}]}
	}}`)

	gotAny, err := mapPaymentDashboard(raw)
	if err != nil {
		t.Fatalf("mapPaymentDashboard: %v", err)
	}
	got, ok := gotAny.(PaymentDashboardPendingView)
	if !ok {
		t.Fatalf("unexpected type %T", gotAny)
	}
	if got.PendingOrders != 4 {
		t.Fatalf("expected pending_orders=4, got %d", got.PendingOrders)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, forbidden := range []string{"today_amount", "total_amount", "daily_series", "payment_methods", "top_users", "CNY", "USD"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("encoded pending view leaked %s: %s", forbidden, string(encoded))
		}
	}

	if _, err := mapPaymentDashboard(json.RawMessage(`{"code":0,"data":{"pending_orders":-1}}`)); err == nil {
		t.Fatal("expected negative pending_orders rejected")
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
