package observe

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
)

func TestPatrolSiteIsolationAndEncryptionPG(t *testing.T) {
	scopedURL, _ := pgtest.IsolatedSchema(t, "patrol_iso")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if err := platform.MigrateDatabase(ctx, scopedURL); err != nil {
		t.Fatalf("MigrateDatabase failed: %v", err)
	}
	db, err := platform.OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatalf("OpenDatabase failed: %v", err)
	}
	defer db.Close()

	now := time.Now().UTC()
	siteAlpha, err := db.Site.Create().
		SetSiteKey("site-alpha").
		SetName("Alpha").
		SetDomain("alpha.example.test").
		SetTags([]string{"prod"}).
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Save(ctx)
	if err != nil {
		t.Fatalf("create site-alpha: %v", err)
	}
	siteBeta, err := db.Site.Create().
		SetSiteKey("site-beta").
		SetName("Beta").
		SetDomain("beta.example.test").
		SetTags([]string{"staging"}).
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Save(ctx)
	if err != nil {
		t.Fatalf("create site-beta: %v", err)
	}
	siteOff, err := db.Site.Create().
		SetSiteKey("site-off").
		SetName("Offline").
		SetDomain("off.example.test").
		SetTags([]string{"prod"}).
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Save(ctx)
	if err != nil {
		t.Fatalf("create site-off: %v", err)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	gStore := &fakePatrolGateStore{
		sites: map[int64]*gatehub.SiteRecord{
			int64(siteAlpha.ID): {ID: int64(siteAlpha.ID), SiteKey: siteAlpha.SiteKey, Name: siteAlpha.Name},
			int64(siteBeta.ID):  {ID: int64(siteBeta.ID), SiteKey: siteBeta.SiteKey, Name: siteBeta.Name},
			int64(siteOff.ID):   {ID: int64(siteOff.ID), SiteKey: siteOff.SiteKey, Name: siteOff.Name},
		},
		devices: map[string]*gatehub.DeviceRecord{
			"dev-alpha": {DeviceID: "dev-alpha", SiteKey: siteAlpha.SiteKey, PublicKey: base64.StdEncoding.EncodeToString(pub), Status: string(gatedevice.StatusActive)},
			"dev-beta":  {DeviceID: "dev-beta", SiteKey: siteBeta.SiteKey, PublicKey: base64.StdEncoding.EncodeToString(pub), Status: string(gatedevice.StatusActive)},
			"dev-off":   {DeviceID: "dev-off", SiteKey: siteOff.SiteKey, PublicKey: base64.StdEncoding.EncodeToString(pub), Status: string(gatedevice.StatusActive)},
		},
	}
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:   gStore,
		DataDir: t.TempDir(),
		Version: "test",
		NowFn:   func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	gateMux := http.NewServeMux()
	gatehub.RegisterRoutes(gateMux, hub)
	sendHeartbeat := func(deviceID string) {
		t.Helper()
		chRec := httptest.NewRecorder()
		gateMux.ServeHTTP(chRec, httptest.NewRequest(http.MethodPost, "/api/v1/gate/challenge", strings.NewReader(`{"device_id":"`+deviceID+`"}`)))
		var ch fleetproto.ChallengeResponse
		_ = json.Unmarshal(chRec.Body.Bytes(), &ch)
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge)))
		authRec := httptest.NewRecorder()
		gateMux.ServeHTTP(authRec, httptest.NewRequest(http.MethodPost, "/api/v1/gate/auth", strings.NewReader(`{"device_id":"`+deviceID+`","challenge":"`+ch.Challenge+`","signature":"`+sig+`"}`)))
		var authReply fleetproto.AuthResponse
		_ = json.Unmarshal(authRec.Body.Bytes(), &authReply)
		hb := fleetproto.Heartbeat{
			Protocol: fleetproto.HeartbeatProtocol, Full: true, Version: "0.9.0", Arch: "amd64",
			Hostname: deviceID, DeployMode: "gate", Sub2APIVersion: "0.2.25",
			Health: &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now},
		}
		hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
		hbRaw, _ := json.Marshal(hb)
		hbReq := httptest.NewRequest(http.MethodPost, "/api/v1/gate/heartbeat", strings.NewReader(string(hbRaw)))
		hbReq.Header.Set("Authorization", "Bearer "+authReply.Token)
		hbRec := httptest.NewRecorder()
		gateMux.ServeHTTP(hbRec, hbReq)
		if hbRec.Code != http.StatusOK {
			t.Fatalf("heartbeat %s failed: %d %s", deviceID, hbRec.Code, hbRec.Body.String())
		}
	}
	sendHeartbeat("dev-alpha")
	sendHeartbeat("dev-beta")

	secretBox := platform.NewSecretBox("patrol-isolation-secret-key-32-bytes!!")
	srv := &core.Server{
		Database:  db,
		GateHub:   hub,
		SecretBox: secretBox,
	}

	owner := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID: 1, Email: "owner@example.test", RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
		},
	}
	opsSiteAlpha := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID: 2, Email: "ops-site@example.test", RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
			Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: int64(siteAlpha.ID)}},
		},
	}
	viewerAlpha := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID: 3, Email: "viewer@example.test", RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
			Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: int64(siteAlpha.ID)}},
		},
	}

	createBody := func(name string, groupID int64, secretKey string) string {
		m := map[string]any{
			"name":                  name,
			"target_type":           "group",
			"group_id":              groupID,
			"group_name":            name,
			"platform":              "openai",
			"rate_multiplier":       1,
			"enabled":               true,
			"public_visible":        true,
			"active_only":           false,
			"engine":                "lmfpd",
			"model":                 "gpt-5.4",
			"protocol":              "responses",
			"window_minutes":        15,
			"min_active_users":      1,
			"min_window_requests":   1,
			"peak_active_users":     5,
			"interval_minutes":      30,
			"peak_interval_minutes": 15,
			"recheck_minutes":       5,
			"daily_token_limit":     300000,
			"daily_budget_cents":    200,
		}
		if secretKey != "" {
			m["patrol_api_key"] = secretKey
		}
		b, _ := json.Marshal(m)
		return string(b)
	}

	// 1. Create group_id=8 policy with API key on site-alpha, verify encryption at rest and masked response.
	const rawSecret = "sk-patrol-alpha-secret-9876543210"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies?site_key=site-alpha", strings.NewReader(createBody("Alpha G8", 8, rawSecret)))
	req.Header.Set("Content-Type", "application/json")
	if err := adminCreatePatrolPolicy(srv)(rec, req, opsSiteAlpha); err != nil {
		t.Fatalf("create alpha policy: %v", err)
	}
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	bodyStr := rec.Body.String()
	for _, forbidden := range []string{`"site_id"`, `"patrol_api_key"`, `"patrol_api_key_enc"`, rawSecret} {
		if strings.Contains(bodyStr, forbidden) {
			t.Fatalf("create response leaked %s: %s", forbidden, bodyStr)
		}
	}
	var alphaCreated patrolPolicyView
	if err := json.Unmarshal(rec.Body.Bytes(), &alphaCreated); err != nil {
		t.Fatal(err)
	}
	if alphaCreated.SiteKey != "site-alpha" || !alphaCreated.HasPatrolKey || alphaCreated.PatrolKeyMask == "" || !strings.Contains(alphaCreated.PatrolKeyMask, "...") || strings.Contains(alphaCreated.PatrolKeyMask, rawSecret) {
		t.Fatalf("unexpected created alpha policy view: %+v", alphaCreated)
	}
	storedAlpha, err := db.PatrolPolicy.Get(ctx, int(alphaCreated.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(storedAlpha.PatrolAPIKeyEnc, platform.PatrolAPIKeyPrefix) || strings.Contains(storedAlpha.PatrolAPIKeyEnc, rawSecret) {
		t.Fatalf("expected encrypted patrol_api_key_enc, got %q", storedAlpha.PatrolAPIKeyEnc)
	}
	plain, err := secretBox.Open(platform.PatrolAPIKeyAAD(int64(siteAlpha.ID)), strings.TrimPrefix(storedAlpha.PatrolAPIKeyEnc, platform.PatrolAPIKeyPrefix))
	if err != nil || string(plain) != rawSecret {
		t.Fatalf("failed to decrypt with site-alpha AAD: err=%v plain=%q", err, string(plain))
	}
	if _, wrongAADErr := secretBox.Open(platform.PatrolAPIKeyAAD(int64(siteBeta.ID)), strings.TrimPrefix(storedAlpha.PatrolAPIKeyEnc, platform.PatrolAPIKeyPrefix)); wrongAADErr == nil {
		t.Fatal("expected decryption with wrong site AAD to fail")
	}

	// 2. Create same group_id=8 policy on site-beta (owner).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies?site_key=site-beta", strings.NewReader(createBody("Beta G8", 8, "")))
	req.Header.Set("Content-Type", "application/json")
	if err := adminCreatePatrolPolicy(srv)(rec, req, owner); err != nil {
		t.Fatalf("create beta policy: %v", err)
	}
	var betaCreated patrolPolicyView
	_ = json.Unmarshal(rec.Body.Bytes(), &betaCreated)

	// Seed runs for same group_id=8 on both sites.
	alphaRun, err := db.PatrolRun.Create().
		SetSiteID(int64(siteAlpha.ID)).SetPolicyID(int(alphaCreated.ID)).SetGroupID(8).SetGroupName("Alpha G8").
		SetTrigger("scheduled").SetVerdict("ok").SetSummary("alpha-only").SetCreatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	betaRun, err := db.PatrolRun.Create().
		SetSiteID(int64(siteBeta.ID)).SetPolicyID(int(betaCreated.ID)).SetGroupID(8).SetGroupName("Beta G8").
		SetTrigger("scheduled").SetVerdict("degraded").SetSummary("beta-only").SetCreatedAt(now).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Same group_id=8 is mutually invisible across sites.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/patrol/policies?site_key=site-alpha&group_id=8", nil)
	if err := adminListPatrolPolicies(srv)(rec, req, owner); err != nil {
		t.Fatal(err)
	}
	var alphaList []patrolPolicyView
	_ = json.Unmarshal(rec.Body.Bytes(), &alphaList)
	if len(alphaList) != 1 || alphaList[0].SiteKey != "site-alpha" || alphaList[0].Name != "Alpha G8" {
		t.Fatalf("expected only alpha policy, got %+v", alphaList)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol?site_key=site-alpha", nil)
	if err := adminPatrolBoard(srv)(rec, req, owner); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), "beta-only") || strings.Contains(rec.Body.String(), `"site_id"`) {
		t.Fatalf("alpha board leaked beta data or site_id: %s", rec.Body.String())
	}

	// Tag filter returns only tagged sites (prod = alpha + off, NOT beta).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/patrol/policies?tag=prod", nil)
	if err := adminListPatrolPolicies(srv)(rec, req, owner); err != nil {
		t.Fatal(err)
	}
	var prodList []patrolPolicyView
	_ = json.Unmarshal(rec.Body.Bytes(), &prodList)
	if len(prodList) != 1 || prodList[0].SiteKey != "site-alpha" {
		t.Fatalf("expected only prod policy (site-alpha), got %+v", prodList)
	}

	// 4. Cross-site object ID mismatch returns 404 (cannot hit another site's row).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol/runs/"+strconv.Itoa(betaRun.ID)+"?site_key=site-alpha", nil)
	req.SetPathValue("id", strconv.Itoa(betaRun.ID))
	assertObserveProblem(t, adminPatrolRunDetail(srv)(rec, req, owner), http.StatusNotFound, "not_found")

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/admin/patrol/policies/"+strconv.FormatInt(betaCreated.ID, 10)+"?site_key=site-alpha", strings.NewReader(createBody("Hijack", 8, "")))
	req.Header.Set("Content-Type", "application/json")
	req.SetPathValue("id", strconv.FormatInt(betaCreated.ID, 10))
	assertObserveProblem(t, adminUpdatePatrolPolicy(srv)(rec, req, owner), http.StatusNotFound, "not_found")

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/admin/patrol/policies/"+strconv.FormatInt(betaCreated.ID, 10)+"?site_key=site-alpha", nil)
	req.SetPathValue("id", strconv.FormatInt(betaCreated.ID, 10))
	assertObserveProblem(t, adminDeletePatrolPolicy(srv)(rec, req, owner), http.StatusNotFound, "not_found")

	// 5. ops-site authorization strictly enforced (403 on unauthorized site and objects).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/patrol/policies", nil)
	if err := adminListPatrolPolicies(srv)(rec, req, opsSiteAlpha); err != nil {
		t.Fatal(err)
	}
	var opsList []patrolPolicyView
	_ = json.Unmarshal(rec.Body.Bytes(), &opsList)
	if len(opsList) != 1 || opsList[0].SiteKey != "site-alpha" {
		t.Fatalf("ops-site must only see site-alpha, got %+v", opsList)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/patrol/policies?site_key=site-beta", nil)
	assertObserveProblem(t, adminListPatrolPolicies(srv)(rec, req, opsSiteAlpha), http.StatusForbidden, "forbidden")

	// Even with an invalid body, unauthorized site_key MUST return 403 (not 400).
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies?site_key=site-beta", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	assertObserveProblem(t, adminCreatePatrolPolicy(srv)(rec, req, opsSiteAlpha), http.StatusForbidden, "forbidden")

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol/runs/"+strconv.Itoa(betaRun.ID), nil)
	req.SetPathValue("id", strconv.Itoa(betaRun.ID))
	assertObserveProblem(t, adminPatrolRunDetail(srv)(rec, req, opsSiteAlpha), http.StatusForbidden, "not_allowed")

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/admin/patrol/policies/"+strconv.FormatInt(betaCreated.ID, 10), nil)
	req.SetPathValue("id", strconv.FormatInt(betaCreated.ID, 10))
	assertObserveProblem(t, adminDeletePatrolPolicy(srv)(rec, req, opsSiteAlpha), http.StatusForbidden, "not_allowed")

	// Viewer on site-alpha can read but gets 403 on write.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol/runs/"+strconv.Itoa(alphaRun.ID)+"?site_key=site-alpha", nil)
	req.SetPathValue("id", strconv.Itoa(alphaRun.ID))
	if err := adminPatrolRunDetail(srv)(rec, req, viewerAlpha); err != nil {
		t.Fatalf("viewer alpha run detail expected 200, got %v", err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies?site_key=site-alpha", strings.NewReader(createBody("Nope", 8, "")))
	req.Header.Set("Content-Type", "application/json")
	assertObserveProblem(t, adminCreatePatrolPolicy(srv)(rec, req, viewerAlpha), http.StatusForbidden, "not_allowed")

	// Legacy numeric site_id rejected with 400.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/admin/patrol/policies?site_id=1", nil)
	assertObserveProblem(t, adminListPatrolPolicies(srv)(rec, req, owner), http.StatusBadRequest, "invalid_input")

	// 6. Traffic observation isolation: same group_id=8 on two sites must not sum together.
	hourStart := now.Truncate(time.Hour).Unix()
	_, _ = db.UsageHour.Create().SetSiteID(int64(siteAlpha.ID)).SetHour(hourStart).SetGroupID(8).SetAccountID(1).SetModel("gpt-5.4").SetRequests(2).SetUpdatedAt(now.Unix()).Save(ctx)
	_, _ = db.UsageHour.Create().SetSiteID(int64(siteBeta.ID)).SetHour(hourStart).SetGroupID(8).SetAccountID(1).SetModel("gpt-5.4").SetRequests(100).SetUpdatedAt(now.Unix()).Save(ctx)
	_, alphaReqs := ObserveGroupTraffic(ctx, srv, int64(siteAlpha.ID), 8, 60)
	if alphaReqs != 2 {
		t.Fatalf("expected ObserveGroupTraffic for site-alpha group 8 = 2, got %d", alphaReqs)
	}

	// 7. Scheduler skips offline site (records site_offline) without stalling online site.
	offPol, err := db.PatrolPolicy.Create().
		SetSiteID(int64(siteOff.ID)).SetGroupID(8).SetGroupName("Off G8").
		SetEnabled(true).SetActiveOnly(false).SetIntervalMinutes(30).SetNextCheckAt(now.Unix() - 10).SetUpdatedAt(now.Unix()).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.PatrolPolicy.UpdateOneID(int(alphaCreated.ID)).SetNextCheckAt(now.Unix() - 10).Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Manual trigger on offline site returns 503 gate_offline.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies/"+strconv.Itoa(offPol.ID)+"/run?site_key=site-off", nil)
	req.SetPathValue("id", strconv.Itoa(offPol.ID))
	assertObserveProblem(t, adminTriggerPatrolNow(srv)(rec, req, owner), http.StatusServiceUnavailable, "gate_offline")

	// Multi-site board still returns 200 and marks site-off offline while site-alpha is online.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/patrol?tag=prod", nil)
	if err := adminPatrolBoard(srv)(rec, req, owner); err != nil {
		t.Fatalf("multi-site board expected 200 even with offline site, got %v", err)
	}
	var prodBoard patrolBoardOverview
	_ = json.Unmarshal(rec.Body.Bytes(), &prodBoard)
	if len(prodBoard.Groups) != 2 {
		t.Fatalf("expected 2 prod policies (alpha + off), got %d", len(prodBoard.Groups))
	}
	onlineMap := map[string]bool{}
	for _, g := range prodBoard.Groups {
		onlineMap[g.SiteKey] = g.SiteOnline
	}
	if !onlineMap["site-alpha"] || onlineMap["site-off"] {
		t.Fatalf("unexpected site_online map: %+v", onlineMap)
	}

	// Run scheduler tick: site-off skipped, site-alpha ran!
	runDuePatrols(ctx, srv)

	offRuns, err := db.PatrolRun.Query().Where(patrolrun.SiteIDEQ(int64(siteOff.ID)), patrolrun.PolicyIDEQ(offPol.ID)).All(ctx)
	if err != nil || len(offRuns) != 1 || offRuns[0].Trigger != "site_offline" || offRuns[0].Verdict != "skipped_idle" {
		t.Fatalf("expected single site_offline skipped_idle run for site-off, got %+v err=%v", offRuns, err)
	}
	alphaNewRuns, err := db.PatrolRun.Query().Where(patrolrun.SiteIDEQ(int64(siteAlpha.ID)), patrolrun.PolicyIDEQ(int(alphaCreated.ID)), patrolrun.IDGT(alphaRun.ID)).All(ctx)
	if err != nil || len(alphaNewRuns) != 1 || alphaNewRuns[0].Trigger == "site_offline" {
		t.Fatalf("expected online site-alpha to run despite site-off offline, got %+v err=%v", alphaNewRuns, err)
	}
	offPolAfter, _ := db.PatrolPolicy.Query().Where(patrolpolicy.IDEQ(offPol.ID)).Only(ctx)
	if offPolAfter.NextCheckAt <= now.Unix() {
		t.Fatalf("expected offline policy next_check_at pushed forward, got %d (now=%d)", offPolAfter.NextCheckAt, now.Unix())
	}

	// Idle zero-write: second scheduler tick must NOT create any new runs.
	beforeCount, _ := db.PatrolRun.Query().Count(ctx)
	runDuePatrols(ctx, srv)
	afterCount, _ := db.PatrolRun.Query().Count(ctx)
	if afterCount != beforeCount {
		t.Fatalf("expected idle zero-write on second scheduler tick, runs %d -> %d", beforeCount, afterCount)
	}
}
