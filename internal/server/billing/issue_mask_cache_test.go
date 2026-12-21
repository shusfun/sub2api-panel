package billing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/issue"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestIssueCodeMaskCacheBoundsAndTTL(t *testing.T) {
	var c issueCodeMaskCache
	now := time.Now()
	c.set(1, 10, "••••••••ABCD", now)
	if got, ok := c.get(1, 10, now.Add(time.Minute)); !ok || got != "••••••••ABCD" {
		t.Fatalf("expected hit, got %q ok=%v", got, ok)
	}
	if _, ok := c.get(1, 10, now.Add(issueCodeMaskHitTTL+time.Second)); ok {
		t.Fatal("expected hit to expire after TTL")
	}
	c.set(1, 11, "", now)
	if got, ok := c.get(1, 11, now.Add(10*time.Second)); !ok || got != "" {
		t.Fatalf("expected cached miss, got %q ok=%v", got, ok)
	}
	if _, ok := c.get(1, 11, now.Add(issueCodeMaskMissTTL+time.Second)); ok {
		t.Fatal("expected miss to expire after miss TTL")
	}
	for i := int64(1); i <= issueCodeMaskCacheMax+50; i++ {
		c.set(2, i, "••••••••1234", now)
	}
	if len(c.entries) > issueCodeMaskCacheMax {
		t.Fatalf("cache exceeded max bound: %d > %d", len(c.entries), issueCodeMaskCacheMax)
	}
}

func TestListIssuesResolvesCodeMaskAndActorName(t *testing.T) {
	var listCalls int
	gateSrv, siteID, _, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var params fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &params)
		if params.EndpointID == "redeem.list" {
			listCalls++
			return true, json.RawMessage(`{"code":0,"data":{"items":[
				{"id":901,"code":"SECRET-PLAIN-TEXT-0901","type":"balance","value":50,"status":"used","created_at":"2026-11-20T09:00:00Z"},
				{"id":911,"code":"SECRET-PLAIN-TEXT-0911","type":"invitation","value":0,"status":"unused","created_at":"2026-11-20T10:00:00Z"}
			],"total":2,"pages":1}}`), nil
		}
		return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
	})
	defer cleanup()

	now := time.Now().Unix()
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, "COUNT"):
				return []string{"count"}, [][]any{{int64(2)}}, nil
			case strings.Contains(query, `"issues"`):
				cols := []string{
					issue.FieldID, issue.FieldOp, issue.FieldActor, issue.FieldSiteID, issue.FieldKind,
					issue.FieldAmount, issue.FieldFaceValueMicros, issue.FieldBatchType, issue.FieldUnitReceivedMicros,
					issue.FieldBonusMicros, issue.FieldBonusStatus, issue.FieldBonusUsedBy, issue.FieldBonusUsedAt,
					issue.FieldBonusOpID, issue.FieldBonusError, issue.FieldBonusCreditedAt, issue.FieldGrantEpoch,
					issue.FieldState, issue.FieldCodeID, issue.FieldCreated, issue.FieldTrace, issue.FieldRefunded,
				}
				rows := [][]any{
					{1, "op_bal", int64(7), siteID, "balance", int64(5000), int64(50_000_000), fleetstore.BatchTypeShopSale, int64(45_000_000), int64(0), "", nil, nil, "", "", nil, int64(0), "issued", int64(901), now, "tr-1", false},
					{2, "op_inv", int64(99), siteID, "invitation", int64(0), int64(0), "", int64(0), int64(5_000_000), fleetstore.BonusStatusInactive, nil, nil, "", "", nil, int64(0), "issued", int64(911), now - 10, "tr-2", false},
				}
				return cols, rows, nil
			case strings.Contains(query, `"sites"`):
				return []string{site.FieldID, site.FieldSiteKey}, [][]any{{siteID, "site-alpha"}}, nil
			case strings.Contains(query, `"operators"`):
				return []string{operator.FieldID, operator.FieldDisplayName, operator.FieldEmail}, [][]any{{7, "Alice", "alice@example.test"}}, nil
			default:
				return nil, nil, nil
			}
		},
	}))

	h := &handler{s: &core.Server{Database: db, GateHub: gateSrv.GateHub, SiteCalls: gateSrv.SiteCalls}}
	selfAuth := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 99, DisplayName: "Standalone Admin", Email: "root@example.test",
		RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	rec := httptest.NewRecorder()
	if err := h.listIssues(rec, httptest.NewRequest(http.MethodGet, "/api/issues", nil), selfAuth); err != nil {
		t.Fatalf("listIssues failed: %v", err)
	}
	if strings.Contains(rec.Body.String(), "SECRET-PLAIN-TEXT") {
		t.Fatalf("plaintext code leaked in /api/issues response: %s", rec.Body.String())
	}
	var got struct {
		Items []platform.IssueEvent `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(got.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(got.Items))
	}
	if got.Items[0].ActorName != "Alice" || got.Items[0].CodeMask != "••••••••0901" {
		t.Fatalf("unexpected item 0: %+v", got.Items[0])
	}
	if got.Items[1].ActorName != "Standalone Admin" || got.Items[1].CodeMask != "••••••••0911" {
		t.Fatalf("unexpected item 1: %+v", got.Items[1])
	}

	// Second call hits cache and does not call redeem.list again.
	rec2 := httptest.NewRecorder()
	if err := h.listIssues(rec2, httptest.NewRequest(http.MethodGet, "/api/issues", nil), selfAuth); err != nil {
		t.Fatalf("second listIssues failed: %v", err)
	}
	if listCalls != 1 {
		t.Fatalf("expected 1 redeem.list call due to cache, got %d", listCalls)
	}
}

func TestRetryInviteBonusRejectsForbiddenAndEmptyBodyAllowed(t *testing.T) {
	const opID = "11111111-1111-4111-8111-111111111111"
	now := time.Now().Unix()
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"operators"`):
				return operator.Columns, [][]any{{
					int64(1), "owner@example.test", "Owner", "hash", "", false, int64(0), int64(0),
					`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
				}}, nil
			case strings.Contains(query, `"issues"`):
				cols := []string{
					issue.FieldID, issue.FieldOp, issue.FieldActor, issue.FieldSiteID, issue.FieldKind,
					issue.FieldAmount, issue.FieldFaceValueMicros, issue.FieldBatchType, issue.FieldUnitReceivedMicros,
					issue.FieldBonusMicros, issue.FieldBonusStatus, issue.FieldBonusUsedBy, issue.FieldBonusUsedAt,
					issue.FieldBonusOpID, issue.FieldBonusError, issue.FieldBonusCreditedAt, issue.FieldGrantEpoch,
					issue.FieldState, issue.FieldCodeID, issue.FieldCreated, issue.FieldTrace, issue.FieldRefunded,
				}
				rows := [][]any{
					{1, opID, int64(1), int64(1), "invitation", int64(0), int64(0), "", int64(0), int64(5_000_000), fleetstore.BonusStatusCredited, int64(2), now, "invite-bonus:site-alpha:913", "", now, int64(0), "issued", int64(913), now, "tr-1", false},
				}
				return cols, rows, nil
			default:
				return nil, nil, nil
			}
		},
	}))
	gateSrv, _, _, cleanup := startFakeGate(t, func(fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		return false, nil, &fleetproto.CommandError{Code: "unexpected"}
	})
	defer cleanup()
	h := &handler{s: &core.Server{Database: db, GateHub: gateSrv.GateHub}}

	// Issuer cannot retry bonus -> 403 not_allowed.
	issuer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: 1}},
	}}
	reqForbid := httptest.NewRequest(http.MethodPost, "/api/admin/issues/"+opID+"/retry-bonus", nil)
	reqForbid.SetPathValue("operation", opID)
	assertProblemStatus(t, h.retryInviteBonus(httptest.NewRecorder(), reqForbid, issuer), http.StatusForbidden, "not_allowed")

	// Owner with empty body succeeds (idempotent already-credited).
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	reqOK := httptest.NewRequest(http.MethodPost, "/api/admin/issues/"+opID+"/retry-bonus", strings.NewReader(""))
	reqOK.SetPathValue("operation", opID)
	recOK := httptest.NewRecorder()
	if err := h.retryInviteBonus(recOK, reqOK, owner); err != nil {
		t.Fatalf("expected nil err for owner empty body, got %v", err)
	}
	if !strings.Contains(recOK.Body.String(), `"credited"`) {
		t.Fatalf("unexpected retry-bonus response: %s", recOK.Body.String())
	}

	_ = context.Background()
}
