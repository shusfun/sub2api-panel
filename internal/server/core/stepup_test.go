package core

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/internal/platform"
)

type fakeStepUpRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeStepUpRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeStepUpRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeStepUpRows) NextResultSet() bool                     { return false }
func (r *fakeStepUpRows) Close() error                            { return nil }
func (r *fakeStepUpRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeStepUpRows) Err() error { return nil }
func (r *fakeStepUpRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		val := row[i]
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(val); err != nil {
				return err
			}
			continue
		}
		if val == nil {
			continue
		}
		target := reflect.ValueOf(dest[i]).Elem()
		rv := reflect.ValueOf(val)
		if target.Kind() == reflect.Ptr {
			ptr := reflect.New(target.Type().Elem())
			if rv.Type().AssignableTo(target.Type().Elem()) {
				ptr.Elem().Set(rv)
			} else if rv.Type().ConvertibleTo(target.Type().Elem()) {
				ptr.Elem().Set(rv.Convert(target.Type().Elem()))
			}
			target.Set(ptr)
			continue
		}
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else if rv.Type().ConvertibleTo(target.Type()) {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeStepUpResult int64

func (r fakeStepUpResult) LastInsertId() (int64, error) { return 0, nil }
func (r fakeStepUpResult) RowsAffected() (int64, error) { return int64(r), nil }

type fakeStepUpDriver struct {
	totpEnabled bool
	secretEnc   string
	lastStep    int64
	queryErr    error
	execErr     error
	email       string
}

func (d *fakeStepUpDriver) Close() error    { return nil }
func (d *fakeStepUpDriver) Dialect() string { return dialect.Postgres }
func (d *fakeStepUpDriver) Tx(context.Context) (dialect.Tx, error) {
	return nil, errors.New("no tx")
}

func (d *fakeStepUpDriver) Exec(_ context.Context, query string, args, v any) error {
	if d.execErr != nil {
		return d.execErr
	}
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

func (d *fakeStepUpDriver) Query(_ context.Context, query string, _, v any) error {
	if d.queryErr != nil {
		return d.queryErr
	}
	email := d.email
	if email == "" {
		email = "owner@panel.test"
	}
	switch {
	case strings.Contains(query, `"operators"`):
		rows := [][]any{{
			int64(1), email, "Owner", "hash", d.secretEnc, d.totpEnabled, int64(0), d.lastStep,
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
		}}
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: operator.Columns, data: rows}}
		}
	case strings.Contains(query, `"operator_site_grants"`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: operatorsitegrant.Columns, data: nil}}
		}
	default:
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeStepUpRows{cols: nil, data: nil}}
		}
	}
	return nil
}

func TestVerifyOptionalOperatorStepUpMatrix(t *testing.T) {
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	box := platform.NewSecretBox("unit-test-step-up-secret-32-bytes!")
	email := "owner@panel.test"
	sealed := box.Seal(platform.OperatorTOTPAAD(email), []byte(secret))
	now := time.Date(2026, 12, 20, 12, 0, 15, 0, time.UTC)
	validCode, err := platform.ComputeTOTP(secret, now)
	if err != nil {
		t.Fatalf("compute totp: %v", err)
	}

	assertDenied := func(t *testing.T, err error) {
		t.Helper()
		var prob *platform.Problem
		if !errors.As(err, &prob) {
			t.Fatalf("expected *platform.Problem, got %v", err)
		}
		if prob.Status != http.StatusForbidden || prob.Code != "totp_required" {
			t.Fatalf("expected 403 totp_required, got %d %s", prob.Status, prob.Code)
		}
	}

	t.Run("nil server fails closed", func(t *testing.T) {
		var nilSrv *Server
		assertDenied(t, nilSrv.VerifyOptionalOperatorStepUp(context.Background(), 1, validCode, now))
	})

	cases := []struct {
		name        string
		totpEnabled bool
		queryErr    error
		code        string
		wantOK      bool
	}{
		{"disabled empty code", false, nil, "", true},
		{"disabled wrong code", false, nil, "000000", true},
		{"disabled valid code", false, nil, validCode, true},
		{"enabled empty code", true, nil, "", false},
		{"enabled wrong code", true, nil, "000000", false},
		{"enabled valid code", true, nil, validCode, true},
		{"lookup error empty code", false, errors.New("db down"), "", false},
		{"lookup error wrong code", true, errors.New("db down"), "000000", false},
		{"lookup error valid code", true, errors.New("db down"), validCode, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			drv := &fakeStepUpDriver{
				totpEnabled: tc.totpEnabled,
				secretEnc:   sealed,
				email:       email,
				queryErr:    tc.queryErr,
			}
			srv := &Server{
				Database:  ent.NewClient(ent.Driver(drv)),
				SecretBox: box,
			}
			err := srv.VerifyOptionalOperatorStepUp(context.Background(), 1, tc.code, now)
			if tc.wantOK && err != nil {
				t.Fatalf("expected allow, got %v", err)
			}
			if !tc.wantOK {
				assertDenied(t, err)
			}

			// Verify RequireOptionalStepUp delegates identically (with fresh step).
			drv.lastStep = 0
			req := httptest.NewRequest(http.MethodPost, "/api/admin/danger", nil)
			auth := SessionAuth{Operator: platform.OperatorPrincipal{ID: 1, Email: email, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}}
			rErr := srv.RequireOptionalStepUp(req, auth, tc.code)
			if tc.wantOK && tc.code != validCode && rErr != nil {
				t.Fatalf("RequireOptionalStepUp expected allow, got %v", rErr)
			}
			if !tc.wantOK {
				assertDenied(t, rErr)
			}
		})
	}
}
