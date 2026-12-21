package sitecall

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestMapSettingsDropsUnregisteredFields(t *testing.T) {
	raw := json.RawMessage(`{
		"code": 0,
		"message": "success",
		"data": {
			"site_name": "Alpha Gate",
			"site_subtitle": "Fast relay",
			"site_logo": "https://example.com/logo.png",
			"registration_enabled": true,
			"email_verify_enabled": false,
			"promo_code_enabled": true,
			"password_reset_enabled": true,
			"invitation_code_enabled": false,
			"totp_enabled": true,
			"passkey_enabled": true,
			"step_up_enabled": true,
			"default_concurrency": 5,
			"default_balance": 12.345678,
			"frontend_url": "https://alpha.example.com",
			"audit_log_retention_days": 90,
			"smtp_username": "LEAKED_SMTP_USER",
			"smtp_password": "LEAKED_SMTP_PASSWORD",
			"admin_api_key": "LEAKED_ADMIN_KEY",
			"turnstile_secret_key": "LEAKED_TURNSTILE"
		}
	}`)

	view, err := MapAs[SiteSettingsView](DefaultRegistry(), "settings.get", raw)
	if err != nil {
		t.Fatalf("map settings failed: %v", err)
	}
	if view.SiteName != "Alpha Gate" || !view.RegistrationEnabled || view.DefaultConcurrency != 5 {
		t.Fatalf("unexpected mapped settings: %+v", view)
	}
	if view.DefaultBalanceMicros == nil || *view.DefaultBalanceMicros != 12_345_678 {
		t.Fatalf("expected exact default_balance_micros=12345678, got %v", view.DefaultBalanceMicros)
	}
	encoded, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	out := string(encoded)
	for _, secret := range []string{"LEAKED_SMTP_USER", "LEAKED_SMTP_PASSWORD", "LEAKED_ADMIN_KEY", "LEAKED_TURNSTILE", "smtp_username", "admin_api_key"} {
		if strings.Contains(out, secret) {
			t.Errorf("unregistered field %q leaked into mapped JSON: %s", secret, out)
		}
	}
}

func TestMapSettingsNullBalanceAndErrors(t *testing.T) {
	// Absent default_balance stays nil (unknown), never fabricated as 0.
	raw := json.RawMessage(`{"code":0,"message":"success","data":{"site_name":"Beta"}}`)
	view, err := MapAs[SiteSettingsView](DefaultRegistry(), "settings.get", raw)
	if err != nil {
		t.Fatal(err)
	}
	if view.DefaultBalanceMicros != nil {
		t.Fatalf("expected nil default_balance_micros when absent, got %d", *view.DefaultBalanceMicros)
	}

	// Unregistered endpoint fails closed.
	if _, err := Map("unknown.endpoint", raw); !errors.Is(err, ErrNoMapper) {
		t.Fatalf("expected ErrNoMapper, got %v", err)
	}

	// Non-zero official envelope code rejected.
	errRaw := json.RawMessage(`{"code":500,"message":"secret db err","data":null}`)
	if _, err := Map("settings.get", errRaw); !errors.Is(err, ErrUpstreamEnvelope) {
		t.Fatalf("expected ErrUpstreamEnvelope, got %v", err)
	}

	// Health mapper discards unknown fields.
	hView, err := MapAs[SiteHealthView](DefaultRegistry(), "health.get", json.RawMessage(`{"status":"ok","internal_debug":"LEAKED"}`))
	if err != nil || hView.Status != "ok" {
		t.Fatalf("unexpected health view: %+v err=%v", hView, err)
	}
	hBytes, _ := json.Marshal(hView)
	if strings.Contains(string(hBytes), "LEAKED") {
		t.Fatalf("unregistered health field leaked: %s", string(hBytes))
	}
}

func TestDecimalToMicros(t *testing.T) {
	cases := []struct {
		in   string
		want int64
	}{
		{"0", 0},
		{"1", 1_000_000},
		{"0.5", 500_000},
		{"0.000001", 1},
		{"19.99", 19_990_000},
		{"-2.25", -2_250_000},
		{"3.1415929", 3_141_592},
	}
	for _, tc := range cases {
		got, err := DecimalToMicros(json.Number(tc.in))
		if err != nil || got == nil || *got != tc.want {
			t.Errorf("DecimalToMicros(%q) = (%v, %v), want %d", tc.in, got, err, tc.want)
		}
	}
	if _, err := DecimalToMicros(json.Number("1e5")); !errors.Is(err, ErrInvalidPayload) {
		t.Fatalf("expected scientific notation rejected, got %v", err)
	}
}

func TestFloatPtrToMicrosAndUserMappers(t *testing.T) {
	if got, err := FloatPtrToMicros(nil); err != nil || got != nil {
		t.Fatalf("expected (nil, nil), got (%v, %v)", got, err)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e14, -1e14} {
		v := bad
		if _, err := FloatPtrToMicros(&v); !errors.Is(err, ErrInvalidPayload) {
			t.Errorf("FloatPtrToMicros(%v) expected ErrInvalidPayload, got %v", bad, err)
		}
	}
	pos := 12.345678
	if got, err := FloatPtrToMicros(&pos); err != nil || got == nil || *got != 12_345_678 {
		t.Fatalf("unexpected positive micros: %v err=%v", got, err)
	}
	neg := -1.25
	if got, err := FloatPtrToMicros(&neg); err != nil || got == nil || *got != -1_250_000 {
		t.Fatalf("unexpected negative micros: %v err=%v", got, err)
	}

	// AdminUserView omits legacy float balance field.
	userRaw := json.RawMessage(`{"code":0,"data":{"id":7,"email":"alice@example.com","role":"user","status":"active","balance":12.345678,"frozen_balance":1.25,"total_recharged":100}}`)
	uView, err := MapAs[AdminUserView](DefaultRegistry(), "users.get", userRaw)
	if err != nil {
		t.Fatalf("users.get map failed: %v", err)
	}
	uBytes, _ := json.Marshal(uView)
	if strings.Contains(string(uBytes), `"balance":`) {
		t.Fatalf("AdminUserView leaked float balance: %s", uBytes)
	}
	if uView.BalanceMicros == nil || *uView.BalanceMicros != 12_345_678 ||
		uView.FrozenBalanceMicros == nil || *uView.FrozenBalanceMicros != 1_250_000 ||
		uView.TotalRechargedMicros == nil || *uView.TotalRechargedMicros != 100_000_000 {
		t.Fatalf("unexpected AdminUserView micros: %+v", uView)
	}

	// BalanceHistoryItemView maps balance -> value_micros and concurrency -> quantity.
	histRaw := json.RawMessage(`{"code":0,"data":{"items":[
		{"id":1,"type":"admin_balance","value":50.25,"status":"used","notes":"topup","used_at":null,"created_at":"2026-12-20T00:00:00Z"},
		{"id":2,"type":"admin_concurrency","value":5,"status":"used","notes":"bump","used_at":null,"created_at":"2026-12-20T00:00:00Z"}
	],"pages":1,"total":2}}`)
	histPage, err := MapAs[PageView[BalanceHistoryItemView]](DefaultRegistry(), "users.balance.history", histRaw)
	if err != nil || len(histPage.Items) != 2 {
		t.Fatalf("users.balance.history map failed: %+v err=%v", histPage, err)
	}
	if histPage.Items[0].ValueMicros == nil || *histPage.Items[0].ValueMicros != 50_250_000 || histPage.Items[0].Quantity != nil {
		t.Fatalf("unexpected balance history item[0]: %+v", histPage.Items[0])
	}
	if histPage.Items[1].Quantity == nil || *histPage.Items[1].Quantity != 5 || histPage.Items[1].ValueMicros != nil {
		t.Fatalf("unexpected concurrency history item[1]: %+v", histPage.Items[1])
	}
	histBytes, _ := json.Marshal(histPage)
	if strings.Contains(string(histBytes), `"value":`) {
		t.Fatalf("BalanceHistoryItemView leaked float value: %s", histBytes)
	}
}

func TestMapOpsAlertTypedFiltersAndDimensions(t *testing.T) {
	ruleRaw := json.RawMessage(`{
		"code": 0,
		"data": [{
			"id": 1,
			"name": "上游 429 激增",
			"enabled": true,
			"metric_type": "upstream_error_rate",
			"operator": ">",
			"threshold": 5,
			"window_minutes": 5,
			"sustained_minutes": 1,
			"severity": "warning",
			"cooldown_minutes": 30,
			"notify_email": true,
			"filters": {"platform": "openai", "group_id": 7, "secret_token": "LEAKED"}
		}]
	}`)
	rules, err := MapAs[[]OpsAlertRuleView](DefaultRegistry(), "observe.ops.alert_rules.list", ruleRaw)
	if err != nil || len(rules) != 1 || rules[0].Filters == nil {
		t.Fatalf("unexpected alert rules: %+v err=%v", rules, err)
	}
	if rules[0].Filters.Platform != "openai" || rules[0].Filters.GroupID == nil || *rules[0].Filters.GroupID != 7 {
		t.Fatalf("unexpected alert rule filters: %+v", rules[0].Filters)
	}
	ruleBytes, _ := json.Marshal(rules[0])
	if strings.Contains(string(ruleBytes), "LEAKED") || strings.Contains(string(ruleBytes), "secret_token") {
		t.Fatalf("unknown filter field leaked: %s", string(ruleBytes))
	}

	eventRaw := json.RawMessage(`{
		"code": 0,
		"data": [{
			"id": 31,
			"rule_id": 1,
			"severity": "warning",
			"status": "firing",
			"title": "上游 429",
			"description": "触发预警",
			"metric_value": 6.2,
			"threshold_value": 5.0,
			"dimensions": {"platform": "openai", "group_id": 7, "error_code": "429", "api_key": "LEAKED"},
			"fired_at": "2026-11-21T11:56:00Z",
			"resolved_at": null,
			"email_sent": false,
			"created_at": "2026-11-21T11:56:00Z"
		}]
	}`)
	events, err := MapAs[[]OpsAlertEventView](DefaultRegistry(), "observe.ops.alert_events.list", eventRaw)
	if err != nil || len(events) != 1 || events[0].Dimensions == nil {
		t.Fatalf("unexpected alert events: %+v err=%v", events, err)
	}
	if events[0].Dimensions.Platform != "openai" || events[0].Dimensions.ErrorCode != "429" {
		t.Fatalf("unexpected alert event dimensions: %+v", events[0].Dimensions)
	}
	eventBytes, _ := json.Marshal(events[0])
	if strings.Contains(string(eventBytes), "LEAKED") || strings.Contains(string(eventBytes), "api_key") {
		t.Fatalf("unknown dimension field leaked: %s", string(eventBytes))
	}
}

func TestMapPoolBatchCreateProxyDataAndOAuthStripSecrets(t *testing.T) {
	// batch_create redacts raw error messages containing upstream secrets.
	bRaw := json.RawMessage(`{"code":0,"data":{"success":1,"failed":1,"results":[{"name":"OK","id":12,"success":true},{"name":"Bad","success":false,"error":"upstream rejected api_key=sk-SECRET-KEY-999"}]}}`)
	bView, err := MapAs[PoolAccountBatchCreateView](DefaultRegistry(), "pool.account.batch_create", bRaw)
	if err != nil || bView.Success != 1 || bView.Failed != 1 || len(bView.Results) != 2 {
		t.Fatalf("unexpected batch_create view: %+v err=%v", bView, err)
	}
	bBytes, _ := json.Marshal(bView)
	if strings.Contains(string(bBytes), "sk-SECRET-KEY-999") {
		t.Fatalf("batch_create leaked raw error secret: %s", bBytes)
	}
	if bView.Results[1].Error != "create_failed" {
		t.Fatalf("expected sanitized error code create_failed, got %q", bView.Results[1].Error)
	}

	// proxies.data_export strips username, password, proxy_key and keeps has_auth.
	peRaw := json.RawMessage(`{"code":0,"data":{"exported_at":"2026-12-21T00:00:00Z","proxies":[{"proxy_key":"socks5://user:pass@1.2.3.4:1080","name":"SG","protocol":"socks5","host":"1.2.3.4","port":1080,"username":"u-secret","password":"p-secret","status":"active","expiry_warn_days":7}]}}`)
	peView, err := MapAs[PoolProxyExportView](DefaultRegistry(), "pool.proxies.data_export", peRaw)
	if err != nil || len(peView.Proxies) != 1 || !peView.Proxies[0].HasAuth {
		t.Fatalf("unexpected proxies.data_export view: %+v err=%v", peView, err)
	}
	peBytes, _ := json.Marshal(peView)
	for _, secret := range []string{"u-secret", "p-secret", "user:pass", "proxy_key", "username", "password"} {
		if strings.Contains(string(peBytes), secret) {
			t.Fatalf("proxies.data_export leaked %q: %s", secret, peBytes)
		}
	}

	// proxies.data_import drops proxy_key and redacts raw error messages.
	piRaw := json.RawMessage(`{"code":0,"data":{"proxy_created":1,"proxy_reused":2,"proxy_failed":1,"errors":[{"kind":"proxy","name":"BadProxy","proxy_key":"http://u:p@9.9.9.9:80","message":"dial failed with password=RAW_PWD_XYZ"}]}}`)
	piView, err := MapAs[PoolProxyImportView](DefaultRegistry(), "pool.proxies.data_import", piRaw)
	if err != nil || piView.Created != 1 || piView.Reused != 2 || piView.Failed != 1 {
		t.Fatalf("unexpected proxies.data_import view: %+v err=%v", piView, err)
	}
	piBytes, _ := json.Marshal(piView)
	for _, secret := range []string{"RAW_PWD_XYZ", "u:p@9.9.9.9", "proxy_key"} {
		if strings.Contains(string(piBytes), secret) {
			t.Fatalf("proxies.data_import leaked %q: %s", secret, piBytes)
		}
	}

	// OAuth complete & cookie auth strip raw upstream tokens.
	oRaw := json.RawMessage(`{"code":0,"data":{"id":8,"name":"OAI-OAuth","platform":"openai","type":"oauth","status":"active","schedulable":true,"credentials":{"access_token":"TOK-ACCESS-DROP","refresh_token":"TOK-REFRESH-DROP","id_token":"TOK-ID-DROP"}}}`)
	for _, epID := range []string{"pool.oauth.complete.openai", "pool.oauth.cookie_auth.anthropic"} {
		view, err := MapAs[PoolAccountView](DefaultRegistry(), epID, oRaw)
		if err != nil || view.ID != 8 {
			t.Fatalf("%s map failed: %+v err=%v", epID, view, err)
		}
		rawOut, _ := json.Marshal(view)
		for _, tok := range []string{"TOK-ACCESS-DROP", "TOK-REFRESH-DROP", "TOK-ID-DROP"} {
			if strings.Contains(string(rawOut), tok) {
				t.Fatalf("%s leaked token %q: %s", epID, tok, rawOut)
			}
		}
	}
}

func TestSplitRedeemValueAndMaskedTypes(t *testing.T) {
	raw := json.RawMessage(`{"code":0,"data":{"items":[
		{"id":1,"code":"CODE-ADMIN-BAL-1234","type":"admin_balance","value":20.5,"status":"used","created_at":"2026-12-20T00:00:00Z"},
		{"id":2,"code":"CODE-AFF-BAL-5678","type":"affiliate_balance","value":12.34,"status":"used","created_at":"2026-12-20T00:00:00Z"},
		{"id":3,"code":"CODE-PAY-BAL-9999","type":"payment_balance","value":100,"status":"used","created_at":"2026-12-20T00:00:00Z"},
		{"id":4,"code":"CODE-ADMIN-CON-1111","type":"admin_concurrency","value":5,"status":"used","created_at":"2026-12-20T00:00:00Z"},
		{"id":5,"code":"CODE-PAY-SUB-2222","type":"payment_subscription","value":30,"validity_days":30,"status":"used","created_at":"2026-12-20T00:00:00Z"},
		{"id":6,"code":"CODE-INV-3333","type":"invitation","value":0,"status":"used","created_at":"2026-12-20T00:00:00Z"}
	],"pages":1,"total":6}}`)
	page, err := MapAs[PageView[MaskedRedeemCodeView]](DefaultRegistry(), "redeem.list", raw)
	if err != nil || len(page.Items) != 6 {
		t.Fatalf("redeem.list map failed: %+v err=%v", page, err)
	}
	wantMicros := map[int]int64{0: 20_500_000, 1: 12_340_000, 2: 100_000_000}
	for idx, want := range wantMicros {
		it := page.Items[idx]
		if it.ValueMicros == nil || *it.ValueMicros != want || it.Quantity != nil {
			t.Fatalf("item %d (%s) expected value_micros=%d nil qty, got %+v", idx, it.Type, want, it)
		}
	}
	wantQty := map[int]int64{3: 5, 4: 30, 5: 0}
	for idx, want := range wantQty {
		it := page.Items[idx]
		if it.Quantity == nil || *it.Quantity != want || it.ValueMicros != nil {
			t.Fatalf("item %d (%s) expected qty=%d nil value_micros, got %+v", idx, it.Type, want, it)
		}
	}
	// Non-finite concurrency value must be rejected.
	if _, _, err := splitRedeemValue("admin_concurrency", math.NaN()); err == nil {
		t.Fatal("expected NaN admin_concurrency to fail")
	}
	if _, _, err := splitRedeemValue("admin_concurrency", math.Inf(1)); err == nil {
		t.Fatal("expected +Inf admin_concurrency to fail")
	}
}
