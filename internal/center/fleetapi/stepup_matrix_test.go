package fleetapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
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
	"sub2api-panel/internal/server/core"
)

type fakeOpRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeOpRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeOpRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeOpRows) NextResultSet() bool                     { return false }
func (r *fakeOpRows) Close() error                            { return nil }
func (r *fakeOpRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeOpRows) Err() error { return nil }
func (r *fakeOpRows) Scan(dest ...any) error {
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

type fakeOpResult int64

func (r fakeOpResult) LastInsertId() (int64, error) { return 0, nil }
func (r fakeOpResult) RowsAffected() (int64, error) { return int64(r), nil }

type fakeOpDriver struct {
	totpEnabled bool
	secretEnc   string
	lastStep    int64
	queryErr    error
	email       string
}

func (d *fakeOpDriver) Close() error    { return nil }
func (d *fakeOpDriver) Dialect() string { return dialect.Postgres }
func (d *fakeOpDriver) Tx(context.Context) (dialect.Tx, error) {
	return nil, errors.New("no tx")
}

func (d *fakeOpDriver) Exec(_ context.Context, query string, args, v any) error {
	if strings.Contains(query, `"operators"`) && strings.Contains(query, `UPDATE`) {
		if argSlice, ok := args.([]any); ok && len(argSlice) > 0 {
			if step, ok := argSlice[0].(int64); ok {
				d.lastStep = step
			}
		}
	}
	if out, ok := v.(*sql.Result); ok {
		*out = fakeOpResult(1)
	}
	return nil
}

func (d *fakeOpDriver) Query(_ context.Context, query string, _, v any) error {
	if d.queryErr != nil {
		return d.queryErr
	}
	switch {
	case strings.Contains(query, `"operators"`):
		rows := [][]any{{
			int64(1), d.email, "Owner", "hash", d.secretEnc, d.totpEnabled, int64(0), d.lastStep,
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, int64(100), int64(100), int64(0),
		}}
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeOpRows{cols: operator.Columns, data: rows}}
		}
	case strings.Contains(query, `INSERT INTO`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeOpRows{cols: []string{"id"}, data: [][]any{{int64(1)}}}}
		}
	case strings.Contains(query, `"operator_site_grants"`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeOpRows{cols: operatorsitegrant.Columns, data: nil}}
		}
	}
	return nil
}

func TestWriteHandlersOptionalStepUpMatrix(t *testing.T) {
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	box := platform.NewSecretBox("unit-test-fleet-step-up-32-bytes!")
	email := "owner@panel.test"
	sealed := box.Seal(platform.OperatorTOTPAAD(email), []byte(secret))
	validCode, err := platform.ComputeTOTP(secret, time.Now())
	if err != nil {
		t.Fatalf("compute totp: %v", err)
	}
	op := platform.OperatorPrincipal{
		ID: 1, Email: email, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}

	cases := []struct {
		name        string
		totpEnabled bool
		queryErr    error
		code        string
		wantStatus  int
		wantEnqueue int
	}{
		{"disabled empty", false, nil, "", http.StatusAccepted, 1},
		{"disabled wrong", false, nil, "000000", http.StatusAccepted, 1},
		{"disabled valid", false, nil, validCode, http.StatusAccepted, 1},
		{"enabled empty", true, nil, "", http.StatusForbidden, 0},
		{"enabled wrong", true, nil, "000000", http.StatusForbidden, 0},
		{"enabled valid", true, nil, validCode, http.StatusAccepted, 1},
		{"lookup fail empty", false, errors.New("db down"), "", http.StatusForbidden, 0},
		{"lookup fail valid", true, errors.New("db down"), validCode, http.StatusForbidden, 0},
	}

	routes := []struct {
		name string
		path string
		body func(code string) map[string]any
	}{
		{
			name: "account_actions",
			path: "/api/fleet/accounts/s1/10/actions",
			body: func(code string) map[string]any {
				return map[string]any{"action": "disable", "totp": code}
			},
		},
		{
			name: "user_actions",
			path: "/api/fleet/users/actions",
			body: func(code string) map[string]any {
				return map[string]any{
					"targets": []map[string]string{{"site_key": "s1", "user_id": "10"}},
					"action":  "disable",
					"totp":    code,
				}
			},
		},
	}

	for _, rt := range routes {
		for _, tc := range cases {
			t.Run(rt.name+"/"+tc.name, func(t *testing.T) {
				now := time.Now()
				repo := &fakeRepo{
					sites:   []SiteRow{{ID: 1, SiteKey: "s1", Name: "Alpha"}},
					devices: []GateDeviceRow{{DeviceID: "d1", SiteKey: "s1", Status: "active", LastSeenAt: now.Unix()}},
				}
				cmds := &fakeCommands{}
				drv := &fakeOpDriver{totpEnabled: tc.totpEnabled, secretEnc: sealed, queryErr: tc.queryErr, email: email}
				srv := &core.Server{
					Origin:    "https://panel.test",
					Database:  ent.NewClient(ent.Driver(drv)),
					SecretBox: box,
				}
				mux := http.NewServeMux()
				// Intentionally leave VerifyTOTP nil to verify the default Server.VerifyOptionalOperatorStepUp wiring.
				RegisterRoutes(mux, Config{
					Server:   srv,
					Repo:     repo,
					Commands: cmds,
					NowFn:    func() time.Time { return now },
					AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
						return core.SessionAuth{Operator: op}, nil
					},
				})
				var buf bytes.Buffer
				_ = json.NewEncoder(&buf).Encode(rt.body(tc.code))
				req := httptest.NewRequest(http.MethodPost, rt.path, &buf)
				req.Header.Set("Origin", "https://panel.test")
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, req)
				if rec.Code != tc.wantStatus {
					t.Fatalf("expected HTTP %d, got %d body=%s", tc.wantStatus, rec.Code, rec.Body.String())
				}
				if len(cmds.enqueued) != tc.wantEnqueue {
					t.Fatalf("expected %d enqueued commands, got %d", tc.wantEnqueue, len(cmds.enqueued))
				}
			})
		}
	}
}
