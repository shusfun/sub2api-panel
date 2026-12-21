package billing

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/auditevent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteuser"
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
			return true, json.RawMessage(`{"code":0,"data":{"pending_orders":2,"today_amount":{"CNY":999},"total_amount":{"CNY":999}}}`), nil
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

	loc, _ := core.LoadUsageLocation("")
	todayStr := time.Now().In(loc).Format("2006-01-02")
	emptyPaymentDays := false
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
			case strings.Contains(query, `"payment_days"`):
				if emptyPaymentDays {
					return paymentday.Columns, nil, nil
				}
				row := make([]any, len(paymentday.Columns))
				for i, col := range paymentday.Columns {
					switch col {
					case paymentday.FieldID:
						row[i] = int64(1)
					case paymentday.FieldSiteID:
						row[i] = siteID
					case paymentday.FieldDay:
						row[i] = todayStr
					case paymentday.FieldAmountMicros:
						row[i] = int64(19_900_000)
					case paymentday.FieldBonusAmountMicros:
						row[i] = int64(2_000_000)
					case paymentday.FieldPayAmountMicros:
						row[i] = int64(17_900_000)
					case paymentday.FieldRefundAmountMicros:
						row[i] = int64(1_000_000)
					case paymentday.FieldOrderCount:
						row[i] = int64(1)
					case paymentday.FieldPaymentMethods:
						row[i] = `[{"type":"alipay","amount_micros":19900000,"bonus_amount_micros":2000000,"pay_amount_micros":17900000,"count":1}]`
					case paymentday.FieldTopUsers:
						row[i] = `[{"user_id":10,"amount_micros":19900000,"count":1}]`
					case paymentday.FieldUpdatedAt:
						row[i] = int64(100)
					default:
						row[i] = int64(0)
					}
				}
				return paymentday.Columns, [][]any{row}, nil
			case strings.Contains(query, `"site_users"`):
				row := make([]any, len(siteuser.Columns))
				for i, col := range siteuser.Columns {
					switch col {
					case siteuser.FieldID:
						row[i] = int64(1)
					case siteuser.FieldSiteID:
						row[i] = siteID
					case siteuser.FieldUserID:
						row[i] = int64(10)
					case siteuser.FieldEmail:
						row[i] = "alice@example.com"
					case siteuser.FieldUsername, siteuser.FieldRole, siteuser.FieldStatus:
						row[i] = ""
					case siteuser.FieldDeleted:
						row[i] = false
					default:
						row[i] = int64(0)
					}
				}
				return siteuser.Columns, [][]any{row}, nil
			case strings.Contains(query, `"sites"`):
				if strings.Contains(query, `WHERE "sites"."site_key"`) {
					if argSlice, ok := args.([]any); ok && len(argSlice) > 0 && argSlice[0] == siteKey {
						return []string{site.FieldID}, [][]any{{siteID}}, nil
					}
					return []string{site.FieldID}, nil, nil
				}
				row := make([]any, len(site.Columns))
				for i, col := range site.Columns {
					switch col {
					case site.FieldID:
						row[i] = siteID
					case site.FieldSiteKey:
						row[i] = siteKey
					case site.FieldName:
						row[i] = "Alpha"
					case site.FieldTags:
						row[i] = `["prod"]`
					case site.FieldDomain, site.FieldRegion, site.FieldDeployMode, site.FieldSub2apiVersion, site.FieldSub2apiVersionSource, site.FieldHealthStatus, site.FieldHealthError, site.FieldCollectorState, site.FieldCollectorReason:
						row[i] = ""
					default:
						row[i] = int64(0)
					}
				}
				return site.Columns, [][]any{row}, nil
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

	// Dashboard: reads center payment_days (credited amount=19.9, NOT gateway pay_amount=17.9 or official 999)
	dReq := httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key="+siteKey+"&days=30", nil)
	dRec := httptest.NewRecorder()
	if err := h.adminPaymentDashboard(dRec, dReq, owner); err != nil {
		t.Fatalf("dashboard error: %v", err)
	}
	if strings.Contains(dRec.Body.String(), `"USD"`) || strings.Contains(dRec.Body.String(), `"CNY"`) || strings.Contains(dRec.Body.String(), `"currency"`) {
		t.Fatalf("expected dashboard response without currency keys, got: %s", dRec.Body.String())
	}
	var dashView PaymentDashboardView
	if err := json.Unmarshal(dRec.Body.Bytes(), &dashView); err != nil {
		t.Fatalf("decode dashboard view: %v (%s)", err, dRec.Body.String())
	}
	if dashView.TodayAmountMicros == nil || *dashView.TodayAmountMicros != 19_900_000 ||
		dashView.TotalAmountMicros == nil || *dashView.TotalAmountMicros != 19_900_000 ||
		dashView.AvgAmountMicros == nil || *dashView.AvgAmountMicros != 19_900_000 ||
		dashView.BonusAmountMicros == nil || *dashView.BonusAmountMicros != 2_000_000 ||
		dashView.PayAmountMicros == nil || *dashView.PayAmountMicros != 17_900_000 ||
		dashView.RefundAmountMicros == nil || *dashView.RefundAmountMicros != 1_000_000 ||
		dashView.PendingOrders == nil || *dashView.PendingOrders != 2 {
		t.Fatalf("unexpected dashboard micros: %+v", dashView)
	}
	if len(dashView.TopUsers) != 1 || dashView.TopUsers[0].AmountMicros != 19_900_000 || dashView.TopUsers[0].Email != "alice@example.com" || dashView.TopUsers[0].SiteKey != siteKey {
		t.Fatalf("unexpected dashboard top_users: %+v", dashView.TopUsers)
	}
	assertProblemStatus(t, h.adminPaymentDashboard(httptest.NewRecorder(), dReq, otherOp), http.StatusForbidden, "forbidden")
	assertProblemStatus(t, h.adminPaymentDashboard(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key="+siteKey+"&days=0", nil), owner), http.StatusBadRequest, "invalid_input")
	assertProblemStatus(t, h.adminPaymentDashboard(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/payment/dashboard?site_key="+siteKey+"&days=366", nil), owner), http.StatusBadRequest, "invalid_input")

	// Empty payment_days must return null monetary totals (unknown), never fake 0.
	emptyPaymentDays = true
	eRec := httptest.NewRecorder()
	if err := h.adminPaymentDashboard(eRec, dReq, owner); err != nil {
		t.Fatalf("empty dashboard error: %v", err)
	}
	var emptyDash PaymentDashboardView
	if err := json.Unmarshal(eRec.Body.Bytes(), &emptyDash); err != nil {
		t.Fatalf("decode empty dashboard: %v", err)
	}
	if emptyDash.TodayAmountMicros != nil || emptyDash.TotalAmountMicros != nil || emptyDash.AvgAmountMicros != nil {
		t.Fatalf("expected nil totals when no payment_days rows exist, got: %+v", emptyDash)
	}
	emptyPaymentDays = false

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

	// Offline Gate -> payment.dashboard still serves center rollup with pending_orders=null; live reads return 503.
	offlineH := &handler{s: &core.Server{Database: s.Database, SiteCalls: sitecall.DefaultRegistry()}}
	offRec := httptest.NewRecorder()
	if err := offlineH.adminPaymentDashboard(offRec, dReq, owner); err != nil {
		t.Fatalf("offline dashboard should return center rollup, got err: %v", err)
	}
	var offDash PaymentDashboardView
	if err := json.Unmarshal(offRec.Body.Bytes(), &offDash); err != nil {
		t.Fatalf("decode offline dashboard: %v", err)
	}
	if offDash.TotalAmountMicros == nil || *offDash.TotalAmountMicros != 19_900_000 || offDash.PendingOrders != nil {
		t.Fatalf("unexpected offline dashboard: %+v", offDash)
	}
	assertProblemStatus(t, offlineH.adminPaymentPlansList(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/payment/plans?site_key="+siteKey, nil), owner), http.StatusServiceUnavailable, "")
}
