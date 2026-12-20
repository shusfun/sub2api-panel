package testkit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/internal/platform"
)

func TestPreviewLedgerSeedMatchesOnlineSiteAccounts(t *testing.T) {
	baseURL := os.Getenv("PANEL_TEST_DATABASE_URL")
	if baseURL == "" {
		t.Skip("configure PANEL_TEST_DATABASE_URL for PostgreSQL preview ledger seed tests")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	adminDB, err := sql.Open("pgx", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	var randBytes [6]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	schemaName := "preview_ledger_" + hex.EncodeToString(randBytes[:])
	quotedSchema := pgx.Identifier{schemaName}.Sanitize()

	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create temp schema %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if _, err := adminDB.ExecContext(cleanCtx, "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); err != nil {
			t.Errorf("drop temp schema %s: %v", schemaName, err)
		}
	})

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse db url: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	scopedURL := u.String()
	t.Setenv("PANEL_TEST_DATABASE_URL", scopedURL)

	if err := platform.MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("migrate temp schema: %v", err)
	}

	f := setupFixture(t, http.NotFoundHandler(), "http://"+browserFixtureAddr)
	f.panel.Secret = "sub2api-panel-test-preview-ledger-secret-v1"
	f.panel.Sessions = platform.NewSessionsWithStores(f.panel.Database, nil, f.panel.Secret)
	if err := seedFleetPreview(ctx, f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seed fleet preview: %v", err)
	}
	f.applyDefaultPreviewSeed(true)
	seedPreviewLedger(t, f)
	// Re-run seed to verify idempotency and no stale account IDs.
	seedPreviewLedger(t, f)

	db := f.panel.Database
	ledgerRows, err := db.LedgerAccount.Query().Where(ledgeraccount.DeletedAtIsNil()).All(ctx)
	if err != nil {
		t.Fatalf("query ledger_accounts: %v", err)
	}
	if len(ledgerRows) == 0 {
		t.Fatal("expected seeded ledger_accounts, got 0")
	}
	ledgerByID := make(map[int64]string, len(ledgerRows))
	for _, la := range ledgerRows {
		ledgerByID[la.AccountID] = la.Name
	}

	allSites, err := db.Site.Query().All(ctx)
	if err != nil {
		t.Fatalf("query sites: %v", err)
	}
	siteIDByKey := make(map[string]int64, len(allSites))
	siteKeyByAccount := make(map[int64]string)
	for _, s := range allSites {
		siteIDByKey[s.SiteKey] = int64(s.ID)
	}
	saRows, err := db.SiteAccount.Query().All(ctx)
	if err != nil {
		t.Fatalf("query site_accounts: %v", err)
	}
	siteAccountsByKey := make(map[string][]int64)
	siteKeyByID := make(map[int64]string, len(allSites))
	for _, s := range allSites {
		siteKeyByID[int64(s.ID)] = s.SiteKey
	}
	for _, sa := range saRows {
		sk := siteKeyByID[sa.SiteID]
		siteKeyByAccount[sa.AccountID] = sk
		siteAccountsByKey[sk] = append(siteAccountsByKey[sk], sa.AccountID)
	}

	// Every ledger_account must correspond to a real site_accounts row.
	for _, la := range ledgerRows {
		if _, ok := siteKeyByAccount[la.AccountID]; !ok {
			t.Fatalf("ledger_account %d (%q) does not exist in site_accounts", la.AccountID, la.Name)
		}
	}

	// Every online site must have at least 1 ledger_account matching its site_accounts.
	for _, spec := range previewSiteSpecs() {
		if !spec.online {
			continue
		}
		if _, err := db.Site.Query().Where(site.SiteKeyEQ(spec.siteKey)).Only(ctx); err != nil {
			t.Fatalf("missing online site %s: %v", spec.siteKey, err)
		}
		matched := 0
		for _, accID := range siteAccountsByKey[spec.siteKey] {
			if _, ok := ledgerByID[accID]; ok {
				matched++
			}
		}
		if matched == 0 {
			t.Fatalf("online site %s has 0 matching ledger_accounts (site_accounts=%v, ledger=%v)", spec.siteKey, siteAccountsByKey[spec.siteKey], ledgerByID)
		}
	}

	// Verify HTTP /api/admin/ledger/summary?site_key=... returns non-empty accounts for every online site.
	previewOrigin := "http://" + browserFixtureAddr
	_, _, adminReq := loginPreviewOperator(t, f.app, previewOrigin, "admin@example.test")
	for _, spec := range previewSiteSpecs() {
		if !spec.online {
			continue
		}
		res := adminReq(http.MethodGet, "/admin/ledger/summary?site_key="+spec.siteKey, "")
		if res.Code != http.StatusOK {
			t.Fatalf("GET /admin/ledger/summary?site_key=%s returned %d: %s", spec.siteKey, res.Code, res.Body.String())
		}
		var body struct {
			Accounts []struct {
				AccountID int64 `json:"account_id"`
			} `json:"accounts"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode ledger summary for %s: %v", spec.siteKey, err)
		}
		if len(body.Accounts) == 0 {
			t.Fatalf("expected non-empty ledger accounts for online site %s, got []", spec.siteKey)
		}
		for _, a := range body.Accounts {
			if siteKeyByAccount[a.AccountID] != spec.siteKey {
				t.Fatalf("site %s ledger returned foreign account_id=%d (belongs to %s)", spec.siteKey, a.AccountID, siteKeyByAccount[a.AccountID])
			}
		}
		_ = siteIDByKey[spec.siteKey]
	}

	// Verify site_accounts count query works cleanly (unused import guard).
	if n, err := db.SiteAccount.Query().Where(siteaccount.AccountTypeEQ("apikey")).Count(ctx); err != nil || n == 0 {
		t.Fatalf("expected apikey site_accounts, got n=%d err=%v", n, err)
	}
}

func TestPreviewUpstreamGroupLiveCapability(t *testing.T) {
	f := setupFixture(t, http.NotFoundHandler())
	f.applyDefaultPreviewSeed(true)

	req, err := http.NewRequest(http.MethodGet, f.upstreamURL+"/api/v1/admin/groups/live-capability", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer admin-token")
	req.Header.Set("X-Request-ID", "0123456789abcdef0123456789abcdef")
	req.Header.Set("traceparent", "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview upstream GET /api/v1/admin/groups/live-capability expected 200, got %d", resp.StatusCode)
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Supported bool `json:"supported"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode live-capability response: %v", err)
	}
	if env.Code != 0 || !env.Data.Supported {
		t.Fatalf("unexpected live-capability body: %+v", env)
	}

	// Non-preview fixture mode also serves /api/v1/admin/groups/live-capability.
	fDefault := setupFixture(t, http.NotFoundHandler())
	req2, err := http.NewRequest(http.MethodGet, fDefault.upstreamURL+"/api/v1/admin/groups/live-capability", nil)
	if err != nil {
		t.Fatal(err)
	}
	req2.Header.Set("Authorization", "Bearer admin-token")
	req2.Header.Set("X-Request-ID", "fedcba9876543210fedcba9876543210")
	req2.Header.Set("traceparent", "00-fedcba9876543210fedcba9876543210-fedcba9876543210-01")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("default upstream GET /api/v1/admin/groups/live-capability expected 200, got %d", resp2.StatusCode)
	}
}
