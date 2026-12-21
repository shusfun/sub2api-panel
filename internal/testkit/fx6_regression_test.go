package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"sub2api-panel/internal/platform/pgtest"
)

func TestPreviewUsersListAndDetailParity(t *testing.T) {
	scopedURL, _ := pgtest.IsolatedSchema(t, "fx6_user_parity")
	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL)
	f.applyDefaultPreviewSeed(true)
	if err := seedFleetPreview(context.Background(), f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seedFleetPreview: %v", err)
	}
	if _, _, err := f.startPreviewGates(t, context.Background()); err != nil {
		t.Fatalf("startPreviewGates: %v", err)
	}

	admin := operatorBrowser(t, f.app, "admin@example.test")

	// Check /fleet/users snapshot rows match /admin/users/{id}?site_key=... Gate detail for all online sites.
	fleetRes := admin.request(http.MethodGet, "/fleet/users?page=1", "")
	checkResponse(t, fleetRes, http.StatusOK)
	var fleetPage struct {
		Items []struct {
			SiteKey       string `json:"site_key"`
			UserID        string `json:"user_id"`
			Email         string `json:"email"`
			BalanceMicros int64  `json:"balance_micros"`
		} `json:"items"`
	}
	if err := json.Unmarshal(fleetRes.Body.Bytes(), &fleetPage); err != nil {
		t.Fatalf("decode /fleet/users: %v (%s)", err, fleetRes.Body.String())
	}
	if len(fleetPage.Items) == 0 {
		t.Fatal("expected seeded users in /fleet/users")
	}

	checked := 0
	for _, row := range fleetPage.Items {
		if row.SiteKey == previewOfflineSiteKey {
			continue
		}
		detailRes := admin.request(http.MethodGet, withSiteKey(fmt.Sprintf("/admin/users/%s", row.UserID), row.SiteKey), "")
		checkResponse(t, detailRes, http.StatusOK)
		var detail struct {
			SiteKey       string `json:"site_key"`
			ID            int64  `json:"id"`
			Email         string `json:"email"`
			BalanceMicros *int64 `json:"balance_micros"`
		}
		if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode detail %s/%s: %v (%s)", row.SiteKey, row.UserID, err, detailRes.Body.String())
		}
		if detail.Email != row.Email {
			t.Fatalf("email mismatch for (%s, %s): list=%q detail=%q", row.SiteKey, row.UserID, row.Email, detail.Email)
		}
		if detail.BalanceMicros == nil || *detail.BalanceMicros != row.BalanceMicros {
			t.Fatalf("balance mismatch for (%s, %s): list=%d detail=%v", row.SiteKey, row.UserID, row.BalanceMicros, detail.BalanceMicros)
		}
		checked++
	}
	if checked < 5 {
		t.Fatalf("expected at least 5 online (site, user) pairs checked, got %d", checked)
	}

	// Also confirm /admin/users?site_key=... matches /admin/users/{id}?site_key=...
	for _, siteKey := range []string{"site-caowo", "site-hk-01", "site-sg-02"} {
		listRes := admin.request(http.MethodGet, withSiteKey("/admin/users", siteKey), "")
		checkResponse(t, listRes, http.StatusOK)
		var listPage struct {
			Items []struct {
				ID            int64  `json:"id"`
				Email         string `json:"email"`
				BalanceMicros *int64 `json:"balance_micros"`
			} `json:"items"`
		}
		if err := json.Unmarshal(listRes.Body.Bytes(), &listPage); err != nil {
			t.Fatalf("decode /admin/users %s: %v", siteKey, err)
		}
		for _, item := range listPage.Items {
			detailRes := admin.request(http.MethodGet, withSiteKey(fmt.Sprintf("/admin/users/%d", item.ID), siteKey), "")
			checkResponse(t, detailRes, http.StatusOK)
			var detail struct {
				Email         string `json:"email"`
				BalanceMicros *int64 `json:"balance_micros"`
			}
			if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
				t.Fatalf("decode detail %s/%d: %v", siteKey, item.ID, err)
			}
			if detail.Email != item.Email {
				t.Fatalf("admin list/detail email mismatch for (%s, %d): list=%q detail=%q", siteKey, item.ID, item.Email, detail.Email)
			}
			if item.BalanceMicros == nil || detail.BalanceMicros == nil || *item.BalanceMicros != *detail.BalanceMicros {
				var lv, dv int64
				if item.BalanceMicros != nil {
					lv = *item.BalanceMicros
				}
				if detail.BalanceMicros != nil {
					dv = *detail.BalanceMicros
				}
				t.Fatalf("admin list/detail balance mismatch for (%s, %d): list=%d (nil=%v) detail=%d (nil=%v)", siteKey, item.ID, lv, item.BalanceMicros == nil, dv, detail.BalanceMicros == nil)
			}
		}
	}

	// Verify stateful balance adjustment is isolated per site and readable via detail.
	adjRes := admin.request(http.MethodPost, withSiteKey("/admin/users/2/balance", "site-caowo"), `{"operation":"add","source":"gift","balance_micros":2500000}`)
	checkResponse(t, adjRes, http.StatusOK)
	afterCaowo := admin.expect(http.MethodGet, withSiteKey("/admin/users/2", "site-caowo"), "", http.StatusOK)
	if afterCaowo["balance_micros"] != float64(642_500_000) {
		t.Fatalf("expected site-caowo user 2 balance 642500000 after add, got %#v", afterCaowo["balance_micros"])
	}
	afterHK := admin.expect(http.MethodGet, withSiteKey("/admin/users/2", "site-hk-01"), "", http.StatusOK)
	if afterHK["balance_micros"] != float64(310_250_000) {
		t.Fatalf("expected site-hk-01 user 2 balance unchanged at 310250000, got %#v", afterHK["balance_micros"])
	}
}
