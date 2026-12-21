package upgrade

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
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/ghrelease"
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
	case strings.Contains(query, `"operator_site_grants"`):
		if out, ok := v.(*entsql.Rows); ok {
			*out = entsql.Rows{ColumnScanner: &fakeOpRows{cols: operatorsitegrant.Columns, data: nil}}
		}
	}
	return nil
}

func TestStartUpgradeOptionalStepUpMatrix(t *testing.T) {
	secret, err := platform.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	box := platform.NewSecretBox("unit-test-upgrade-step-up-32-byte")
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
		wantPlanSt  string
	}{
		{"disabled empty", false, nil, "", http.StatusOK, "running"},
		{"disabled wrong", false, nil, "000000", http.StatusOK, "running"},
		{"disabled valid", false, nil, validCode, http.StatusOK, "running"},
		{"enabled empty", true, nil, "", http.StatusForbidden, "planned"},
		{"enabled wrong", true, nil, "000000", http.StatusForbidden, "planned"},
		{"enabled valid", true, nil, validCode, http.StatusOK, "running"},
		{"lookup fail empty", false, errors.New("db down"), "", http.StatusForbidden, "planned"},
		{"lookup fail valid", true, errors.New("db down"), validCode, http.StatusForbidden, "planned"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			store := newMemUpgradeStore()
			store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", SiteName: "Canary", Version: "0.2.22", DeviceID: "d1", GateOnline: true, HealthStatus: "healthy"}
			disp := &fakeCmdDisp{cmds: map[string]*gatehub.CommandRecord{}}
			drv := &fakeOpDriver{totpEnabled: tc.totpEnabled, secretEnc: sealed, queryErr: tc.queryErr, email: email}
			srv := &core.Server{Database: ent.NewClient(ent.Driver(drv)), SecretBox: box}
			rel := fakeReleases{releases: []ghrelease.Release{{
				Tag:       "v0.2.23",
				Published: now,
				Assets: []ghrelease.Asset{{
					Name:   "sub2api-linux-amd64.tar.gz",
					URL:    "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.23/app.tar.gz",
					Digest: "sha256:" + strings.Repeat("c", 64),
				}},
			}}}
			svc, err := NewService(Options{
				Store:      store,
				Releases:   rel,
				Dispatcher: disp,
				VerifyTOTP: srv.VerifyOptionalOperatorStepUp,
				NowFn:      func() time.Time { return now },
			})
			if err != nil {
				t.Fatalf("new service: %v", err)
			}
			planID, err := svc.CreatePlan(context.Background(), op, PlanRequest{Version: "0.2.23", Waves: [][]string{{"s1"}}})
			if err != nil {
				t.Fatalf("create plan: %v", err)
			}
			mux := http.NewServeMux()
			RegisterRoutes(mux, svc, func(*http.Request) (platform.OperatorPrincipal, error) { return op, nil })
			body, _ := json.Marshal(map[string]string{"totp": tc.code})
			req := httptest.NewRequest(http.MethodPost, "/api/fleet/upgrades/"+planID+"/start", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("expected HTTP %d, got %d body=%s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			plan, _ := store.GetPlan(context.Background(), planID)
			if plan.Status != tc.wantPlanSt {
				t.Fatalf("expected plan status %q, got %q", tc.wantPlanSt, plan.Status)
			}
		})
	}
}
