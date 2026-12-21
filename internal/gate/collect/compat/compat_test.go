package compat

import (
	"context"
	stdsql "database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	officialent "sub2api-panel/official"
)

type fakeRows struct {
	cols []string
	data [][]any
	idx  int
}

func (f *fakeRows) Close() error                               { return nil }
func (f *fakeRows) ColumnTypes() ([]*stdsql.ColumnType, error) { return nil, nil }
func (f *fakeRows) Columns() ([]string, error)                 { return f.cols, nil }
func (f *fakeRows) Err() error                                 { return nil }
func (f *fakeRows) NextResultSet() bool                        { return false }
func (f *fakeRows) Next() bool {
	if f.idx >= len(f.data) {
		return false
	}
	f.idx++
	return true
}
func (f *fakeRows) Scan(dest ...any) error {
	row := f.data[f.idx-1]
	for i := range dest {
		if scanner, ok := dest[i].(stdsql.Scanner); ok {
			if err := scanner.Scan(row[i]); err != nil {
				return err
			}
			continue
		}
		if row[i] == nil {
			continue
		}
		dv := reflect.ValueOf(dest[i])
		if dv.Kind() != reflect.Ptr {
			continue
		}
		target := dv.Elem()
		rv := reflect.ValueOf(row[i])
		if target.Kind() == reflect.Ptr {
			ptr := reflect.New(target.Type().Elem())
			ptr.Elem().Set(rv.Convert(target.Type().Elem()))
			target.Set(ptr)
			continue
		}
		target.Set(rv.Convert(target.Type()))
	}
	return nil
}

type fakeDriver struct {
	queryFn func(query string, args any) ([]string, [][]any, error)
}

func (d *fakeDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeDriver) Close() error                                 { return nil }
func (d *fakeDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeDriver) Query(_ context.Context, query string, args, v any) error {
	cols, rows, err := d.queryFn(query, args)
	if err != nil {
		return err
	}
	if out, ok := v.(*entsql.Rows); ok {
		*out = entsql.Rows{ColumnScanner: &fakeRows{cols: cols, data: rows}}
	}
	return nil
}

func TestCheckSupportedAndRejectedVersions(t *testing.T) {
	accepted := []string{"0.2.22", "v0.2.22", "V0.2.23+build.4", "0.2.30", "v0.2.30"}
	for _, raw := range accepted {
		res, adapter := Evaluate(raw)
		if !res.Compatible || adapter == nil {
			t.Fatalf("expected %q to be compatible, got %+v", raw, res)
		}
		if res.MinSupportedVersion != MinSupportedVersion || res.MaxSupportedVersion != MaxSupportedVersion {
			t.Fatalf("unexpected range %q..%q", res.MinSupportedVersion, res.MaxSupportedVersion)
		}
		if !adapter.Capabilities.AccountStatsCost || !adapter.Capabilities.AccountRateMultiplier {
			t.Fatalf("expected billing capabilities enabled for %q", raw)
		}
	}

	rejected := []string{"0.2.21", "v0.1.157", "0.2.22-rc.1", "0.0.0", "0.2.31", "0.3.0", "1.0.0"}
	for _, raw := range rejected {
		_, err := Check(raw)
		if !errors.Is(err, ErrUnsupportedVersion) {
			t.Fatalf("expected ErrUnsupportedVersion for %q, got %v", raw, err)
		}
		res, adapter := Evaluate(raw)
		if res.Compatible || adapter != nil || res.RejectReason == "" {
			t.Fatalf("expected rejection result for %q, got %+v", raw, res)
		}
	}

	invalid := []string{"", " ", "0.2", "abc", "0.2.22-", "-1.2.3"}
	for _, raw := range invalid {
		_, err := Check(raw)
		if !errors.Is(err, ErrInvalidVersion) {
			t.Fatalf("expected ErrInvalidVersion for %q, got %v", raw, err)
		}
	}
}

func TestVersionResolverPublicSettingsCacheAndFallback(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/settings/public" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"version":"0.2.30"}}`))
	}))
	defer srv.Close()

	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.UTC)
	resolver := NewVersionResolver(srv.URL, srv.Client(), nil,
		WithVersionCacheTTL(5*time.Minute),
		WithVersionClock(func() time.Time { return now }),
	)
	got1, err := resolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("first resolve failed: %v", err)
	}
	if got1.Version != "0.2.30" || got1.Source != VersionSourcePublicSettings {
		t.Fatalf("unexpected resolved version: %+v", got1)
	}
	got2, err := resolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("second resolve failed: %v", err)
	}
	if got2 != got1 || hits.Load() != 1 {
		t.Fatalf("expected cached hit without repeat request, got hits=%d res=%+v", hits.Load(), got2)
	}

	// Failure falls back to schema_migrations and tags source as inferred.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()

	db := officialent.NewClient(officialent.Driver(&fakeDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			return []string{"filename"}, [][]any{{"252_channel_pricing_ultrafast_multiplier.sql"}}, nil
		},
	}))
	fallbackResolver := NewVersionResolver(failSrv.URL, failSrv.Client(), db, WithVersionFallbackTTL(time.Minute))
	fb, err := fallbackResolver.Resolve(context.Background())
	if err != nil {
		t.Fatalf("fallback resolve failed: %v", err)
	}
	if fb.Version != "0.2.23" || fb.Source != VersionSourceMigrationsInferred {
		t.Fatalf("expected inferred fallback 0.2.23, got %+v", fb)
	}

	// Below 0.2.22 from public settings is rejected by Check/Evaluate.
	oldSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"version":"0.2.21"}}`))
	}))
	defer oldSrv.Close()
	oldDet, err := NewVersionResolver(oldSrv.URL, oldSrv.Client(), nil).Resolve(context.Background())
	if err != nil {
		t.Fatalf("old public settings resolve failed: %v", err)
	}
	if _, err := Check(oldDet.Version); !errors.Is(err, ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion for %q, got %v", oldDet.Version, err)
	}
}

func TestDetectVersionFromMigrations(t *testing.T) {
	cases := []struct {
		name string
		rows []string
		want string
	}{
		{name: "empty fails closed", rows: nil, want: "0.0.0"},
		{name: "pre 0.2.22 rejected", rows: []string{"249_mcp_oauth.sql", "250_openai_cache_write_ttl.sql"}, want: "0.2.21"},
		{name: "0.2.22 detected", rows: []string{"250_openai_cache_write_ttl.sql", "251_group_force_openai_ultrafast.sql"}, want: "0.2.22"},
		{name: "0.2.23 detected", rows: []string{"251_group_force_openai_ultrafast.sql", "252_channel_pricing_ultrafast_multiplier.sql"}, want: "0.2.23"},
		{name: "future migration accepted", rows: []string{"260_future_change.sql"}, want: "0.2.23"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := officialent.NewClient(officialent.Driver(&fakeDriver{
				queryFn: func(query string, args any) ([]string, [][]any, error) {
					vals, _ := args.([]any)
					switch {
					case strings.Contains(query, ">=") && strings.Contains(query, "<"):
						minPrefix := vals[0].(string)
						maxPrefix := vals[1].(string)
						for _, r := range tc.rows {
							if r >= minPrefix && r < maxPrefix {
								return []string{"filename"}, [][]any{{r}}, nil
							}
						}
						return []string{"filename"}, nil, nil
					case strings.Contains(query, ">="):
						minPrefix := ""
						if len(vals) > 0 {
							minPrefix = vals[0].(string)
						}
						var matched [][]any
						for _, r := range tc.rows {
							if r >= minPrefix {
								matched = append(matched, []any{r})
							}
						}
						return []string{"filename"}, matched, nil
					default:
						if len(tc.rows) > 0 {
							return []string{"filename"}, [][]any{{tc.rows[0]}}, nil
						}
						return []string{"filename"}, nil, nil
					}
				},
			}))
			got, err := DetectVersionFromMigrations(context.Background(), client)
			if err != nil {
				t.Fatalf("DetectVersionFromMigrations error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
