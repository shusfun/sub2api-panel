package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMoneyTransformsExactAndBoundaries(t *testing.T) {
	cases := []struct {
		name string
		fn   func([]byte) ([]byte, error)
		body string
		want string
	}{
		{"api key quota zero", transformAPIKeyUpdateBody, `{"quota_micros":0}`, `{"quota":0}`},
		{"api key quota fractional", transformAPIKeyUpdateBody, `{"quota_micros":1234567}`, `{"quota":1.234567}`},
		{"amount required", transformAmountRequiredBody, `{"amount_micros":25000000}`, `{"amount":25}`},
		{"payment config", transformPaymentConfigBody, `{"min_amount_micros":500000,"max_amount_micros":50000000,"daily_limit_micros":0}`, `{"daily_limit":0,"max_amount":50,"min_amount":0.5}`},
		{"payment config bonus tiers sorted", transformPaymentConfigBody, `{"recharge_bonus_mode":"bonus","recharge_bonus_notice":"sale","recharge_bonus_tiers":[{"min_amount_micros":100000000,"bonus_percent":15},{"min_amount_micros":50000000,"bonus_percent":5}]}`, `{"recharge_bonus_mode":"bonus","recharge_bonus_notice":"sale","recharge_bonus_tiers":[{"bonus_percent":5,"min_amount":50},{"bonus_percent":15,"min_amount":100}]}`},
		{"payment config discount valid", transformPaymentConfigBody, `{"recharge_bonus_mode":"discount","recharge_bonus_tiers":[{"min_amount_micros":10000000,"bonus_percent":20}]}`, `{"recharge_bonus_mode":"discount","recharge_bonus_tiers":[{"bonus_percent":20,"min_amount":10}]}`},
		{"payment plan create null orig", transformPaymentPlanCreateBody, `{"price_micros":9900000,"original_price_micros":null}`, `{"original_price":null,"price":9.9}`},
		{"payment plan update partial", transformPaymentPlanUpdateBody, `{"price_micros":1000001}`, `{"price":1.000001}`},
		{"redeem balance", transformRedeemWriteBody, `{"type":"balance","value_micros":10500000}`, `{"type":"balance","value":10.5}`},
		{"redeem concurrency", transformRedeemWriteBody, `{"type":"concurrency","quantity":3}`, `{"type":"concurrency","value":3}`},
		{"redeem invitation zero", transformRedeemWriteBody, `{"type":"invitation","quantity":0}`, `{"type":"invitation","value":0}`},
		{"redeem invitation omits quantity", transformRedeemWriteBody, `{"type":"invitation","expires_at":"2027-01-01T00:00:00Z"}`, `{"expires_at":"2027-01-01T00:00:00Z","type":"invitation","value":0}`},
		{"redeem invitation null quantity", transformRedeemWriteBody, `{"type":"invitation","quantity":null}`, `{"type":"invitation","value":0}`},
		{"promo create", transformPromoCreateBody, `{"bonus_amount_micros":100000}`, `{"bonus_amount":0.1}`},
		{"promo update zero", transformPromoUpdateBody, `{"bonus_amount_micros":0}`, `{"bonus_amount":0}`},
		{"account extra null clears", transformAccountWriteBody, `{"extra":{"window_cost_limit_micros":null,"daily_quota_micros":5000000}}`, `{"extra":{"daily_quota":5,"window_cost_limit":null}}`},
		{"account extra null object", transformAccountWriteBody, `{"extra":null}`, `{"extra":null}`},
		{"group write limits", transformGroupWriteBody, `{"daily_limit_micros":10000000,"weekly_limit_micros":null,"monthly_limit_micros":0}`, `{"daily_limit_usd":10,"monthly_limit_usd":0,"weekly_limit_usd":null}`},
		{"platform quotas", transformPlatformQuotasBody, `{"quotas":[{"platform":"openai","daily_limit_micros":2500000,"weekly_limit_micros":null}]}`, `{"quotas":[{"daily_limit_usd":2.5,"platform":"openai","weekly_limit_usd":null}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.fn([]byte(tc.body))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var gotObj, wantObj any
			if err := json.Unmarshal(got, &gotObj); err != nil {
				t.Fatalf("unmarshal got: %v", err)
			}
			if err := json.Unmarshal([]byte(tc.want), &wantObj); err != nil {
				t.Fatalf("unmarshal want: %v", err)
			}
			gotNorm, _ := json.Marshal(gotObj)
			wantNorm, _ := json.Marshal(wantObj)
			if string(gotNorm) != string(wantNorm) {
				t.Fatalf("got %s, want %s", gotNorm, wantNorm)
			}
		})
	}
}

func TestMoneyTransformsRejectInvalidInputs(t *testing.T) {
	bad := []struct {
		name string
		fn   func([]byte) ([]byte, error)
		body string
	}{
		{"empty body", transformAPIKeyUpdateBody, ``},
		{"float quota", transformAPIKeyUpdateBody, `{"quota_micros":1.5}`},
		{"string quota", transformAPIKeyUpdateBody, `{"quota_micros":"10"}`},
		{"negative quota", transformAPIKeyUpdateBody, `{"quota_micros":-1}`},
		{"null non-nullable quota", transformAPIKeyUpdateBody, `{"quota_micros":null}`},
		{"amount zero", transformAmountRequiredBody, `{"amount_micros":0}`},
		{"amount missing", transformAmountRequiredBody, `{}`},
		{"amount overflow", transformAmountRequiredBody, `{"amount_micros":99999999999999999}`},
		{"plan create missing price", transformPaymentPlanCreateBody, `{"name":"x"}`},
		{"payment config negative", transformPaymentConfigBody, `{"min_amount_micros":-5}`},
		{"payment config invalid bonus mode", transformPaymentConfigBody, `{"recharge_bonus_mode":"free"}`},
		{"payment config discount 100", transformPaymentConfigBody, `{"recharge_bonus_mode":"discount","recharge_bonus_tiers":[{"min_amount_micros":10000000,"bonus_percent":100}]}`},
		{"payment config dup tier min", transformPaymentConfigBody, `{"recharge_bonus_tiers":[{"min_amount_micros":10000000,"bonus_percent":5},{"min_amount_micros":10000000,"bonus_percent":10}]}`},
		{"payment config float percent", transformPaymentConfigBody, `{"recharge_bonus_tiers":[{"min_amount_micros":10000000,"bonus_percent":5.5}]}`},
		{"payment config unknown tier key", transformPaymentConfigBody, `{"recharge_bonus_tiers":[{"min_amount_micros":10000000,"bonus_percent":5,"extra":1}]}`},
		{"redeem balance with quantity", transformRedeemWriteBody, `{"type":"balance","value_micros":1000000,"quantity":1}`},
		{"redeem balance zero", transformRedeemWriteBody, `{"type":"balance","value_micros":0}`},
		{"redeem balance float", transformRedeemWriteBody, `{"type":"balance","value_micros":1.2}`},
		{"redeem concurrency with value_micros", transformRedeemWriteBody, `{"type":"concurrency","value_micros":1000000}`},
		{"redeem concurrency float quantity", transformRedeemWriteBody, `{"type":"concurrency","quantity":1.5}`},
		{"redeem concurrency missing quantity", transformRedeemWriteBody, `{"type":"concurrency"}`},
		{"redeem missing type", transformRedeemWriteBody, `{"value_micros":1000000}`},
		{"promo create zero", transformPromoCreateBody, `{"bonus_amount_micros":0}`},
		{"promo create missing", transformPromoCreateBody, `{}`},
		{"account extra non-object", transformAccountWriteBody, `{"extra":123}`},
		{"account extra float limit", transformAccountWriteBody, `{"extra":{"daily_quota_micros":1.5}}`},
		{"group write negative", transformGroupWriteBody, `{"daily_limit_micros":-1}`},
		{"platform quotas missing", transformPlatformQuotasBody, `{}`},
		{"platform quotas null entry", transformPlatformQuotasBody, `{"quotas":[null]}`},
		{"platform quotas float entry", transformPlatformQuotasBody, `{"quotas":[{"daily_limit_micros":1.5}]}`},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			out, err := tc.fn([]byte(tc.body))
			if err == nil {
				t.Fatalf("expected error for %s, got %s", tc.body, out)
			}
			if !strings.Contains(err.Error(), ErrCodeInvalidBody) {
				t.Fatalf("expected %s error, got %v", ErrCodeInvalidBody, err)
			}
		})
	}
}
