package observe

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"sub2api-panel/ent/operator"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platform/pgtest"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

func TestCenterUsageStreamRevocationAndScopeIsolation(t *testing.T) {
	scopedURL := pgtest.IsolatedURL(t, "center_sse")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, err := platform.OpenDatabase(ctx, scopedURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	now := time.Now().Truncate(time.Second)
	op, err := db.Operator.Create().
		SetEmail("admin@example.test").
		SetDisplayName("Owner").
		SetPasswordHash("test-hash").
		SetTotpSecretEnc("").
		SetTotpEnabled(false).
		SetStatus(operator.StatusActive).
		SetRoleCode(operator.RoleCodeOwner).
		SetCreatedAt(now.Unix()).
		SetUpdatedAt(now.Unix()).
		Save(ctx)
	if err != nil {
		t.Fatal(err)
	}

	sessions := platform.NewSessionsWithStores(db, nil, "0123456789abcdef0123456789abcdef-center-sse")
	cookieA, sessA, err := sessions.Create(ctx, now, int64(op.ID), platform.SessionMeta{IP: "127.0.0.1", UserAgent: "Chrome/131"})
	if err != nil {
		t.Fatal(err)
	}
	_, sessB, err := sessions.Create(ctx, now, int64(op.ID), platform.SessionMeta{IP: "127.0.0.2", UserAgent: "Firefox/135"})
	if err != nil {
		t.Fatal(err)
	}

	s := &core.Server{
		Role:     core.DeployRoleCenter,
		Origin:   "http://127.0.0.1:28741",
		Database: db,
		Sessions: sessions,
	}
	s.UsageHub = core.NewUsageStreamHub(BuildUsageStreamSnapshot(s))
	s.UsageHub.Interval = 30 * time.Millisecond

	mux := http.NewServeMux()
	RegisterRoutes(mux, s)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	// Verify distinct center sessions and standalone sessions never share scope keys.
	oc, err := official.NewClient(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	saMgr := standalone.NewSessionManager(nil, platform.NewSecretBox("center-vs-standalone-secret-32b!"), oc)
	_, saSess, err := saMgr.Create(ctx, now, standalone.Identity{
		UserID: int64(op.ID),
		Role:   standalone.RoleAdmin,
		Email:  "admin@example.test",
	}, standalone.Tokens{Access: "at-sa"}, standalone.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	q := url.Values{"period": {"today"}, "granularity": {"hour"}, "user_id": {"all"}}
	scopeCenterA := DashboardScopeForPrincipal(s, core.CenterSessionPrincipalRef(sessA), q, true)
	scopeCenterB := DashboardScopeForPrincipal(s, core.CenterSessionPrincipalRef(sessB), q, true)
	scopeStandalone := DashboardScopeForPrincipal(s, core.StandalonePrincipalRef(saSess), q, true)
	if scopeCenterA == scopeCenterB {
		t.Fatalf("distinct center sessions must not share usage scope: %s", scopeCenterA)
	}
	if scopeCenterA == scopeStandalone || scopeCenterB == scopeStandalone {
		t.Fatalf("center and standalone sessions must not share usage scope")
	}

	// Open center usage SSE stream with session A.
	streamCtx, streamCancel := context.WithTimeout(ctx, 5*time.Second)
	defer streamCancel()
	const streamPath = "/api/admin/usage/stream?period=today&granularity=hour"
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, ts.URL+streamPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: platform.CookieName, Value: cookieA})
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE response, got %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	first := readNextSSEEvent(t, scanner)
	if first.Event != "snapshot" {
		t.Fatalf("expected first SSE event=snapshot, got %+v", first)
	}

	// Unrevoked session stays open across multiple sampling intervals.
	time.Sleep(120 * time.Millisecond)
	if err := sessions.Verify(ctx, sessA, time.Now()); err != nil {
		t.Fatalf("expected unrevoked center session to stay valid: %v", err)
	}

	// Revoke session A: open SSE stream must emit unavailable/sign_in_required and close.
	sessions.Revoke(ctx, sessA)
	second := readNextSSEEvent(t, scanner)
	if second.Event != "unavailable" {
		t.Fatalf("expected unavailable event after revoke, got %+v", second)
	}
	var errPayload struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(second.Data), &errPayload); err != nil || errPayload.Reason != "sign_in_required" {
		t.Fatalf("expected reason=sign_in_required after revoke, got %s (%v)", second.Data, err)
	}
	if scanner.Scan() {
		t.Fatalf("expected stream to close after unavailable/sign_in_required, got extra line: %q", scanner.Text())
	}

	// Reopening with the revoked cookie fails immediately with HTTP 401.
	reopenReq, _ := http.NewRequestWithContext(streamCtx, http.MethodGet, ts.URL+streamPath, nil)
	reopenReq.AddCookie(&http.Cookie{Name: platform.CookieName, Value: cookieA})
	reopenResp, err := ts.Client().Do(reopenReq)
	if err != nil {
		t.Fatal(err)
	}
	reopenResp.Body.Close()
	if reopenResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on revoked reopen, got %d", reopenResp.StatusCode)
	}
}
