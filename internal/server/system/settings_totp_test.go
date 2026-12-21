package system

import (
	"context"
	"database/sql"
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
	"sub2api-panel/internal/server/core"
)

type fakeTOTPRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeTOTPRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeTOTPRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeTOTPRows) NextResultSet() bool                     { return false }
func (r *fakeTOTPRows) Close() error                            { return nil }
func (r *fakeTOTPRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeTOTPRows) Err() error { return nil }
func (r *fakeTOTPRows) Scan(dest ...any) error {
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

type fakeTOTPResult int64

func (r fakeTOTPResult) LastInsertId() (int64, error) { return 0, nil }
func (r fakeTOTPResult) RowsAffected() (int64, error) { return int64(r), nil }

type fakeTOTPDriver struct {
	email        string
	passwordHash string
	secretEnc    string
	totpEnabled  bool
	lastStep     int64
	updateCount  int
	disabledSet  bool
}

type fakeTOTPTx struct{ d *fakeTOTPDriver }

func (tx fakeTOTPTx) Exec(ctx context.Context, query string, args, v any) error {
	return tx.d.Exec(ctx, query, args, v)
}
func (tx fakeTOTPTx) Query(ctx context.Context, query string, args, v any) error {
	return tx.d.Query(ctx, query, args, v)
}
func (tx fakeTOTPTx) Commit() error   { return nil }
func (tx fakeTOTPTx) Rollback() error { return nil }

func (d *fakeTOTPDriver) Close() error    { return nil }
func (d *fakeTOTPDriver) Dialect() string { return dialect.Postgres }
func (d *fakeTOTPDriver) Tx(context.Context) (dialect.Tx, error) {
	return fakeTOTPTx{d: d}, nil
}

func (d *fakeTOTPDriver) Exec(_ context.Context, query string, args, v any) error {
	if strings.Contains(query, `"operators"`) && strings.Contains(query, `UPDATE`) {
		d.updateCount++
		if strings.Contains(query, `"totp_enabled"`) {
			if argSlice, ok := args.([]any); ok {
				for _, arg := range argSlice {
					if b, ok := arg.(bool); ok && !b {
						d.totpEnabled = false
						d.disabledSet = true
					}
					if s, ok := arg.(string); ok && s == "" {
						d.secretEnc = ""
					}
				}
			}
		} else if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if step, ok := argSlice[0].(int64); ok {
				d.lastStep = step
			}
		}
	}
	if out, ok := v.(*sql.Result); ok {
		*out = fakeTOTPResult(1)
	}
	return nil
}

func (d *fakeTOTPDriver) Query(_ context.Context, query string, args, v any) error {
	switch {
	case strings.Contains(query, `"operators"`):
		if strings.Contains(query, `UPDATE`) && strings.Contains(query, `"totp_enabled"`) {
			d.updateCount++
			if argSlice, ok := args.([]any); ok {
				for _, arg := range argSlice {
					if b, ok := arg.(bool); ok && !b {
						d.totpEnabled = false
						d.disabledSet = true
					}
					if s, ok := arg.(string); ok && s == "" {
						d.secretEnc = ""
					}
				}
			}
		}
		rows := [][]any{{
			int64(1), d.email, "Owner", d.passwordHash, d.secretEnc, d.totpEnabled, int64(0), d.lastStep,
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
		}}
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeTOTPRows{cols: operator.Columns, data: rows}}
		}
	case strings.Contains(query, `"operator_site_grants"`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeTOTPRows{cols: operatorsitegrant.Columns, data: nil}}
		}
	default:
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeTOTPRows{cols: nil, data: nil}}
		}
	}
	return nil
}

func TestTOTPDisableRequiresValidCodeWhenEnabled(t *testing.T) {
	const (
		email    = "owner@panel.test"
		password = "correct-horse-battery-staple"
	)
	passHash, err := platform.HashPassword(password)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	box := platform.NewSecretBox("test-master-secret")
	sealed := box.Seal(platform.OperatorTOTPAAD(email), []byte(secret))
	validCode, err := platform.ComputeTOTP(secret, time.Now())
	if err != nil {
		t.Fatalf("compute totp: %v", err)
	}
	wrongCode := "000000"
	if validCode == wrongCode {
		wrongCode = "999999"
	}
	auth := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:          1,
			Email:       email,
			RoleCode:    platform.RoleOwner,
			Status:      platform.OperatorStatusActive,
			TOTPEnabled: true,
		},
	}

	newHandler := func(enabled bool) (*handler, *fakeTOTPDriver) {
		drv := &fakeTOTPDriver{
			email:        email,
			passwordHash: passHash,
			secretEnc:    sealed,
			totpEnabled:  enabled,
		}
		srv := &core.Server{
			Origin:   "https://panel.test",
			Secret:   "test-master-secret",
			Database: ent.NewClient(ent.Driver(drv)),
		}
		return &handler{s: srv}, drv
	}

	t.Run("missing code returns 403 totp_required and leaves TOTP enabled", func(t *testing.T) {
		h, drv := newHandler(true)
		req := httptest.NewRequest(http.MethodPost, "/api/settings/totp/disable", strings.NewReader(`{"password":"`+password+`"}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.totpDisable(httptest.NewRecorder(), req, auth), http.StatusForbidden, "totp_required")
		if !drv.totpEnabled || drv.disabledSet {
			t.Fatalf("expected TOTP to remain enabled, driver=%+v", drv)
		}
	})

	t.Run("wrong code returns 403 totp_required and leaves TOTP enabled", func(t *testing.T) {
		h, drv := newHandler(true)
		req := httptest.NewRequest(http.MethodPost, "/api/settings/totp/disable", strings.NewReader(`{"password":"`+password+`","totp":"`+wrongCode+`"}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.totpDisable(httptest.NewRecorder(), req, auth), http.StatusForbidden, "totp_required")
		if !drv.totpEnabled || drv.disabledSet {
			t.Fatalf("expected TOTP to remain enabled, driver=%+v", drv)
		}
	})

	t.Run("wrong password returns 403 not_allowed and leaves TOTP enabled", func(t *testing.T) {
		h, drv := newHandler(true)
		req := httptest.NewRequest(http.MethodPost, "/api/settings/totp/disable", strings.NewReader(`{"password":"wrong-password","totp":"`+validCode+`"}`))
		req.Header.Set("Content-Type", "application/json")
		assertHTTPProblem(t, h.totpDisable(httptest.NewRecorder(), req, auth), http.StatusForbidden, "not_allowed")
		if !drv.totpEnabled || drv.disabledSet {
			t.Fatalf("expected TOTP to remain enabled, driver=%+v", drv)
		}
	})

	t.Run("valid password and code returns 200 and disables TOTP", func(t *testing.T) {
		h, drv := newHandler(true)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/settings/totp/disable", strings.NewReader(`{"password":"`+password+`","totp":"`+validCode+`"}`))
		req.Header.Set("Content-Type", "application/json")
		if err := h.totpDisable(rec, req, auth); err != nil {
			t.Fatalf("expected disable success, got %v", err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("expected HTTP 200, got %d: %s", rec.Code, rec.Body.String())
		}
		if drv.totpEnabled || !drv.disabledSet {
			t.Fatalf("expected TOTP disabled in DB, driver=%+v", drv)
		}
		if drv.secretEnc != "" {
			t.Fatalf("expected secret cleared, got %q", drv.secretEnc)
		}
	})
}
