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
