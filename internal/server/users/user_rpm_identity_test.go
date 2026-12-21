package users

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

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

type usersStepUpDriver struct {
	sites map[string]int64
}

func (d *usersStepUpDriver) Close() error                                 { return nil }
func (d *usersStepUpDriver) Dialect() string                              { return dialect.Postgres }
func (d *usersStepUpDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *usersStepUpDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *usersStepUpDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	switch {
	case strings.Contains(query, `"operators"`):
		rows := [][]any{{
			int64(1), "owner@panel.test", "Owner", "hash", "", false, int64(0), int64(0),
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
		}}
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: operator.Columns, data: rows}}
	case strings.Contains(query, `"operator_site_grants"`):
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: operatorsitegrant.Columns, data: nil}}
	case strings.Contains(query, `"audit_events"`):
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: []string{auditevent.FieldID}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"sites"`):
		var rows [][]any
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, exists := d.sites[key]; exists {
					rows = append(rows, []any{id})
				}
			}
		}
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: []string{site.FieldID}, data: rows}}
	case strings.Contains(query, `"site_users"`):
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: []string{"count"}, data: nil}}
	default:
		*out = entsql.Rows{ColumnScanner: &fakeUserSiteRows{cols: []string{"count"}, data: [][]any{{int64(0)}}}}
	}
	return nil
}

func TestUsersSubscriptionsNewEndpoints(t *testing.T) {
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		switch p.EndpointID {
		case "subscriptions.progress":
			return true, json.RawMessage(`{"code":0,"data":{"id":3,"group_name":"Pro","expires_at":"2027-01-01T00:00:00Z","expires_in_days":12,"daily":{"limit_usd":10,"used_usd":2.5,"remaining_usd":7.5,"percentage":25,"window_start":"2026-12-20T00:00:00Z","resets_at":"2026-12-21T00:00:00Z","resets_in_seconds":3600}}}`), nil
		case "subscriptions.delete":
			return true, json.RawMessage(`{"code":0,"data":{"message":"Subscription revoked successfully"}}`), nil
		case "users.rpm_status":
			return true, json.RawMessage(`{"code":0,"data":{"user_rpm_used":5,"user_rpm_limit":60,"per_group":[{"group_id":2,"group_name":"Pro","used":3,"limit":30,"source":"group"}]}}`), nil
		case "users.auth_identities.bind":
			return true, json.RawMessage(`{"code":0,"data":{"user_id":7,"provider_type":"oidc","provider_key":"corp","provider_subject":"sub-123","metadata":{"secret_raw":"drop-me"},"created_at":"2026-12-20T00:00:00Z","updated_at":"2026-12-20T00:00:00Z"}}`), nil
		default:
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
	})
	defer cleanup()
	s.Database = ent.NewClient(ent.Driver(&usersStepUpDriver{sites: map[string]int64{siteKey: siteID}}))

	h := &handler{s: s}
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, Email: "owner@panel.test", RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}
	otherOp := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: siteID + 99}},
	}}

	// 1. subscriptions.progress
	req := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions/3/progress?site_key="+siteKey, nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	if err := h.adminSubscriptionProgress(rec, req, owner); err != nil {
		t.Fatalf("progress error: %v", err)
	}
	if !strings.Contains(rec.Body.String(), `"group_name":"Pro"`) {
		t.Fatalf("unexpected progress payload: %s", rec.Body.String())
	}
	assertProblemStatus(t, h.adminSubscriptionProgress(httptest.NewRecorder(), req, otherOp), http.StatusForbidden, "forbidden")

	badReq := httptest.NewRequest(http.MethodGet, "/api/admin/subscriptions/0/progress?site_key="+siteKey, nil)
	badReq.SetPathValue("id", "0")
	assertProblemStatus(t, h.adminSubscriptionProgress(httptest.NewRecorder(), badReq, owner), http.StatusBadRequest, "invalid_input")

	// 2. subscriptions.delete
	delReq := httptest.NewRequest(http.MethodDelete, "/api/admin/subscriptions/3?site_key="+siteKey, nil)
	delReq.SetPathValue("id", "3")
	if err := h.deleteAdminSubscription(httptest.NewRecorder(), delReq, owner); err != nil {
		t.Fatalf("delete subscription error: %v", err)
	}
	assertProblemStatus(t, h.deleteAdminSubscription(httptest.NewRecorder(), delReq, viewer), http.StatusForbidden, "not_allowed")

	badDel := httptest.NewRequest(http.MethodDelete, "/api/admin/subscriptions/3?site_key="+siteKey, strings.NewReader(`{invalid`))
	badDel.SetPathValue("id", "3")
	assertProblemStatus(t, h.deleteAdminSubscription(httptest.NewRecorder(), badDel, owner), http.StatusBadRequest, "invalid_input")

	// 3. users.rpm_status
	rpmReq := httptest.NewRequest(http.MethodGet, "/api/admin/users/7/rpm-status?site_key="+siteKey, nil)
	rpmReq.SetPathValue("user", "7")
	rpmRec := httptest.NewRecorder()
	if err := h.adminUserRPMStatus(rpmRec, rpmReq, owner); err != nil {
		t.Fatalf("rpm-status error: %v", err)
	}
	if !strings.Contains(rpmRec.Body.String(), `"user_rpm_used":5`) {
		t.Fatalf("unexpected rpm-status: %s", rpmRec.Body.String())
	}
	assertProblemStatus(t, h.adminUserRPMStatus(httptest.NewRecorder(), rpmReq, otherOp), http.StatusForbidden, "forbidden")

	// 4. users.auth_identities.bind (verifies untyped metadata is stripped)
	bindReq := httptest.NewRequest(http.MethodPost, "/api/admin/users/7/auth-identities?site_key="+siteKey, strings.NewReader(`{"provider_type":"oidc","provider_key":"corp","provider_subject":"sub-123"}`))
	bindReq.Header.Set("Content-Type", "application/json")
	bindReq.SetPathValue("user", "7")
	bindRec := httptest.NewRecorder()
	if err := h.bindUserAuthIdentity(bindRec, bindReq, owner); err != nil {
		t.Fatalf("bind auth identity error: %v", err)
	}
	if strings.Contains(bindRec.Body.String(), "secret_raw") {
		t.Fatalf("untyped metadata leaked: %s", bindRec.Body.String())
	}
	assertProblemStatus(t, h.bindUserAuthIdentity(httptest.NewRecorder(), bindReq, viewer), http.StatusForbidden, "not_allowed")

	for _, body := range []string{
		`{"provider_type":"passkey","provider_key":"k","provider_subject":"s"}`,
		`{"provider_type":"oidc","provider_key":"","provider_subject":"s"}`,
		`{"provider_type":"oidc","provider_key":"k","provider_subject":"   "}`,
	} {
		br := httptest.NewRequest(http.MethodPost, "/api/admin/users/7/auth-identities?site_key="+siteKey, strings.NewReader(body))
		br.Header.Set("Content-Type", "application/json")
		br.SetPathValue("user", "7")
		assertProblemStatus(t, h.bindUserAuthIdentity(httptest.NewRecorder(), br, owner), http.StatusBadRequest, "invalid_input")
	}

	// 5. Offline Gate returns 503
	offlineSrv := &core.Server{Database: s.Database, SiteCalls: sitecall.DefaultRegistry()}
	offlineH := &handler{s: offlineSrv}
	err := offlineH.adminSubscriptionProgress(httptest.NewRecorder(), req, owner)
	assertProblemStatus(t, err, http.StatusServiceUnavailable, "")
	err = offlineH.adminUserRPMStatus(httptest.NewRecorder(), rpmReq, owner)
	assertProblemStatus(t, err, http.StatusServiceUnavailable, "")

	// 6. Verify Gate allowlist & center mapper parity
	gateReg := gatesitecall.NewRegistry()
	gatesitecall.RegisterUsersBilling(gateReg)
	centerReg := sitecall.NewRegistry()
	sitecall.RegisterUsersBilling(centerReg)
	for _, id := range []string{
		"subscriptions.delete", "subscriptions.progress",
		"users.rpm_status", "users.auth_identities.bind",
		"payment.dashboard", "payment.config.get", "payment.config.update",
		"payment.plans.list", "payment.plans.create", "payment.plans.update", "payment.plans.delete",
		"payment.providers.list", "payment.providers.create", "payment.providers.update", "payment.providers.delete",
	} {
		if _, ok := gateReg.Lookup(id); !ok {
			t.Fatalf("missing gate allowlist entry %q", id)
		}
		if _, err := centerReg.Map(id, json.RawMessage(`{}`)); errors.Is(err, sitecall.ErrNoMapper) {
			t.Fatalf("missing center mapper for %q", id)
		}
	}
}

func TestAdminUserDetailProjectionAndAuth(t *testing.T) {
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		switch p.EndpointID {
		case "users.get":
			if p.PathParams["id"] == "99" {
				// Return mismatched user ID to verify 502 guard.
				return true, json.RawMessage(`{"code":0,"data":{"id":7,"email":"wrong@example.com","role":"user","status":"active"}}`), nil
			}
			return true, json.RawMessage(`{"code":0,"data":{"id":7,"email":"alice@example.com","username":"alice","role":"user","status":"active","balance":12.345678,"frozen_balance":1.25,"total_recharged":100,"concurrency":5,"current_concurrency":2,"rpm_limit":60,"allowed_groups":[2],"restrict_public_groups":true,"notes":"VIP","last_used_at":"2026-12-20T01:00:00Z","last_active_at":"2026-12-20T01:05:00Z","created_at":"2026-12-01T00:00:00Z","password_hash":"secret-hash","totp_secret":"secret-totp","access_token":"secret-tok"}}`), nil
		case "groups.all":
			return true, json.RawMessage(`{"code":0,"data":[{"id":2,"name":"Pro Exclusive","platform":"anthropic","status":"active","is_exclusive":true}]}`), nil
		default:
			return true, json.RawMessage(`{"code":0,"data":{}}`), nil
		}
	})
	defer cleanup()
	h := &handler{s: s}

	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}
	noAccess := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: siteID}},
	}}

	// Allowed read for viewer on authorized site.
	req := httptest.NewRequest(http.MethodGet, "/api/admin/users/7?site_key="+siteKey, nil)
	req.SetPathValue("user", "7")
	rec := httptest.NewRecorder()
	if err := h.adminUserDetail(rec, req, viewer); err != nil {
		t.Fatalf("adminUserDetail error: %v", err)
	}
	raw := rec.Body.String()
	for _, forbidden := range []string{`"site_id"`, `"password_hash"`, `"totp_secret"`, `"access_token"`, `"balance":`} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("adminUserDetail leaked forbidden field %s: %s", forbidden, raw)
		}
	}
	var got adminUserDetailView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode adminUserDetail: %v", err)
	}
	if got.SiteKey != siteKey || got.ID != 7 || got.BalanceMicros == nil || *got.BalanceMicros != 12345678 {
		t.Fatalf("unexpected detail projection: %+v", got)
	}
	if got.FrozenBalanceMicros == nil || *got.FrozenBalanceMicros != 1250000 {
		t.Fatalf("unexpected frozen balance micros: %+v", got.FrozenBalanceMicros)
	}
	if got.TotalRechargedMicros == nil || *got.TotalRechargedMicros != 100000000 {
		t.Fatalf("unexpected total recharged micros: %+v", got.TotalRechargedMicros)
	}
	if len(got.AllowedGroupItems) != 1 || got.AllowedGroupItems[0].Name != "Pro Exclusive" || !got.AllowedGroupItems[0].IsExclusive {
		t.Fatalf("expected resolved exclusive group item, got %+v", got.AllowedGroupItems)
	}

	// Denied for issuer lacking user.read (403, not 400).
	assertProblemStatus(t, h.adminUserDetail(httptest.NewRecorder(), req, noAccess), http.StatusForbidden, "not_allowed")

	// Reject legacy numeric site_id param (400).
	badSiteReq := httptest.NewRequest(http.MethodGet, "/api/admin/users/7?site_id=1", nil)
	badSiteReq.SetPathValue("user", "7")
	assertProblemStatus(t, h.adminUserDetail(httptest.NewRecorder(), badSiteReq, viewer), http.StatusBadRequest, "")

	// Reject invalid user id (400).
	badIDReq := httptest.NewRequest(http.MethodGet, "/api/admin/users/0?site_key="+siteKey, nil)
	badIDReq.SetPathValue("user", "0")
	assertProblemStatus(t, h.adminUserDetail(httptest.NewRecorder(), badIDReq, viewer), http.StatusBadRequest, "")

	// Upstream mismatched ID returns 502.
	mismatchReq := httptest.NewRequest(http.MethodGet, "/api/admin/users/99?site_key="+siteKey, nil)
	mismatchReq.SetPathValue("user", "99")
	assertProblemStatus(t, h.adminUserDetail(httptest.NewRecorder(), mismatchReq, viewer), http.StatusBadGateway, "invalid_upstream")
}

func TestAdminUserMicrosEndpointsAndValidation(t *testing.T) {
	var lastEndpoint string
	var lastBody string
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		lastEndpoint = p.EndpointID
		lastBody = string(p.Body)
		switch p.EndpointID {
		case "users.list":
			return true, json.RawMessage(`{"code":0,"data":{"items":[{"id":7,"email":"alice@example.com","role":"user","status":"active","balance":15.5}],"pages":1,"total":1}}`), nil
		case "users.create":
			return true, json.RawMessage(`{"code":0,"data":{"id":8,"email":"bob@example.com","role":"user","status":"active","balance":5.0}}`), nil
		case "users.update":
			return true, json.RawMessage(`{"code":0,"data":{"id":7,"email":"alice@example.com","role":"user","status":"disabled","balance":15.5}}`), nil
		case "users.balance.adjust":
			return true, json.RawMessage(`{"code":0,"data":{"id":7,"email":"alice@example.com","role":"user","status":"active","balance":27.845678}}`), nil
		case "users.balance.history":
			return true, json.RawMessage(`{"code":0,"data":{"items":[{"id":1,"type":"admin_balance","value":12.345678,"status":"used","notes":"topup","used_at":null,"created_at":"2026-12-20T00:00:00Z"}],"pages":1,"total":1}}`), nil
		default:
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
	})
	defer cleanup()
	s.Database = ent.NewClient(ent.Driver(&usersStepUpDriver{sites: map[string]int64{siteKey: siteID}}))

	h := &handler{s: s}
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, Email: "owner@panel.test", RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}

	// 1. adminUsersList emits balance_micros without float balance.
	listRec := httptest.NewRecorder()
	if err := h.adminUsersList(listRec, httptest.NewRequest(http.MethodGet, "/api/admin/users?site_key="+siteKey, nil), viewer); err != nil {
		t.Fatalf("adminUsersList error: %v", err)
	}
	if strings.Contains(listRec.Body.String(), `"balance":`) || !strings.Contains(listRec.Body.String(), `"balance_micros":15500000`) {
		t.Fatalf("unexpected adminUsersList body: %s", listRec.Body.String())
	}

	// 2. createAdminUser accepts balance_micros and rejects legacy float balance.
	badCreate := httptest.NewRequest(http.MethodPost, "/api/admin/users?site_key="+siteKey, strings.NewReader(`{"email":"bob@example.com","password":"secret","balance":5.0}`))
	badCreate.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.createAdminUser(httptest.NewRecorder(), badCreate, owner), http.StatusBadRequest, "invalid_input")

	createReq := httptest.NewRequest(http.MethodPost, "/api/admin/users?site_key="+siteKey, strings.NewReader(`{"email":"bob@example.com","password":"secret","balance_micros":5000000}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	if err := h.createAdminUser(createRec, createReq, owner); err != nil {
		t.Fatalf("createAdminUser error: %v", err)
	}
	if strings.Contains(createRec.Body.String(), `"balance":`) || !strings.Contains(createRec.Body.String(), `"balance_micros":5000000`) {
		t.Fatalf("unexpected createAdminUser body: %s", createRec.Body.String())
	}

	// 3. adjustAdminUserBalance: viewer -> 403, invalid bodies -> 400, valid micros -> 200.
	adjReq := httptest.NewRequest(http.MethodPost, "/api/admin/users/7/balance?site_key="+siteKey, strings.NewReader(`{"balance_micros":12345678,"operation":"add","source":"gift","notes":"topup"}`))
	adjReq.Header.Set("Content-Type", "application/json")
	adjReq.SetPathValue("user", "7")
	assertProblemStatus(t, h.adjustAdminUserBalance(httptest.NewRecorder(), adjReq, viewer), http.StatusForbidden, "not_allowed")

	for _, bad := range []string{
		`{"balance":10,"operation":"add"}`,
		`{"operation":"set"}`,
		`{"balance_micros":0,"operation":"add"}`,
		`{"balance_micros":-1,"operation":"set"}`,
		`{"balance_micros":1.5,"operation":"add"}`,
		`{"balance_micros":1000000000001,"operation":"add"}`,
	} {
		br := httptest.NewRequest(http.MethodPost, "/api/admin/users/7/balance?site_key="+siteKey, strings.NewReader(bad))
		br.Header.Set("Content-Type", "application/json")
		br.SetPathValue("user", "7")
		assertProblemStatus(t, h.adjustAdminUserBalance(httptest.NewRecorder(), br, owner), http.StatusBadRequest, "invalid_input")
	}

	adjRec := httptest.NewRecorder()
	if err := h.adjustAdminUserBalance(adjRec, adjReq, owner); err != nil {
		t.Fatalf("adjustAdminUserBalance error: %v", err)
	}
	if lastEndpoint != "users.balance.adjust" || !strings.Contains(lastBody, `"balance_micros":12345678`) {
		t.Fatalf("unexpected Gate call: endpoint=%s body=%s", lastEndpoint, lastBody)
	}
	if strings.Contains(adjRec.Body.String(), `"balance":`) || !strings.Contains(adjRec.Body.String(), `"balance_micros":27845678`) {
		t.Fatalf("unexpected adjustAdminUserBalance response: %s", adjRec.Body.String())
	}

	// 4. adminUserBalanceHistory emits value_micros without float value.
	histReq := httptest.NewRequest(http.MethodGet, "/api/admin/users/7/balance-history?site_key="+siteKey, nil)
	histReq.SetPathValue("user", "7")
	histRec := httptest.NewRecorder()
	if err := h.adminUserBalanceHistory(histRec, histReq, viewer); err != nil {
		t.Fatalf("adminUserBalanceHistory error: %v", err)
	}
	if strings.Contains(histRec.Body.String(), `"value":`) || !strings.Contains(histRec.Body.String(), `"value_micros":12345678`) {
		t.Fatalf("unexpected adminUserBalanceHistory response: %s", histRec.Body.String())
	}
}

func TestAdminUserGroupOptionsAuthAndProjection(t *testing.T) {
	mode := "ok"
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		switch p.EndpointID {
		case "groups.all":
			switch mode {
			case "dup":
				return true, json.RawMessage(`{"code":0,"data":[{"id":2,"name":"A","platform":"openai","status":"active","is_exclusive":false},{"id":2,"name":"B","platform":"openai","status":"active","is_exclusive":true}]}`), nil
			case "zero":
				return true, json.RawMessage(`{"code":0,"data":[{"id":0,"name":"Bad","platform":"openai","status":"active","is_exclusive":false}]}`), nil
			default:
				return true, json.RawMessage(`{"code":0,"data":[{"id":2,"name":"Pro Exclusive","platform":"anthropic","status":"active","is_exclusive":true,"rate_multiplier":1.5,"account_count":4,"secret":"drop"}]}`), nil
			}
		case "users.replace_group":
			return true, json.RawMessage(`{"code":0,"data":{"migrated_keys":3}}`), nil
		default:
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
	})
	defer cleanup()
	h := &handler{s: s}

	viewer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleViewer, SiteID: siteID}},
	}}
	issuer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 3, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: siteID}},
	}}
	op := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 4, RoleCode: platform.RoleOperator, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: siteID}},
	}}

	// Roles without user.write (even viewer with pool.read + user.read) must receive exact 403 not_allowed.
	for _, tc := range []struct {
		name string
		auth core.SessionAuth
	}{
		{"viewer", viewer},
		{"issuer", issuer},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/users/group-options?site_key="+siteKey, nil)
		assertProblemStatus(t, h.adminUserGroupOptions(httptest.NewRecorder(), req, tc.auth), http.StatusForbidden, "not_allowed")
	}

	// Operator with user.write gets strictly projected options (no pool-only fields).
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/users/group-options?site_key="+siteKey, nil)
	if err := h.adminUserGroupOptions(rec, req, op); err != nil {
		t.Fatalf("adminUserGroupOptions error: %v", err)
	}
	raw := rec.Body.String()
	for _, forbidden := range []string{`"rate_multiplier"`, `"account_count"`, `"secret"`, `"site_id"`} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("adminUserGroupOptions leaked %s: %s", forbidden, raw)
		}
	}
	var got []adminGroupFlag
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode group options: %v", err)
	}
	if len(got) != 1 || got[0].ID != 2 || got[0].Name != "Pro Exclusive" || !got[0].IsExclusive {
		t.Fatalf("unexpected group options: %+v", got)
	}

	// Replace-group write succeeds for the same user.write operator.
	repRec := httptest.NewRecorder()
	repReq := httptest.NewRequest(http.MethodPost, "/api/admin/users/7/replace-group?site_key="+siteKey, strings.NewReader(`{"old_group_id":2,"new_group_id":3}`))
	repReq.Header.Set("Content-Type", "application/json")
	repReq.SetPathValue("user", "7")
	if err := h.replaceUserGroup(repRec, repReq, op); err != nil {
		t.Fatalf("replaceUserGroup error: %v", err)
	}
	if !strings.Contains(repRec.Body.String(), `"migrated_keys":3`) {
		t.Fatalf("unexpected replaceUserGroup response: %s", repRec.Body.String())
	}

	// Upstream duplicate or zero IDs fail closed with 502 invalid_upstream.
	for _, badMode := range []string{"dup", "zero"} {
		mode = badMode
		badReq := httptest.NewRequest(http.MethodGet, "/api/admin/users/group-options?site_key="+siteKey, nil)
		assertProblemStatus(t, h.adminUserGroupOptions(httptest.NewRecorder(), badReq, op), http.StatusBadGateway, "invalid_upstream")
	}
}
