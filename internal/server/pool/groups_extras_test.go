package pool

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sub2api-panel/ent"
	"sub2api-panel/ent/auditevent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	gatesitecall "sub2api-panel/internal/gate/exec/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestGroupLiveCapabilityAndRPMOverrides(t *testing.T) {
	hub, siteID, cleanup := startFakeGate(t, func(params fleetproto.SiteCallParams) (json.RawMessage, error) {
		switch params.EndpointID {
		case "pool.groups.live_capability":
			return json.RawMessage(`{"code":0,"data":{"supported":false,"reason":"runtime disabled"}}`), nil
		case "pool.group.rpm_overrides.set":
			return json.RawMessage(`{"code":0,"data":{"message":"RPM overrides updated successfully"}}`), nil
		case "pool.group.rpm_overrides.clear":
			return json.RawMessage(`{"code":0,"data":{"message":"RPM overrides cleared successfully"}}`), nil
		default:
			return nil, errors.New("sitecall_unknown_endpoint")
		}
	})
	defer cleanup()

	db := ent.NewClient(ent.Driver(&fakeEntDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"operators"`):
				return operator.Columns, [][]any{{
					int64(1), "owner@example.com", "Owner", "hash", "", false, int64(0), int64(0),
					`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
				}}, nil
			case strings.Contains(query, `"operator_site_grants"`):
				return operatorsitegrant.Columns, nil, nil
			case strings.Contains(query, `"audit_events"`):
				return []string{auditevent.FieldID}, [][]any{{int64(1)}}, nil
			case strings.Contains(query, `"sites"`):
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == "site-alpha" {
					return []string{site.FieldID}, [][]any{{siteID}}, nil
				}
				return []string{site.FieldID}, nil, nil
			default:
				return nil, nil, nil
			}
		},
	}))

	h := &handler{s: &core.Server{GateHub: hub, SiteCalls: sitecall.DefaultRegistry(), Database: db}}
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}
	otherOp := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: siteID + 99}},
	}}

	// live-capability
	capReq := httptest.NewRequest(http.MethodGet, "/api/admin/groups/live-capability?site_key=site-alpha", nil)
	capRec := httptest.NewRecorder()
	if err := h.adminGroupLiveCapability(capRec, capReq, ownerAuth()); err != nil {
		t.Fatalf("live capability error: %v", err)
	}
	if !strings.Contains(capRec.Body.String(), `"supported":false`) || !strings.Contains(capRec.Body.String(), `"reason":"runtime disabled"`) {
		t.Fatalf("unexpected live capability response: %s", capRec.Body.String())
	}
	assertProblemStatus(t, h.adminGroupLiveCapability(httptest.NewRecorder(), capReq, otherOp), http.StatusForbidden, "forbidden")

	badCap := httptest.NewRequest(http.MethodGet, "/api/admin/groups/live-capability?site_key=bad!key", nil)
	assertProblemStatus(t, h.adminGroupLiveCapability(httptest.NewRecorder(), badCap, ownerAuth()), http.StatusBadRequest, "invalid_input")

	// rpm-overrides PUT (including null clear)
	setReq := httptest.NewRequest(http.MethodPut, "/api/admin/groups/8/rpm-overrides?site_key=site-alpha", strings.NewReader(`{"entries":[{"user_id":5,"rpm_override":120},{"user_id":6,"rpm_override":null}]}`))
	setReq.Header.Set("Content-Type", "application/json")
	setReq.SetPathValue("id", "8")
	if err := h.setGroupRPMOverrides(httptest.NewRecorder(), setReq, ownerAuth()); err != nil {
		t.Fatalf("set rpm overrides error: %v", err)
	}
	assertProblemStatus(t, h.setGroupRPMOverrides(httptest.NewRecorder(), setReq, viewer), http.StatusForbidden, "not_allowed")

	for _, body := range []string{
		`{"entries":[]}`,
		`{"entries":[{"user_id":0,"rpm_override":10}]}`,
		`{"entries":[{"user_id":5,"rpm_override":-1}]}`,
	} {
		br := httptest.NewRequest(http.MethodPut, "/api/admin/groups/8/rpm-overrides?site_key=site-alpha", strings.NewReader(body))
		br.Header.Set("Content-Type", "application/json")
		br.SetPathValue("id", "8")
		assertProblemStatus(t, h.setGroupRPMOverrides(httptest.NewRecorder(), br, ownerAuth()), http.StatusBadRequest, "invalid_input")
	}

	// rpm-overrides DELETE
	clrReq := httptest.NewRequest(http.MethodDelete, "/api/admin/groups/8/rpm-overrides?site_key=site-alpha", nil)
	clrReq.SetPathValue("id", "8")
	if err := h.clearGroupRPMOverrides(httptest.NewRecorder(), clrReq, ownerAuth()); err != nil {
		t.Fatalf("clear rpm overrides error: %v", err)
	}
	assertProblemStatus(t, h.clearGroupRPMOverrides(httptest.NewRecorder(), clrReq, viewer), http.StatusForbidden, "not_allowed")

	// Offline Gate -> 503
	offlineH := &handler{s: &core.Server{Database: db, SiteCalls: sitecall.DefaultRegistry()}}
	assertProblemStatus(t, offlineH.adminGroupLiveCapability(httptest.NewRecorder(), capReq, ownerAuth()), http.StatusServiceUnavailable, "")
	assertProblemStatus(t, offlineH.clearGroupRPMOverrides(httptest.NewRecorder(), clrReq, ownerAuth()), http.StatusServiceUnavailable, "")

	// Gate & center parity
	gateReg := gatesitecall.NewRegistry()
	gatesitecall.RegisterPool(gateReg)
	centerReg := sitecall.NewRegistry()
	sitecall.RegisterPool(centerReg)
	for _, id := range []string{"pool.groups.live_capability", "pool.group.rpm_overrides.set", "pool.group.rpm_overrides.clear"} {
		if _, ok := gateReg.Lookup(id); !ok {
			t.Fatalf("missing gate entry %q", id)
		}
		if _, err := centerReg.Map(id, json.RawMessage(`{}`)); errors.Is(err, sitecall.ErrNoMapper) {
			t.Fatalf("missing center mapper %q", id)
		}
	}
}
