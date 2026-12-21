package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"sub2api-panel/internal/platform/pgtest"
)

func TestPreviewAccountsListDetailAndQuotaParity(t *testing.T) {
	scopedURL, _ := pgtest.IsolatedSchema(t, "fx7_account_parity")
	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL)
	f.applyDefaultPreviewSeed(true)
	if err := seedFleetPreview(context.Background(), f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seedFleetPreview: %v", err)
	}
	if _, _, err := f.startPreviewGates(t, context.Background()); err != nil {
		t.Fatalf("startPreviewGates: %v", err)
	}

	admin := operatorBrowser(t, f.app, "admin@example.test")
	onlineSites := []string{"site-caowo", "site-hk-01", "site-sg-02"}
	checked := 0
	for _, siteKey := range onlineSites {
		for _, query := range []string{"/admin/accounts", "/admin/accounts?sort_by=activity"} {
			listRes := admin.request(http.MethodGet, withSiteKey(query, siteKey), "")
			checkResponse(t, listRes, http.StatusOK)
			var page struct {
				Items []struct {
					ID       int64  `json:"id"`
					Name     string `json:"name"`
					Platform string `json:"platform"`
					Type     string `json:"type"`
					Status   string `json:"status"`
				} `json:"items"`
			}
			if err := json.Unmarshal(listRes.Body.Bytes(), &page); err != nil {
				t.Fatalf("decode %s %s: %v (%s)", siteKey, query, err, listRes.Body.String())
			}
			if len(page.Items) == 0 {
				t.Fatalf("expected accounts for %s %s", siteKey, query)
			}
			for _, row := range page.Items {
				detailRes := admin.request(http.MethodGet, withSiteKey(fmt.Sprintf("/admin/accounts/%d", row.ID), siteKey), "")
				checkResponse(t, detailRes, http.StatusOK)
				var detail struct {
					ID       int64  `json:"id"`
					Name     string `json:"name"`
					Platform string `json:"platform"`
					Type     string `json:"type"`
					Status   string `json:"status"`
				}
				if err := json.Unmarshal(detailRes.Body.Bytes(), &detail); err != nil {
					t.Fatalf("decode account detail %s/%d: %v (%s)", siteKey, row.ID, err, detailRes.Body.String())
				}
				if detail.ID != row.ID || detail.Name != row.Name || detail.Platform != row.Platform || detail.Type != row.Type || detail.Status != row.Status {
					t.Fatalf("account mismatch for (%s, %d) from %s: list=%+v detail=%+v", siteKey, row.ID, query, row, detail)
				}
				quotaRes := admin.request(http.MethodGet, withSiteKey(fmt.Sprintf("/admin/accounts/%d/quota", row.ID), siteKey), "")
				checkResponse(t, quotaRes, http.StatusOK)
				checked++
			}
		}
	}
	if checked < 10 {
		t.Fatalf("expected at least 10 account detail+quota checks across online sites, got %d", checked)
	}
}

func TestPreviewPaymentAndAffiliateWithdrawMocks(t *testing.T) {
	scopedURL, _ := pgtest.IsolatedSchema(t, "fx7_payment_aff")
	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL)
	f.applyDefaultPreviewSeed(true)
	if err := seedFleetPreview(context.Background(), f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seedFleetPreview: %v", err)
	}
	if _, _, err := f.startPreviewGates(t, context.Background()); err != nil {
		t.Fatalf("startPreviewGates: %v", err)
	}

	admin := operatorBrowser(t, f.app, "admin@example.test")

	// 1. Payment providers list (secrets must be stripped).
	provRes := admin.request(http.MethodGet, withSiteKey("/admin/payment/providers", previewSingleSiteKey), "")
	checkResponse(t, provRes, http.StatusOK)
	if strings.Contains(provRes.Body.String(), fixtureLeak) {
		t.Fatalf("payment providers leaked secret: %s", provRes.Body.String())
	}
	var providers []map[string]any
	if err := json.Unmarshal(provRes.Body.Bytes(), &providers); err != nil || len(providers) == 0 {
		t.Fatalf("expected payment providers, got err=%v body=%s", err, provRes.Body.String())
	}

	// 2. Payment config GET -> PUT -> GET round-trip.
	cfgBefore := admin.expect(http.MethodGet, withSiteKey("/admin/payment/config", previewSingleSiteKey), "", http.StatusOK)
	if cfgBefore["min_amount_micros"] != float64(1_000_000) || cfgBefore["max_amount_micros"] != float64(1_000_000_000) {
		t.Fatalf("unexpected initial payment config: %#v", cfgBefore)
	}
	admin.expect(http.MethodPut, withSiteKey("/admin/payment/config", previewSingleSiteKey),
		`{"enabled":false,"min_amount_micros":500000,"max_amount_micros":250000000,"daily_limit_micros":900000000,"order_timeout_minutes":45}`, http.StatusOK)
	cfgAfter := admin.expect(http.MethodGet, withSiteKey("/admin/payment/config", previewSingleSiteKey), "", http.StatusOK)
	if cfgAfter["enabled"] != false || cfgAfter["min_amount_micros"] != float64(500_000) ||
		cfgAfter["max_amount_micros"] != float64(250_000_000) || cfgAfter["daily_limit_micros"] != float64(900_000_000) ||
		cfgAfter["order_timeout_minutes"] != float64(45) {
		t.Fatalf("payment config PUT did not persist: %#v", cfgAfter)
	}

	// 3. Affiliate withdraw deducts available quota and rejects over-withdraw.
	ovBefore := admin.expect(http.MethodGet, withSiteKey("/admin/affiliates/users/2/overview", previewSingleSiteKey), "", http.StatusOK)
	if ovBefore["available_quota_micros"] != float64(3_000_000) {
		t.Fatalf("unexpected initial affiliate quota: %#v", ovBefore)
	}
	wd := admin.expect(http.MethodPost, withSiteKey("/admin/affiliates/users/2/withdraw", previewSingleSiteKey),
		`{"amount_micros":1250000,"operation_id":"fx7-wd-0001"}`, http.StatusOK)
	if wd["amount_micros"] != float64(1_250_000) || wd["available_quota_after_micros"] != float64(1_750_000) {
		t.Fatalf("unexpected withdraw result: %#v", wd)
	}
	ovAfter := admin.expect(http.MethodGet, withSiteKey("/admin/affiliates/users/2/overview", previewSingleSiteKey), "", http.StatusOK)
	if ovAfter["available_quota_micros"] != float64(1_750_000) {
		t.Fatalf("expected affiliate quota 1750000 after withdraw, got %#v", ovAfter)
	}
	overRes := admin.request(http.MethodPost, withSiteKey("/admin/affiliates/users/2/withdraw", previewSingleSiteKey),
		`{"amount_micros":2000000,"operation_id":"fx7-wd-over"}`)
	if overRes.Code == http.StatusOK {
		t.Fatalf("expected over-withdraw to fail, got 200: %s", overRes.Body.String())
	}

	// 4. Payment dashboard maps top_users as a flat credited-wallet micros array even when upstream orders are CNY.
	dashRes := admin.request(http.MethodGet, withSiteKey("/admin/payment/dashboard?days=30", previewSingleSiteKey), "")
	checkResponse(t, dashRes, http.StatusOK)
	if strings.Contains(dashRes.Body.String(), `"CNY"`) || strings.Contains(dashRes.Body.String(), `"currency"`) {
		t.Fatalf("payment dashboard leaked currency key: %s", dashRes.Body.String())
	}
	var dash map[string]any
	if err := json.Unmarshal(dashRes.Body.Bytes(), &dash); err != nil {
		t.Fatalf("decode dashboard: %v (%s)", err, dashRes.Body.String())
	}
	if dash["total_amount_micros"] != float64(19_900_000) || dash["avg_amount_micros"] != float64(19_900_000) ||
		dash["bonus_amount_micros"] != float64(2_000_000) || dash["pay_amount_micros"] != float64(17_900_000) {
		t.Fatalf("expected credited total/avg=19900000, bonus=2000000, pay=17900000 (not pay_amount), got %#v", dash)
	}
	topUsers, ok := dash["top_users"].([]any)
	if !ok || len(topUsers) == 0 {
		t.Fatalf("expected flat top_users array for seeded PAID order #101, got %#v", dash["top_users"])
	}
	firstTop, _ := topUsers[0].(map[string]any)
	if firstTop["amount_micros"] != float64(19_900_000) {
		t.Fatalf("expected top user credited amount_micros=19900000, got %#v", firstTop)
	}

	// 5. Payment order detail omits currency and exposes credited amount, bonus, and gateway pay amount in micros.
	orderRes := admin.request(http.MethodGet, withSiteKey("/admin/payment/orders/101", previewSingleSiteKey), "")
	checkResponse(t, orderRes, http.StatusOK)
	if strings.Contains(orderRes.Body.String(), `"currency"`) {
		t.Fatalf("payment order detail leaked currency: %s", orderRes.Body.String())
	}
	var order map[string]any
	if err := json.Unmarshal(orderRes.Body.Bytes(), &order); err != nil {
		t.Fatalf("decode order detail: %v (%s)", err, orderRes.Body.String())
	}
	if order["amount_micros"] != float64(19_900_000) || order["bonus_amount_micros"] != float64(2_000_000) || order["pay_amount_micros"] != float64(17_900_000) {
		t.Fatalf("unexpected order micros breakdown: %#v", order)
	}
}
