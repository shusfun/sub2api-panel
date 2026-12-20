package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMapSystemObserveSecretStrippingAndMasking(t *testing.T) {
	reg := DefaultRegistry()

	t.Run("main settings strips secrets and unknown fields", func(t *testing.T) {
		raw := json.RawMessage(`{
			"code": 0,
			"data": {
				"site_name": "Alpha",
				"smtp_password": "SUPER_SECRET_SMTP_PASSWORD",
				"smtp_password_configured": true,
				"admin_api_key": "SUPER_SECRET_ADMIN_KEY",
				"turnstile_secret_key": "SECRET_TURNSTILE",
				"unknown_field": "LEAKED"
			}
		}`)
		view, err := MapAs[SettingsMapView](reg, "system.settings.get", raw)
		if err != nil {
			t.Fatalf("system.settings.get map failed: %v", err)
		}
		if _, ok := view["site_name"]; !ok {
			t.Fatalf("expected site_name in view")
		}
		if _, ok := view["smtp_password_configured"]; !ok {
			t.Fatalf("expected smtp_password_configured in view")
		}
		for _, forbidden := range []string{"smtp_password", "admin_api_key", "turnstile_secret_key", "unknown_field"} {
			if _, leaked := view[forbidden]; leaked {
				t.Fatalf("forbidden field %q leaked in settings view", forbidden)
			}
		}
	})

	t.Run("web_search strips provider api_key", func(t *testing.T) {
		raw := json.RawMessage(`{
			"code": 0,
			"data": {
				"enabled": true,
				"providers": [
					{"type": "brave", "api_key": "BSA-SECRET", "api_key_configured": true, "quota_limit": 100}
				]
			}
		}`)
		view, err := MapAs[SettingsMapView](reg, "system.settings.web_search.get", raw)
		if err != nil {
			t.Fatalf("system.settings.web_search.get map failed: %v", err)
		}
		if strings.Contains(string(view["providers"]), "BSA-SECRET") {
			t.Fatalf("provider secret leaked: %s", string(view["providers"]))
		}
	})

	t.Run("promo code list masks plaintext while create preserves it", func(t *testing.T) {
		listRaw := json.RawMessage(`{
			"code": 0,
			"data": {
				"items": [
					{"id": 1, "code": "PROMO-LONG-5678", "bonus_amount": 5, "max_uses": 10, "used_count": 1, "status": "active"},
					{"id": 2, "code": "SHORT8", "bonus_amount": 2, "max_uses": 5, "used_count": 0, "status": "active"}
				],
				"total": 2,
				"pages": 1
			}
		}`)
		page, err := MapAs[OfficialPageView[PromoListRowView]](reg, "system.promo_codes.list", listRaw)
		if err != nil {
			t.Fatalf("promo_codes.list map failed: %v", err)
		}
		if len(page.Items) != 2 || page.Items[0].Code != "••••••••5678" || page.Items[1].Code != "••••••••" {
			t.Fatalf("unexpected masked codes: %+v", page.Items)
		}

		createRaw := json.RawMessage(`{"code":0,"data":{"id":3,"code":"PROMO-NEW-9999"}}`)
		created, err := MapAs[PromoCreatedView](reg, "system.promo_codes.create", createRaw)
		if err != nil || created.Code != "PROMO-NEW-9999" {
			t.Fatalf("expected plaintext created code, got %+v err=%v", created, err)
		}
	})
}
