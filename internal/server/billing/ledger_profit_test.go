package billing

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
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

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgerday"
	"sub2api-panel/ent/ledgerevent"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/ledgersample"
	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
)

type fakeLedgerRows struct {
	cols []string
	data [][]any
	idx  int
}

func (f *fakeLedgerRows) Close() error                               { return nil }
func (f *fakeLedgerRows) ColumnTypes() ([]*stdsql.ColumnType, error) { return nil, nil }
func (f *fakeLedgerRows) Columns() ([]string, error)                 { return f.cols, nil }
func (f *fakeLedgerRows) Err() error                                 { return nil }
func (f *fakeLedgerRows) NextResultSet() bool                        { return false }
func (f *fakeLedgerRows) Next() bool {
	if f.idx >= len(f.data) {
		return false
	}
	f.idx++
	return true
}

func (f *fakeLedgerRows) Scan(dest ...any) error {
	row := f.data[f.idx-1]
	for i := range dest {
		val := row[i]
		if scanner, ok := dest[i].(stdsql.Scanner); ok {
			if err := scanner.Scan(val); err != nil {
				return err
			}
			continue
		}
		if val == nil {
			continue
		}
		dv := reflect.ValueOf(dest[i])
		if dv.Kind() != reflect.Ptr {
			continue
		}
		target := dv.Elem()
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

type fakeLedgerDriver struct {
	queryFn func(query string, args any) (cols []string, rows [][]any, err error)
}

func (d *fakeLedgerDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeLedgerDriver) Tx(context.Context) (dialect.Tx, error)     { return nil, errors.New("no tx") }
func (d *fakeLedgerDriver) Close() error                               { return nil }
func (d *fakeLedgerDriver) Dialect() string                            { return dialect.Postgres }
func (d *fakeLedgerDriver) Query(_ context.Context, query string, args, v any) error {
	cols, rows, err := d.queryFn(query, args)
	if err != nil {
		return err
	}
	if out, ok := v.(*entsql.Rows); ok {
		*out = entsql.Rows{ColumnScanner: &fakeLedgerRows{cols: cols, data: rows}}
	}
	return nil
}

func TestLedgerProfitScopeExcludeSelf(t *testing.T) {
	users := map[int64]*ledgerProfitUserTotals{
		1: {requests: 2, revenue: 10, stdCost: 8, upstream: 3},
		2: {requests: 1, revenue: 4, stdCost: 3, upstream: 2},
	}
	excluded := []int64{1}
	withoutSelf := ledgerProfitScope(users, excluded, true)
	if withoutSelf.externalRevenue != 4 || withoutSelf.externalStdCost != 3 || withoutSelf.externalUpstream != 2 ||
		withoutSelf.selfRevenue != 10 || withoutSelf.selfUpstream != 3 || withoutSelf.externalRevenue-withoutSelf.externalUpstream != 2 {
		t.Fatalf("unexpected excluded totals %+v", withoutSelf)
	}
	withSelf := ledgerProfitScope(users, excluded, false)
	if withSelf.externalRevenue != 14 || withSelf.externalStdCost != 11 || withSelf.externalUpstream != 5 ||
		withSelf.selfRevenue != 10 || withSelf.selfUpstream != 3 || withSelf.externalRevenue-withSelf.externalUpstream != 9 {
		t.Fatalf("unexpected included totals %+v", withSelf)
	}
}

func TestLedgerExcludedSelfIDsAreValidatedAndDeduplicated(t *testing.T) {
	if !validExcludedSelfUserIDs([]int64{1, 2}) || validExcludedSelfUserIDs([]int64{0}) ||
		validExcludedSelfUserIDs(make([]int64, 201)) {
		t.Fatal("excluded user ID validation failed")
	}
	got := uniqueLedgerUserIDs([]int64{4, 4, 2, 0, 2})
	if len(got) != 2 || got[0] != 4 || got[1] != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestLedgerProfitDegradedWithoutOfficialDatabase(t *testing.T) {
	if got := ledgerProfitDegradedReason(false); got != gateProfitUnavailableReason {
		t.Fatalf("got %q", got)
	}
	if got := ledgerProfitDegradedReason(true); got != gateProfitUnavailableReason {
		t.Fatalf("got %q", got)
	}
}

func TestLedgerProfitDegradedForcesExcludeSelfFalse(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"runtime_settings"`):
				return []string{"id", "key", "value", "updated"}, [][]any{{int64(1), LedgerSettingsKey, `{"excluded_self_user_ids":[1]}`, int64(100)}}, nil
			case strings.Contains(query, `"ledger_hours"`):
				return ledgerhour.Columns, nil, nil
			case strings.Contains(query, `"ledger_days"`):
				return ledgerday.Columns, nil, nil
			case strings.Contains(query, `"ledger_events"`):
				return ledgerevent.Columns, nil, nil
			default:
				return nil, nil, nil
			}
		},
	}))
	h := &handler{s: &core.Server{Database: db, UsageLocation: time.UTC}}

	for _, rawQuery := range []string{"?start=2026-12-01&end=2026-12-02", "?start=2026-12-01&end=2026-12-02&exclude_self=true"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/billing/profit"+rawQuery, nil)
		rec := httptest.NewRecorder()
		if err := h.ledgerProfit(rec, req, core.SessionAuth{}); err != nil {
			t.Fatalf("query %q failed: %v", rawQuery, err)
		}
		var got LedgerProfitSummary
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode response failed: %v", err)
		}
		if !got.Degraded || got.DegradedReason != gateProfitUnavailableReason || got.UpstreamCostSource != "unavailable" {
			t.Fatalf("expected degraded response, got %+v", got)
		}
		if got.ExcludeSelf {
			t.Fatalf("expected ExcludeSelf=false in degraded mode for %q, got true", rawQuery)
		}
	}
}

func TestLedgerProfitFallbackAggregatesMultiDayByAccount(t *testing.T) {
	day1 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix()
	day2 := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).Unix()
	end := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"ledger_hours"`):
				return ledgerhour.Columns, nil, nil
			case strings.Contains(query, `"ledger_days"`):
				return ledgerday.Columns, [][]any{
					{int64(1), int64(101), day1, int64(10), 12.0, 6.0, 2.0, 7.5, "usage_delta", day1},
					{int64(2), int64(101), day2, int64(5), 6.0, 3.0, 1.0, nil, "", day2},
					{int64(3), int64(202), day1, int64(4), 5.0, 2.5, 0.5, 2.0, "usage_delta", day1},
				}, nil
			case strings.Contains(query, `"ledger_accounts"`):
				return ledgeraccount.Columns, [][]any{
					{int64(1), int64(101), int64(10), "fp1", "主号A", "claude", nil, day1, day1},
					{int64(2), int64(202), int64(11), "fp2", "备号B", "openai", nil, day1, day1},
				}, nil
			case strings.Contains(query, `"ledger_samples"`):
				return ledgersample.Columns, nil, nil
			case strings.Contains(query, `"ledger_events"`):
				return ledgerevent.Columns, nil, nil
			default:
				return nil, nil, nil
			}
		},
	}))
	h := &handler{s: &core.Server{Database: db, UsageLocation: time.UTC}}
	view := LedgerProfitSummary{Start: "2026-12-01", End: "2026-12-02", ExcludeSelf: true, ByAccount: []LedgerProfitAccountRow{}, ByUser: []LedgerProfitUserRow{}}
	if err := h.ledgerProfitFallback(context.Background(), db, view.Start, end, time.UTC, &view); err != nil {
		t.Fatalf("ledgerProfitFallback failed: %v", err)
	}
	if view.ExcludeSelf {
		t.Fatal("expected ExcludeSelf=false after fallback")
	}
	if len(view.ByAccount) != 2 {
		t.Fatalf("expected 2 aggregated account rows, got %d: %+v", len(view.ByAccount), view.ByAccount)
	}
	a101, a202 := view.ByAccount[0], view.ByAccount[1]
	if a101.AccountID != 101 || a101.AccountName != "主号A" || a101.Platform != "claude" ||
		a101.Requests != 15 || !near(a101.ExternalRevenueUSD, 18.0) || !near(a101.StdCostUSD, 12.0) ||
		!near(a101.UpstreamCostUSD, 11.5) || !near(a101.NetProfitUSD, 6.5) {
		t.Fatalf("unexpected account 101 row: %+v", a101)
	}
	if a202.AccountID != 202 || a202.Requests != 4 || !near(a202.ExternalRevenueUSD, 5.0) ||
		!near(a202.StdCostUSD, 3.0) || !near(a202.UpstreamCostUSD, 2.0) || !near(a202.NetProfitUSD, 3.0) {
		t.Fatalf("unexpected account 202 row: %+v", a202)
	}
	if !near(view.ExternalRevenueUSD, 23.0) || !near(view.ExternalStdCostUSD, 15.0) || !near(view.UpstreamCostUSD, 13.5) {
		t.Fatalf("unexpected summary totals: %+v", view)
	}
	if view.UpstreamCostSource != "mixed" {
		t.Fatalf("expected mixed source, got %q", view.UpstreamCostSource)
	}
}

func TestLedgerLocalMultipliersDeduplicatesAndCapsConcurrency(t *testing.T) {
	var inFlight, maxInFlight, queryCount atomic.Int32
	officialDB := officialent.NewClient(officialent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, args any) ([]string, [][]any, error) {
			if !strings.Contains(query, "LIMIT 1") {
				return nil, nil, errors.New("expected LIMIT 1 query")
			}
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer inFlight.Add(-1)
			queryCount.Add(1)
			time.Sleep(5 * time.Millisecond)

			vals, ok := args.([]any)
			if !ok || len(vals) == 0 {
				return []string{"account_rate_multiplier"}, nil, nil
			}
			id, ok := vals[0].(int64)
			if !ok {
				return []string{"account_rate_multiplier"}, nil, nil
			}
			return []string{"account_rate_multiplier"}, [][]any{{float64(id) / 100.0}}, nil
		},
	}))
	accounts := make([]*ent.LedgerAccount, 0, 22)
	for id := int64(1); id <= 20; id++ {
		accounts = append(accounts, &ent.LedgerAccount{AccountID: id})
	}
	accounts = append(accounts, &ent.LedgerAccount{AccountID: 1}, &ent.LedgerAccount{AccountID: 2})

	got, err := ledgerLocalMultipliers(context.Background(), officialDB, accounts)
	if err != nil {
		t.Fatalf("ledgerLocalMultipliers failed: %v", err)
	}
	if len(got) != 20 {
		t.Fatalf("expected 20 multipliers, got %d", len(got))
	}
	if queryCount.Load() != 20 {
		t.Fatalf("expected 20 deduplicated queries, got %d", queryCount.Load())
	}
	if maxInFlight.Load() > ledgerLocalMultiplierConcurrency {
		t.Fatalf("concurrency exceeded %d: got %d", ledgerLocalMultiplierConcurrency, maxInFlight.Load())
	}
	if got[1] == nil || !near(*got[1], 0.01) || got[20] == nil || !near(*got[20], 0.20) {
		t.Fatalf("unexpected multipliers: 1=%v 20=%v", got[1], got[20])
	}
}
