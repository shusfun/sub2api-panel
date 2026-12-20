package sitecall

import (
	"encoding/json"
	"errors"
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
