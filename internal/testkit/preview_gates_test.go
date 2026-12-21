package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatecommand"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/system"
)

func (b *fixtureBrowser) requestAtOrigin(origin, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, origin+"/api"+path, strings.NewReader(body))
	if method != http.MethodGet && method != http.MethodHead {
		r.Header.Set("Origin", origin)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if b.cookie != nil {
		r.AddCookie(b.cookie)
	}
	if b.csrf != "" {
		r.Header.Set("X-CSRF-Token", b.csrf)
	}
	return b.send(r)
}

func loginPreviewOperator(t *testing.T, app http.Handler, origin, email string) (*fixtureBrowser, map[string]any, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	b := &fixtureBrowser{t: t, app: app}
	reqFn := func(method, path, body string) *httptest.ResponseRecorder {
		return b.requestAtOrigin(origin, method, path, body)
	}
	res := reqFn(http.MethodPost, "/session/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, fixturePassword))
	if res.Code != http.StatusOK {
		t.Fatalf("login %s failed: %d %s", email, res.Code, res.Body.String())
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 session cookie for %s, got %d", email, len(cookies))
	}
	b.cookie = cookies[0]
	sessionRec := reqFn(http.MethodGet, "/session", "")
	if sessionRec.Code != http.StatusOK {
		t.Fatalf("GET /session for %s failed: %d %s", email, sessionRec.Code, sessionRec.Body.String())
	}
	session := object(t, sessionRec.Body.Bytes())
	b.csrf, _ = session["csrf"].(string)
	if b.csrf == "" {
		t.Fatalf("missing csrf for %s: %#v", email, session)
	}
	return b, session, reqFn
}

func TestPreviewInProcessGatesAndSingleSiteOperator(t *testing.T) {
	scopedURL := pgtest.IsolatedURL(t, "preview_gates")

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	if err := platform.MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("migrate temp schema: %v", err)
	}

	f := setupFixtureWithURL(t, http.NotFoundHandler(), nil, scopedURL, "http://"+browserFixtureAddr)
	f.panel.Secret = "sub2api-panel-test-preview-gates-secret-v1"
	f.panel.Sessions = platform.NewSessionsWithStores(f.panel.Database, nil, f.panel.Secret)
	if err := seedFleetPreview(ctx, f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("seed fleet preview: %v", err)
	}
	// Re-run seed to verify convergence (idempotent, no extra grants/rows).
	if err := seedFleetPreview(ctx, f.panel.Database, f.panel.EnsureSecretBox()); err != nil {
		t.Fatalf("re-seed fleet preview: %v", err)
	}
	f.applyDefaultPreviewSeed(true)
	seedPreviewPatrol(t, f.panel)
	seedPreviewLedger(t, f)

	// Verify preview login quick-select includes ops-site@example.test.
	cfgRec := httptest.NewRecorder()
	f.app.ServeHTTP(cfgRec, httptest.NewRequest(http.MethodGet, "http://"+browserFixtureAddr+"/api/config", nil))
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("GET /api/config returned %d: %s", cfgRec.Code, cfgRec.Body.String())
	}
	if !strings.Contains(cfgRec.Body.String(), previewSingleSiteOperatorEmail) {
		t.Fatalf("expected /api/config dev_accounts to include %s, got %s", previewSingleSiteOperatorEmail, cfgRec.Body.String())
	}

	// Start real in-process Gate agents (3 online, 1 intentionally offline).
	online, offline, err := f.startPreviewGates(t, ctx)
	if err != nil {
		t.Fatalf("startPreviewGates: %v", err)
	}
	if online != 3 || offline != 1 {
		t.Fatalf("expected online=3 offline=1, got online=%d offline=%d", online, offline)
	}

	// Verify DB device count and offline site timestamp stayed untouched.
	offlineDev, err := f.panel.Database.GateDevice.Query().Where(gatedevice.SiteKeyEQ(previewOfflineSiteKey)).Only(ctx)
	if err != nil {
		t.Fatalf("query offline device: %v", err)
	}
	if time.Now().Unix()-offlineDev.LastSeenAt < 3600 {
		t.Fatalf("expected offline site %s last_seen_at to remain stale, got %d", previewOfflineSiteKey, offlineDev.LastSeenAt)
	}

	// Owner can reach all 3 online sites and gets 503 gate_offline for site-jp-03.
	previewOrigin := "http://" + browserFixtureAddr
	_, _, adminReq := loginPreviewOperator(t, f.app, previewOrigin, "admin@example.test")

	// Verify fleet overview & sites reflect real-time Gate presence (3 online, 1 offline).
	ovRes := adminReq(http.MethodGet, "/fleet/overview?period=today", "")
	if ovRes.Code != http.StatusOK {
		t.Fatalf("GET /fleet/overview returned %d: %s", ovRes.Code, ovRes.Body.String())
	}
	var ov struct {
		Sites struct {
			Total      int `json:"total"`
			GateOnline int `json:"gate_online"`
		} `json:"sites"`
	}
	if err := json.Unmarshal(ovRes.Body.Bytes(), &ov); err != nil {
		t.Fatalf("decode /fleet/overview: %v", err)
	}
	if ov.Sites.Total != 4 || ov.Sites.GateOnline != 3 {
		t.Fatalf("expected fleet overview total=4 gate_online=3, got %+v", ov.Sites)
	}
	sitesRes := adminReq(http.MethodGet, "/fleet/sites?filter=all", "")
	if sitesRes.Code != http.StatusOK {
		t.Fatalf("GET /fleet/sites returned %d: %s", sitesRes.Code, sitesRes.Body.String())
	}
	var sitesList struct {
		Items []struct {
			SiteKey string `json:"site_key"`
			Health  string `json:"health"`
			Gate    struct {
				Online bool `json:"online"`
			} `json:"gate"`
		} `json:"items"`
	}
	if err := json.Unmarshal(sitesRes.Body.Bytes(), &sitesList); err != nil {
		t.Fatalf("decode /fleet/sites: %v", err)
	}
	gotOnline, gotOffline := 0, 0
	for _, item := range sitesList.Items {
		if item.SiteKey == previewOfflineSiteKey {
			if item.Gate.Online || item.Health != "offline" {
				t.Fatalf("expected %s offline, got %+v", previewOfflineSiteKey, item)
			}
			gotOffline++
			continue
		}
		if !item.Gate.Online {
			t.Fatalf("expected %s online via real-time heartbeat, got %+v", item.SiteKey, item)
		}
		gotOnline++
	}
	if gotOnline != 3 || gotOffline != 1 {
		t.Fatalf("expected 3 online and 1 offline in /fleet/sites, got online=%d offline=%d", gotOnline, gotOffline)
	}

	// Connection info matches real-time presence counts.
	connRes := adminReq(http.MethodGet, "/admin/settings-tools/connection", "")
	if connRes.Code != http.StatusOK {
		t.Fatalf("GET /admin/settings-tools/connection returned %d: %s", connRes.Code, connRes.Body.String())
	}
	var conn struct {
		SitesTotal  int `json:"sites_total"`
		GatesOnline int `json:"gates_online"`
	}
	if err := json.Unmarshal(connRes.Body.Bytes(), &conn); err != nil {
		t.Fatalf("decode connection info: %v", err)
	}
	if conn.SitesTotal != 4 || conn.GatesOnline != 3 {
		t.Fatalf("expected connection info sites_total=4 gates_online=3, got %+v", conn)
	}

	// Patrol returns 503 gate_offline for offline site and 200 for online site.
	patrolOff := adminReq(http.MethodGet, "/patrol?site_key="+previewOfflineSiteKey, "")
	if patrolOff.Code != http.StatusServiceUnavailable {
		t.Fatalf("offline patrol expected 503, got %d: %s", patrolOff.Code, patrolOff.Body.String())
	}
	var patrolProb map[string]any
	if err := json.Unmarshal(patrolOff.Body.Bytes(), &patrolProb); err != nil || patrolProb["code"] != "gate_offline" {
		t.Fatalf("offline patrol expected code=gate_offline, got %s", patrolOff.Body.String())
	}
	if patrolOn := adminReq(http.MethodGet, "/patrol?site_key="+previewSingleSiteKey, ""); patrolOn.Code != http.StatusOK {
		t.Fatalf("online patrol expected 200, got %d: %s", patrolOn.Code, patrolOn.Body.String())
	}

	for _, spec := range previewSiteSpecs() {
		res := adminReq(http.MethodGet, "/admin/settings/site?site_key="+spec.siteKey, "")
		if spec.online {
			if res.Code != http.StatusOK {
				t.Fatalf("online site %s settings/site returned %d: %s", spec.siteKey, res.Code, res.Body.String())
			}
		} else {
			if res.Code != http.StatusServiceUnavailable {
				t.Fatalf("offline site %s settings/site expected 503, got %d: %s", spec.siteKey, res.Code, res.Body.String())
			}
			var prob map[string]any
			if err := json.Unmarshal(res.Body.Bytes(), &prob); err != nil || prob["code"] != "gate_offline" {
				t.Fatalf("offline site %s expected code=gate_offline, got %s", spec.siteKey, res.Body.String())
			}
		}
	}

	// Exercise main read endpoints for all 15 site-level pages through real Gate sitecall.
	siteReadTargets := []string{
		"/admin/settings/site?site_key=site-caowo",
		"/admin/settings-tools/system?site_key=site-caowo",
		"/admin/settings-tools/mail/templates?site_key=site-caowo",
		"/admin/settings-tools/admin-key?site_key=site-caowo",
		"/admin/settings-tools/access-keys?site_key=site-caowo",
		"/admin/backups?site_key=site-caowo",
		"/admin/backups/s3-config?site_key=site-caowo",
		"/admin/backups/schedule?site_key=site-caowo",
		"/admin/backups/image-storage?site_key=site-caowo",
		"/admin/data-management/agent/health?site_key=site-caowo",
		"/admin/data-management/agent/health?site_key=site-sg-02",
		"/admin/data-management/config?site_key=site-caowo",
		"/admin/data-management/sources/postgres/profiles?site_key=site-caowo",
		"/admin/data-management/sources/redis/profiles?site_key=site-caowo",
		"/admin/data-management/s3/profiles?site_key=site-caowo",
		"/admin/data-management/backups?site_key=site-caowo",
		"/admin/data-management/backups/job-20261221-01?site_key=site-caowo",
		"/admin/announcements?site_key=site-caowo",
		"/admin/promo-codes?site_key=site-caowo",
		"/admin/risk-control/config?site_key=site-caowo",
		"/admin/risk-control/logs?site_key=site-caowo",
		"/admin/accounts?site_key=site-caowo",
		"/admin/groups?site_key=site-caowo",
		"/admin/proxies?site_key=site-caowo",
		"/admin/channels?site_key=site-caowo",
		"/admin/error-passthrough-rules?site_key=site-caowo",
		"/admin/channel-monitors?site_key=site-caowo",
		"/admin/redeem-codes?site_key=site-caowo",
		"/admin/subscriptions?site_key=site-caowo",
		"/admin/affiliates/users?site_key=site-caowo",
		"/admin/payment/orders?site_key=site-caowo",
		"/admin/payment/dashboard?site_key=site-caowo&days=30",
		"/admin/payment/plans?site_key=site-caowo",
	}
	for _, sec := range system.SettingCatalog {
		if sec.ID == "access-keys" || sec.ID == "connection" {
			continue
		}
		siteReadTargets = append(siteReadTargets, "/admin/settings/"+sec.ID+"?site_key=site-caowo")
	}
	for _, target := range siteReadTargets {
		res := adminReq(http.MethodGet, target, "")
		if res.Code != http.StatusOK {
			lastCmd, _ := f.panel.Database.GateCommand.Query().Order(ent.Desc(gatecommand.FieldID)).First(ctx)
			t.Errorf("GET %s returned %d: %s (cmd=%s hash=%s status=%s err=%s/%s)", target, res.Code, res.Body.String(), lastCmd.CommandID, lastCmd.PayloadSha256, lastCmd.Status, lastCmd.ErrorCode, lastCmd.ErrorMessage)
		}
		if strings.HasPrefix(target, "/admin/data-management/") {
			body := res.Body.String()
			for _, leaked := range []string{"socket_path", "backup_root", "sqlite_path", "local_path", "leak-pg-password", "leak-redis-password", "leak-s3-secret", "leak-idempotency-key", "topsecret"} {
				if strings.Contains(body, leaked) {
					t.Errorf("GET %s leaked forbidden value %q: %s", target, leaked, body)
				}
			}
		}
	}

	// Verify agent-enabled and agent-disabled preview sites report opposite states.
	dmEnabled := adminReq(http.MethodGet, "/admin/data-management/agent/health?site_key=site-caowo", "")
	var dmEnabledBody map[string]any
	if dmEnabled.Code != http.StatusOK || json.Unmarshal(dmEnabled.Body.Bytes(), &dmEnabledBody) != nil || dmEnabledBody["enabled"] != true {
		t.Fatalf("expected site-caowo DM agent enabled=true, got %d %s", dmEnabled.Code, dmEnabled.Body.String())
	}
	dmDisabled := adminReq(http.MethodGet, "/admin/data-management/agent/health?site_key=site-sg-02", "")
	var dmDisabledBody map[string]any
	if dmDisabled.Code != http.StatusOK || json.Unmarshal(dmDisabled.Body.Bytes(), &dmDisabledBody) != nil || dmDisabledBody["enabled"] != false {
		t.Fatalf("expected site-sg-02 DM agent enabled=false, got %d %s", dmDisabled.Code, dmDisabled.Body.String())
	}

	// Exercise at least one write endpoint end-to-end through Gate site.mutate.
	putRes := adminReq(http.MethodPut, "/admin/settings/site?site_key=site-caowo", `{"values":{"site_name":"Sub2API Preview Updated"}}`)
	if putRes.Code != http.StatusOK {
		lastCmd, _ := f.panel.Database.GateCommand.Query().Order(ent.Desc(gatecommand.FieldID)).First(ctx)
		t.Fatalf("PUT /admin/settings/site returned %d: %s (cmd=%s hash=%s status=%s err=%s/%s)", putRes.Code, putRes.Body.String(), lastCmd.CommandID, lastCmd.PayloadSha256, lastCmd.Status, lastCmd.ErrorCode, lastCmd.ErrorMessage)
	}
	afterRes := adminReq(http.MethodGet, "/admin/settings/site?site_key=site-caowo", "")
	if afterRes.Code != http.StatusOK || !strings.Contains(afterRes.Body.String(), "Sub2API Preview Updated") {
		t.Fatalf("expected updated site_name after Gate site.mutate, got %d %s", afterRes.Code, afterRes.Body.String())
	}

	// Verify DB grant for single-site operator only authorizes site-caowo.
	singleOpRow, err := f.panel.Database.Operator.Query().Where(operator.EmailEQ(previewSingleSiteOperatorEmail)).Only(ctx)
	if err != nil {
		t.Fatalf("query single-site operator: %v", err)
	}
	if singleOpRow.TotpEnabled || singleOpRow.DisplayName != "单站运营" || string(singleOpRow.RoleCode) != platform.RoleOperator {
		t.Fatalf("unexpected single-site operator row: %+v", singleOpRow)
	}
	caowoSite, err := f.panel.Database.Site.Query().Where(site.SiteKeyEQ(previewSingleSiteKey)).Only(ctx)
	if err != nil {
		t.Fatalf("query site-caowo: %v", err)
	}
	grants, err := f.panel.Database.OperatorSiteGrant.Query().Where(operatorsitegrant.OperatorIDEQ(int64(singleOpRow.ID))).All(ctx)
	if err != nil || len(grants) != 1 || grants[0].SiteID != int64(caowoSite.ID) || string(grants[0].RoleCode) != platform.RoleOperator {
		t.Fatalf("expected single grant for %s only, got grants=%+v err=%v", previewSingleSiteKey, grants, err)
	}

	// Verify session permission snapshot and HTTP enforcement match (200 on site-caowo, 403 on site-hk-01).
	_, singleSess, singleReq := loginPreviewOperator(t, f.app, previewOrigin, previewSingleSiteOperatorEmail)
	perms, ok := singleSess["permissions"].(map[string]any)
	if !ok {
		t.Fatalf("missing permissions in session: %#v", singleSess)
	}
	if allSites, _ := perms["all_sites"].(bool); allSites {
		t.Fatalf("single-site operator must not have all_sites=true: %#v", perms)
	}
	permGrants, ok := perms["effective"].([]any)
	if !ok || len(permGrants) != 1 {
		t.Fatalf("expected exactly 1 effective grant in permission snapshot, got %#v", perms)
	}
	g0 := permGrants[0].(map[string]any)
	if g0["site_key"] != previewSingleSiteKey || g0["role_code"] != platform.RoleOperator {
		t.Fatalf("unexpected permission grant snapshot: %#v", g0)
	}

	if res := singleReq(http.MethodGet, "/admin/settings/site?site_key=site-caowo", ""); res.Code != http.StatusOK {
		t.Fatalf("single-site operator GET site-caowo expected 200, got %d: %s", res.Code, res.Body.String())
	}
	if res := singleReq(http.MethodGet, "/admin/settings/site?site_key=site-hk-01", ""); res.Code != http.StatusForbidden {
		t.Fatalf("single-site operator GET site-hk-01 expected 403, got %d: %s", res.Code, res.Body.String())
	}
	if res := singleReq(http.MethodPut, "/admin/settings/site?site_key=site-hk-01", `{"values":{"site_name":"denied"}}`); res.Code != http.StatusForbidden {
		t.Fatalf("single-site operator PUT site-hk-01 expected 403, got %d: %s", res.Code, res.Body.String())
	}
}
