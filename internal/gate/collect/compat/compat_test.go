package compat

import (
	"context"
	stdsql "database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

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
	accepted := []string{"0.2.22", "v0.2.22", "V0.2.23+build.4", "0.3.0", "1.0.0"}
	for _, raw := range accepted {
		res, adapter := Evaluate(raw)
		if !res.Compatible || adapter == nil {
			t.Fatalf("expected %q to be compatible, got %+v", raw, res)
		}
		if res.MinSupportedVersion != MinSupportedVersion {
			t.Fatalf("unexpected min version %q", res.MinSupportedVersion)
		}
		if !adapter.Capabilities.AccountStatsCost || !adapter.Capabilities.AccountRateMultiplier {
			t.Fatalf("expected billing capabilities enabled for %q", raw)
		}
	}

	rejected := []string{"0.2.21", "v0.1.157", "0.2.22-rc.1", "0.0.0"}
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
