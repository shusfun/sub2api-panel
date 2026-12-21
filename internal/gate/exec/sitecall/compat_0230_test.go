package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCompat0230Allowlists(t *testing.T) {
	r := DefaultRegistry()

	bodyCases := []struct {
		id     string
		input  string
		wantIn []string
		wantNo []string
	}{
		{
			id:     "pool.account.create",
			input:  `{"name":"a","platform":"openai","type":"apikey","upstream_billing_group_sync_enabled":true,"unknown_0230_field":true}`,
			wantIn: []string{`"upstream_billing_group_sync_enabled":true`},
			wantNo: []string{`"unknown_0230_field"`},
		},
		{
			id:     "pool.account.update",
			input:  `{"upstream_billing_group_sync_enabled":false,"unknown_0230_field":1}`,
			wantIn: []string{`"upstream_billing_group_sync_enabled":false`},
			wantNo: []string{`"unknown_0230_field"`},
		},
		{
			id:     "pool.account.upstream_billing_group_preview",
			input:  `{"platform":"openai","base_url":"https://api.example.com","api_key":"sk-test","proxy_id":1,"extra_unknown":"x"}`,
			wantIn: []string{`"platform":"openai"`, `"base_url":"https://api.example.com"`, `"api_key":"sk-test"`, `"proxy_id":1`},
			wantNo: []string{`"extra_unknown"`},
		},
		{
			id:     "system.risk.config.update",
			input:  `{"enabled":true,"excluded_account_ids":[1,2],"unknown_field":1}`,
			wantIn: []string{`"excluded_account_ids":[1,2]`},
			wantNo: []string{`"unknown_field"`},
		},
		{
			id:     "payment.config.update",
			input:  `{"recharge_bonus_mode":"bonus","recharge_bonus_notice":"promo","recharge_bonus_tiers":[{"min_amount_micros":10000000,"bonus_percent":10}],"recharge_bonus_unknown":true}`,
			wantIn: []string{`"recharge_bonus_mode":"bonus"`, `"recharge_bonus_notice":"promo"`, `"recharge_bonus_tiers"`},
			wantNo: []string{`"recharge_bonus_unknown"`},
		},
	}

	for _, tc := range bodyCases {
		t.Run("body/"+tc.id, func(t *testing.T) {
			compiled, ok := r.endpoints[tc.id]
			if !ok {
				t.Fatalf("endpoint %s not registered", tc.id)
			}
			got, err := compiled.filterBody(json.RawMessage(tc.input))
			if err != nil {
				t.Fatalf("filterBody error: %v", err)
			}
			s := string(got)
			for _, sub := range tc.wantIn {
				if !strings.Contains(s, sub) {
					t.Fatalf("expected %s to contain %s", s, sub)
				}
			}
			for _, sub := range tc.wantNo {
				if strings.Contains(s, sub) {
					t.Fatalf("expected %s to strip unknown field %s", s, sub)
				}
			}
		})
	}

	t.Run("query/system.risk.accounts.search", func(t *testing.T) {
		compiled, ok := r.endpoints["system.risk.accounts.search"]
		if !ok {
			t.Fatalf("endpoint system.risk.accounts.search not registered")
		}
		q := compiled.filterQuery(map[string]string{
			"search":     "openai",
			"all_groups": "true",
			"group_ids":  "1,2",
			"limit":      "20",
			"bad_param":  "drop_me",
		})
		for _, want := range []string{"search=openai", "all_groups=true", "group_ids=1%2C2", "limit=20"} {
			if !strings.Contains(q, want) {
				t.Fatalf("expected query %q to contain %q", q, want)
			}
		}
		if strings.Contains(q, "bad_param") {
			t.Fatalf("expected query %q to strip bad_param", q)
		}
	})
}
