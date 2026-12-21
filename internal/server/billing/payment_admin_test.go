package billing

import (
	"encoding/json"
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
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func TestPaymentAdminEndpointsAndSecretStripping(t *testing.T) {
	s, siteID, siteKey, cleanup := startFakeGate(t, func(cmd fleetproto.CommandEnvelope) (bool, json.RawMessage, *fleetproto.CommandError) {
		var p fleetproto.SiteCallParams
		_ = json.Unmarshal(cmd.Payload, &p)
		switch p.EndpointID {
		case "payment.dashboard":
			return true, json.RawMessage(`{"code":0,"data":{"today_amount":{"USD":25},"total_amount":{"USD":100},"today_count":1,"total_count":4,"avg_amount":{"USD":25},"pending_orders":2,"daily_series":[{"date":"2026-12-20","amount":{"USD":25},"count":1}],"payment_methods":[{"type":"stripe","amount":{"USD":100},"count":4}],"top_users":{"USD":[{"user_id":10,"email":"alice@example.com","amount":100}]}}}`), nil
		case "payment.config.get":
			return true, json.RawMessage(`{"code":0,"data":{"enabled":true,"min_amount":1,"max_amount":1000,"daily_limit":5000,"order_timeout_minutes":30,"max_pending_orders":5,"enabled_payment_types":["stripe"],"balance_disabled":false,"balance_recharge_multiplier":1,"subscription_usd_to_cny_rate":7.2,"recharge_fee_rate":0,"load_balance_strategy":"round_robin","product_name_prefix":"","product_name_suffix":"","help_image_url":"","help_text":"","cancel_rate_limit_enabled":false,"cancel_rate_limit_max":5,"cancel_rate_limit_window":60,"cancel_rate_limit_unit":"minute","cancel_rate_limit_window_mode":"sliding","alipay_force_qrcode":false,"alipay_mobile_precreate_deep_link":false}}`), nil
		case "payment.config.update", "payment.plans.delete", "payment.providers.delete":
			return true, json.RawMessage(`{"code":0,"data":{"message":"ok"}}`), nil
		case "payment.plans.list":
			return true, json.RawMessage(`{"code":0,"data":[{"id":1,"group_id":2,"name":"Pro Monthly","description":"d","price":19.9,"currency":"USD","validity_days":30,"validity_unit":"day","features":"","product_name":"","for_sale":true,"sort_order":1}]}`), nil
		case "payment.plans.create", "payment.plans.update":
			return true, json.RawMessage(`{"code":0,"data":{"id":2,"group_id":2,"name":"Team","description":"","price":49,"currency":"USD","validity_days":30,"validity_unit":"day","features":"","product_name":"","for_sale":true,"sort_order":2}}`), nil
		case "payment.providers.list":
			return true, json.RawMessage(`{"code":0,"data":[{"id":1,"provider_key":"stripe","name":"Stripe Main","config":{"mode":"live","secretKey":"sk_live_MUST_DROP","webhookSecret":"whsec_MUST_DROP"},"supported_types":["stripe"],"limits":"","enabled":true,"refund_enabled":true,"allow_user_refund":false,"sort_order":1,"payment_mode":"hosted"}]}`), nil
		case "payment.providers.create", "payment.providers.update":
			return true, json.RawMessage(`{"code":0,"data":{"id":3,"provider_key":"wxpay","name":"WeChat Pay","config":{"appId":"wx123","apiV3Key":"ENC_APIV3_MUST_DROP","privateKey":"ENC_PRIV_MUST_DROP","pkey":"ENC_PKEY_MUST_DROP"},"supported_types":["wxpay"],"limits":"","enabled":false,"refund_enabled":false,"allow_user_refund":false,"sort_order":2,"payment_mode":"native"}}`), nil
		default:
			return false, nil, &fleetproto.CommandError{Code: "sitecall_unknown_endpoint"}
		}
	})
	defer cleanup()

	s.Database = ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"operators"`):
				return operator.Columns, [][]any{{
					int64(1), "owner@panel.test", "Owner", "hash", "", false, int64(0), int64(0),
					`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
				}}, nil
			case strings.Contains(query, `"operator_site_grants"`):
				return operatorsitegrant.Columns, nil, nil
			case strings.Contains(query, `"audit_events"`):
				return []string{auditevent.FieldID}, [][]any{{int64(1)}}, nil
			case strings.Contains(query, `"sites"`):
				if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == siteKey {
					return []string{site.FieldID}, [][]any{{siteID}}, nil
				}
				return []string{site.FieldID}, nil, nil
			default:
				return []string{"id"}, nil, nil
			}
		},
	}))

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

	// Dashboard: verify flat credited micros and zero currency buckets
	dReq := httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key="+siteKey+"&days=30", nil)
	dRec := httptest.NewRecorder()
	if err := h.adminPaymentDashboard(dRec, dReq, owner); err != nil {
		t.Fatalf("dashboard error: %v", err)
	}
	if strings.Contains(dRec.Body.String(), `"USD"`) || strings.Contains(dRec.Body.String(), `"currency"`) {
		t.Fatalf("expected dashboard response without currency keys, got: %s", dRec.Body.String())
	}
	var dashView sitecall.PaymentDashboardView
	if err := json.Unmarshal(dRec.Body.Bytes(), &dashView); err != nil {
		t.Fatalf("decode dashboard view: %v (%s)", err, dRec.Body.String())
	}
	if dashView.TodayAmountMicros != 25_000_000 || dashView.TotalAmountMicros != 100_000_000 || dashView.AvgAmountMicros != 25_000_000 {
		t.Fatalf("unexpected dashboard micros: %+v", dashView)
	}
	if len(dashView.TopUsers) != 1 || dashView.TopUsers[0].AmountMicros != 100_000_000 {
		t.Fatalf("unexpected dashboard top_users: %+v", dashView.TopUsers)
	}
	assertProblemStatus(t, h.adminPaymentDashboard(httptest.NewRecorder(), dReq, otherOp), http.StatusForbidden, "forbidden")
	assertProblemStatus(t, h.adminPaymentDashboard(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key="+siteKey+"&days=0", nil), owner), http.StatusBadRequest, "invalid_input")
	assertProblemStatus(t, h.adminPaymentDashboard(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key="+siteKey+"&days=366", nil), owner), http.StatusBadRequest, "invalid_input")

	// Config
	cReq := httptest.NewRequest(http.MethodGet, "/api/admin/payment/config?site_key="+siteKey, nil)
	if err := h.adminPaymentConfigGet(httptest.NewRecorder(), cReq, owner); err != nil {
		t.Fatalf("config get error: %v", err)
	}
	cuReq := httptest.NewRequest(http.MethodPut, "/api/admin/payment/config?site_key="+siteKey, strings.NewReader(`{"min_amount_micros":5000000,"max_amount_micros":500000000}`))
	cuReq.Header.Set("Content-Type", "application/json")
	if err := h.adminPaymentConfigUpdate(httptest.NewRecorder(), cuReq, owner); err != nil {
		t.Fatalf("config update error: %v", err)
	}
	assertProblemStatus(t, h.adminPaymentConfigUpdate(httptest.NewRecorder(), cuReq, viewer), http.StatusForbidden, "not_allowed")
	badCfg := httptest.NewRequest(http.MethodPut, "/api/admin/payment/config?site_key="+siteKey, strings.NewReader(`{"min_amount_micros":100000000,"max_amount_micros":10000000}`))
	badCfg.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.adminPaymentConfigUpdate(httptest.NewRecorder(), badCfg, owner), http.StatusBadRequest, "invalid_input")
	legacyCfg := httptest.NewRequest(http.MethodPut, "/api/admin/payment/config?site_key="+siteKey, strings.NewReader(`{"min_amount":5}`))
	legacyCfg.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.adminPaymentConfigUpdate(httptest.NewRecorder(), legacyCfg, owner), http.StatusBadRequest, "invalid_input")

	// Plans: responses must omit currency, and writes must reject currency with 400 invalid_input
	plListRec := httptest.NewRecorder()
	if err := h.adminPaymentPlansList(plListRec, httptest.NewRequest(http.MethodGet, "/api/admin/payment/plans?site_key="+siteKey, nil), owner); err != nil {
		t.Fatalf("plans list error: %v", err)
	}
	if strings.Contains(plListRec.Body.String(), `"currency"`) {
		t.Fatalf("plans list unexpectedly exposed currency: %s", plListRec.Body.String())
	}
	pcReq := httptest.NewRequest(http.MethodPost, "/api/admin/payment/plans?site_key="+siteKey, strings.NewReader(`{"group_id":2,"name":"Team","price_micros":49000000,"validity_days":30,"for_sale":true}`))
	pcReq.Header.Set("Content-Type", "application/json")
	pcRec := httptest.NewRecorder()
	if err := h.adminPaymentPlansCreate(pcRec, pcReq, owner); err != nil {
		t.Fatalf("plans create error: %v", err)
	}
	if strings.Contains(pcRec.Body.String(), `"currency"`) {
		t.Fatalf("plans create unexpectedly exposed currency: %s", pcRec.Body.String())
	}
	pcBadCur := httptest.NewRequest(http.MethodPost, "/api/admin/payment/plans?site_key="+siteKey, strings.NewReader(`{"group_id":2,"name":"Team","price_micros":49000000,"currency":"CNY","validity_days":30,"for_sale":true}`))
	pcBadCur.Header.Set("Content-Type", "application/json")
	assertProblemStatus(t, h.adminPaymentPlansCreate(httptest.NewRecorder(), pcBadCur, owner), http.StatusBadRequest, "invalid_input")
	assertProblemStatus(t, h.adminPaymentPlansCreate(httptest.NewRecorder(), pcReq, viewer), http.StatusForbidden, "not_allowed")
	puReq := httptest.NewRequest(http.MethodPut, "/api/admin/payment/plans/2?site_key="+siteKey, strings.NewReader(`{"name":"Team Pro"}`))
	puReq.Header.Set("Content-Type", "application/json")
	puReq.SetPathValue("id", "2")
	puRec := httptest.NewRecorder()
	if err := h.adminPaymentPlansUpdate(puRec, puReq, owner); err != nil {
		t.Fatalf("plans update error: %v", err)
	}
	if strings.Contains(puRec.Body.String(), `"currency"`) {
		t.Fatalf("plans update unexpectedly exposed currency: %s", puRec.Body.String())
	}
	puBadCur := httptest.NewRequest(http.MethodPut, "/api/admin/payment/plans/2?site_key="+siteKey, strings.NewReader(`{"name":"Team Pro","currency":"USD"}`))
	puBadCur.Header.Set("Content-Type", "application/json")
	puBadCur.SetPathValue("id", "2")
	assertProblemStatus(t, h.adminPaymentPlansUpdate(httptest.NewRecorder(), puBadCur, owner), http.StatusBadRequest, "invalid_input")
	pdReq := httptest.NewRequest(http.MethodDelete, "/api/admin/payment/plans/2?site_key="+siteKey, nil)
	pdReq.SetPathValue("id", "2")
	if err := h.adminPaymentPlansDelete(httptest.NewRecorder(), pdReq, owner); err != nil {
		t.Fatalf("plans delete error: %v", err)
	}

	// Providers: verify secret values NEVER leave mapper on GET or POST/PUT
	plRec := httptest.NewRecorder()
	if err := h.adminPaymentProvidersList(plRec, httptest.NewRequest(http.MethodGet, "/api/admin/payment/providers?site_key="+siteKey, nil), owner); err != nil {
		t.Fatalf("providers list error: %v", err)
	}
	if strings.Contains(plRec.Body.String(), "sk_live_MUST_DROP") || strings.Contains(plRec.Body.String(), "whsec_MUST_DROP") {
		t.Fatalf("provider secrets leaked on list: %s", plRec.Body.String())
	}
	if !strings.Contains(plRec.Body.String(), `"secretKey"`) || !strings.Contains(plRec.Body.String(), `"mode":"live"`) {
		t.Fatalf("expected secret key names and non-secret mode preserved: %s", plRec.Body.String())
	}

	prCreate := httptest.NewRequest(http.MethodPost, "/api/admin/payment/providers?site_key="+siteKey, strings.NewReader(`{"provider_key":"wxpay","name":"WeChat Pay","supported_types":["wxpay"]}`))
	prCreate.Header.Set("Content-Type", "application/json")
	prRec := httptest.NewRecorder()
	if err := h.adminPaymentProvidersCreate(prRec, prCreate, owner); err != nil {
		t.Fatalf("providers create error: %v", err)
	}
	for _, secret := range []string{"ENC_APIV3_MUST_DROP", "ENC_PRIV_MUST_DROP", "ENC_PKEY_MUST_DROP"} {
		if strings.Contains(prRec.Body.String(), secret) {
			t.Fatalf("provider secret %q leaked on create: %s", secret, prRec.Body.String())
		}
	}
	assertProblemStatus(t, h.adminPaymentProvidersCreate(httptest.NewRecorder(), prCreate, viewer), http.StatusForbidden, "not_allowed")

	// Offline Gate -> 503
	offlineH := &handler{s: &core.Server{Database: s.Database, SiteCalls: sitecall.DefaultRegistry()}}
	assertProblemStatus(t, offlineH.adminPaymentDashboard(httptest.NewRecorder(), dReq, owner), http.StatusServiceUnavailable, "")
	assertProblemStatus(t, offlineH.adminPaymentPlansList(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/payment/plans?site_key="+siteKey, nil), owner), http.StatusServiceUnavailable, "")
}
