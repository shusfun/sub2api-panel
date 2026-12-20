package billing

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/grant"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type fakeStepUpResult int64

func (r fakeStepUpResult) LastInsertId() (int64, error) { return 1, nil }
func (r fakeStepUpResult) RowsAffected() (int64, error) { return int64(r), nil }

type fakeBillingTx struct {
	drv *fakeBillingStepUpDriver
}

func (tx *fakeBillingTx) Exec(ctx context.Context, query string, args, v any) error {
	return tx.drv.Exec(ctx, query, args, v)
}
func (tx *fakeBillingTx) Query(ctx context.Context, query string, args, v any) error {
	return tx.drv.Query(ctx, query, args, v)
}
func (tx *fakeBillingTx) Commit() error   { return nil }
func (tx *fakeBillingTx) Rollback() error { return nil }

type fakeBillingStepUpDriver struct {
	totpEnabled bool
	secretEnc   string
	lastStep    int64
	queryErr    error
	email       string
	hasGrant    bool
}

func (d *fakeBillingStepUpDriver) Close() error    { return nil }
func (d *fakeBillingStepUpDriver) Dialect() string { return dialect.Postgres }
func (d *fakeBillingStepUpDriver) Tx(context.Context) (dialect.Tx, error) {
	return &fakeBillingTx{drv: d}, nil
}

func (d *fakeBillingStepUpDriver) Exec(_ context.Context, query string, args, v any) error {
	if strings.Contains(query, `"operators"`) && strings.Contains(query, `UPDATE`) {
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if step, ok := argSlice[0].(int64); ok {
				d.lastStep = step
			}
		}
	}
	if out, ok := v.(*sql.Result); ok {
		*out = fakeStepUpResult(1)
	}
	return nil
}

func (d *fakeBillingStepUpDriver) Query(_ context.Context, query string, _, v any) error {
	if d.queryErr != nil && (strings.Contains(query, `"operators"`) || strings.Contains(query, `"operator_site_grants"`)) {
		return d.queryErr
	}
	switch {
	case strings.Contains(query, `"operators"`):
		rows := [][]any{{
			int64(1), d.email, "Owner", "hash", d.secretEnc, d.totpEnabled, int64(0), d.lastStep,
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
		}}
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeLedgerRows{cols: operator.Columns, data: rows}}
		}
	case strings.Contains(query, `"operator_site_grants"`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeLedgerRows{cols: operatorsitegrant.Columns, data: nil}}
		}
	case strings.Contains(query, `INSERT INTO`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeLedgerRows{cols: []string{"id"}, data: [][]any{{int64(1)}}}}
		}
	case strings.Contains(query, `"grants"`):
		var rows [][]any
		if d.hasGrant {
			rows = [][]any{{int64(1), int64(42), int64(5), int64(1000), `[]`, int64(1)}}
		}
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeLedgerRows{cols: grant.Columns, data: rows}}
		}
	default:
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeLedgerRows{cols: []string{"id"}, data: [][]any{{int64(1)}}}}
		}
	}
	return nil
}

func TestAdminGrantStepUpMatrix(t *testing.T) {
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	box := platform.NewSecretBox("unit-test-billing-step-up-32-byte!")
	email := "owner@panel.test"
	sealed := box.Seal(platform.OperatorTOTPAAD(email), []byte(secret))
	validCode, err := platform.ComputeTOTP(secret, time.Now())
	if err != nil {
		t.Fatalf("compute totp: %v", err)
	}
	auth := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID: 1, Email: email, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
		},
	}

	cases := []struct {
		name        string
		totpEnabled bool
		queryErr    error
		code        string
		wantStatus  int
		wantCode    string
	}{
		{"disabled empty", false, nil, "", http.StatusOK, ""},
		{"disabled wrong", false, nil, "000000", http.StatusOK, ""},
		{"disabled valid", false, nil, validCode, http.StatusOK, ""},
		{"enabled empty", true, nil, "", http.StatusForbidden, "totp_required"},
		{"enabled wrong", true, nil, "000000", http.StatusForbidden, "totp_required"},
		{"enabled valid", true, nil, validCode, http.StatusOK, ""},
		{"lookup fail empty", false, errors.New("db down"), "", http.StatusForbidden, "totp_required"},
		{"lookup fail valid", true, errors.New("db down"), validCode, http.StatusForbidden, "totp_required"},
	}

	for _, tc := range cases {
		t.Run("put/"+tc.name, func(t *testing.T) {
			drv := &fakeBillingStepUpDriver{totpEnabled: tc.totpEnabled, secretEnc: sealed, queryErr: tc.queryErr, email: email}
			h := &handler{s: &core.Server{Database: ent.NewClient(ent.Driver(drv)), SecretBox: box}}
			body, _ := json.Marshal(map[string]any{"invites": 2, "budget_cents": 500, "amounts_cents": []int64{100}, "totp": tc.code})
			req := httptest.NewRequest(http.MethodPut, "/api/admin/grants/42", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("user", "42")
			rec := httptest.NewRecorder()
			err := h.putOperatorGrant(rec, req, auth)
			assertStepUpOutcome(t, rec, err, tc.wantStatus, tc.wantCode)
		})
		t.Run("delete/"+tc.name, func(t *testing.T) {
			drv := &fakeBillingStepUpDriver{totpEnabled: tc.totpEnabled, secretEnc: sealed, queryErr: tc.queryErr, email: email, hasGrant: true}
			h := &handler{s: &core.Server{Database: ent.NewClient(ent.Driver(drv)), SecretBox: box}}
			req := httptest.NewRequest(http.MethodDelete, "/api/admin/grants/42", nil)
			req.SetPathValue("user", "42")
			if tc.code != "" {
				req.Header.Set("X-TOTP-Code", tc.code)
			}
			rec := httptest.NewRecorder()
			err := h.deleteOperatorGrant(rec, req, auth)
			assertStepUpOutcome(t, rec, err, tc.wantStatus, tc.wantCode)
		})
	}
}

func assertStepUpOutcome(t *testing.T, rec *httptest.ResponseRecorder, err error, wantStatus int, wantCode string) {
	t.Helper()
	if wantStatus == http.StatusOK {
		if err != nil || rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got status=%d err=%v body=%s", rec.Code, err, rec.Body.String())
		}
		return
	}
	var prob *platform.Problem
	if !errors.As(err, &prob) {
		t.Fatalf("expected *platform.Problem(%d %s), got err=%v status=%d", wantStatus, wantCode, err, rec.Code)
	}
	if prob.Status != wantStatus || prob.Code != wantCode {
		t.Fatalf("expected %d %s, got %d %s", wantStatus, wantCode, prob.Status, prob.Code)
	}
}
