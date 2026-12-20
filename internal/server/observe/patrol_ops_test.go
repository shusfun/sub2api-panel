package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"sub2api-panel/ent"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func assertObserveProblem(t *testing.T, err error, wantStatus int, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected Problem(%d, %q), got nil", wantStatus, wantCode)
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem, got %T (%v)", err, err)
	}
	if prob.Status != wantStatus {
		t.Fatalf("expected HTTP status %d, got %d (code=%q)", wantStatus, prob.Status, prob.Code)
	}
	if wantCode != "" && prob.Code != wantCode {
		t.Fatalf("expected code %q, got %q", wantCode, prob.Code)
	}
}

func TestPatrolAccountBreakdownAndPrivacyProjection(t *testing.T) {
	runs := []*ent.PatrolRun{
		{ID: 1, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "ok"},
		{ID: 2, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "degraded"},
		{ID: 3, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "failed"},
		{ID: 4, GroupName: "Prod", AccountID: 10, AccountName: "Site-A", Verdict: "skipped_idle"},
		{ID: 5, GroupName: "Prod", AccountID: 20, AccountName: "Site-B", Verdict: "ok"},
	}
	bd := buildPatrolAccountBreakdown(runs)
	if len(bd) != 2 {
		t.Fatalf("expected 2 account breakdowns, got %d", len(bd))
	}
	if bd[0].AccountID != 10 || bd[0].TotalRuns != 3 || bd[0].OkRuns != 1 || bd[0].DegradedRuns != 1 || bd[0].FailedRuns != 1 {
		t.Fatalf("unexpected breakdown[0]: %+v", bd[0])
	}
	if bd[0].HealthyRate == nil || *bd[0].HealthyRate != 50 {
		t.Fatalf("expected healthy_rate 50, got %v", bd[0].HealthyRate)
	}

	pubRaw, _ := json.Marshal(projectPatrolRunDetail(runs[0], false))
	if strings.Contains(string(pubRaw), "routed_account_id") || strings.Contains(string(pubRaw), "routed_account_name") || strings.Contains(string(pubRaw), "Site-A") {
		t.Fatalf("non-admin patrol run detail leaked upstream account: %s", pubRaw)
	}
	admRaw, _ := json.Marshal(projectPatrolRunDetail(runs[0], true))
	if !strings.Contains(string(admRaw), `"routed_account_id":10`) || !strings.Contains(string(admRaw), `"routed_account_name":"Site-A"`) {
		t.Fatalf("admin patrol run detail missing routed account: %s", admRaw)
	}
}

func TestObserveAuthorizationAndBoundaries(t *testing.T) {
	s := &core.Server{}
	viewerSite1 := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       10,
			Email:    "viewer@example.com",
			RoleCode: platform.RoleViewer,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: 1}},
		},
	}
	opSite1 := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       20,
			Email:    "op@example.com",
			RoleCode: platform.RoleOperator,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
		},
	}

	t.Run("unauthorized site_id returns 403 on overview and ops", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/overview?site_id=99", nil)
		assertObserveProblem(t, adminOverview(s)(rec, req, viewerSite1), http.StatusForbidden, "forbidden")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, "/api/admin/ops/overview?site_id=99", nil)
		assertObserveProblem(t, opsOverview(s)(rec, req, viewerSite1), http.StatusForbidden, "forbidden")
	})

	t.Run("viewer denied on pool write and probe routes", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/patrol/policies/1/mint-key", nil)
		req.SetPathValue("id", "1")
		assertObserveProblem(t, adminMintPatrolPolicyKey(s)(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")

		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodPost, "/api/admin/groups/1/probe-pass", nil)
		req.SetPathValue("id", "1")
		assertObserveProblem(t, adminMintGroupProbePass(s)(rec, req, viewerSite1), http.StatusForbidden, "not_allowed")
	})

	t.Run("operator probe mint returns 501 moved to gate", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/admin/groups/1/probe-pass", nil)
		req.SetPathValue("id", "1")
		assertObserveProblem(t, adminMintGroupProbePass(s)(rec, req, opSite1), http.StatusNotImplemented, "not_implemented")
	})

	t.Run("stream snapshots reject invalid actor", func(t *testing.T) {
		if _, err := BuildUsageStreamSnapshot(s)(context.Background(), "", "period=7d&actor=0"); err == nil {
			t.Fatal("expected error for actor=0")
		}
		if _, err := BuildOpsStreamSnapshot(s)(context.Background(), "", "time_range=1h"); err == nil {
			t.Fatal("expected error for missing actor")
		}
	})

	t.Run("empty center DB returns zeroed overview without mock calls", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/admin/overview?site_id=1", nil)
		if err := adminOverview(s)(rec, req, viewerSite1); err != nil {
			t.Fatalf("adminOverview error: %v", err)
		}
		var out adminOverviewView
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(out.Trend) != 0 || out.Codes.Total != 0 {
			t.Fatalf("unexpected overview with nil DB: %+v", out)
		}
	})

	t.Run("ops overview and concurrency with nil DB return empty views", func(t *testing.T) {
		ov, err := fetchOpsOverview(s, context.Background(), true, nil, url.Values{"time_range": {"1h"}})
		if err != nil {
			t.Fatalf("fetchOpsOverview error: %v", err)
		}
		if ov.Overview.RequestCountTotal != 0 {
			t.Fatalf("expected 0 requests, got %d", ov.Overview.RequestCountTotal)
		}
		conc, err := fetchOpsConcurrency(s, context.Background(), true, nil, url.Values{"time_range": {"1h"}})
		if err != nil {
			t.Fatalf("fetchOpsConcurrency error: %v", err)
		}
		if conc.Enabled || len(conc.Accounts) != 0 {
			t.Fatalf("unexpected concurrency view with nil DB: %+v", conc)
		}
	})
}
