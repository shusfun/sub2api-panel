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
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/keypurpose"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgerday"
	"sub2api-panel/ent/ledgerevent"
	"sub2api-panel/ent/ledgerhour"
	"sub2api-panel/ent/ledgersample"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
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
func (d *fakeLedgerDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeLedgerDriver) Close() error                                 { return nil }
func (d *fakeLedgerDriver) Dialect() string                              { return dialect.Postgres }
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

func TestLedgerProfitComputesFromCenterUsageMicros(t *testing.T) {
	hour1 := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC).Unix()
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"sites"`):
				return []string{site.FieldID}, [][]any{{int64(1)}}, nil
			case strings.Contains(query, `"runtime_settings"`):
				return []string{"id", "key", "value", "updated"}, [][]any{{int64(1), LedgerSettingsKey, `{}`, int64(100)}}, nil
			case strings.Contains(query, `"usage_key_hours"`):
				return usagekeyhour.Columns, [][]any{
					// id, site_id, hour, key_id, model, req, in, out, cr, cw, std, actual, cost, sealed, updated
					{int64(1), int64(1), hour1, int64(10), "claude", int64(5), int64(0), int64(0), int64(0), int64(0), int64(10_000_000), int64(12_000_000), int64(4_000_000), true, hour1},
					{int64(2), int64(1), hour1, int64(20), "claude", int64(2), int64(0), int64(0), int64(0), int64(0), int64(3_000_000), int64(5_000_000), int64(2_000_000), true, hour1},
				}, nil
			case strings.Contains(query, `"usage_hours"`):
				return usagehour.Columns, [][]any{
					// id, site_id, hour, group_id, account_id, model, req, in, out, cr, cw, std, actual, cost, sealed, updated
					{int64(1), int64(1), hour1, int64(1), int64(101), "claude", int64(7), int64(0), int64(0), int64(0), int64(0), int64(13_000_000), int64(17_000_000), int64(6_000_000), true, hour1},
				}, nil
			case strings.Contains(query, `"key_purposes"`):
				return keypurpose.Columns, [][]any{
					{int64(1), int64(1), int64(20), "self", "", hour1},
				}, nil
			case strings.Contains(query, `"site_api_keys"`):
				return siteapikey.Columns, [][]any{
					{int64(1), int64(1), int64(10), int64(100), "k1", "sk-", "••••1", nil, "active", int64(0), int64(0), nil, hour1},
					{int64(2), int64(1), int64(20), int64(200), "k2", "sk-", "••••2", nil, "active", int64(0), int64(0), nil, hour1},
				}, nil
			case strings.Contains(query, `"site_users"`):
				return siteuser.Columns, [][]any{
					{int64(1), int64(1), int64(100), "buyer@example.com", "buyer", "user", int64(0), "active", 10, hour1, false, hour1},
					{int64(2), int64(1), int64(200), "self@example.com", "self", "user", int64(0), "active", 10, hour1, false, hour1},
				}, nil
			case strings.Contains(query, `"site_accounts"`):
				return siteaccount.Columns, [][]any{
					{int64(1), int64(1), int64(101), "主号A", "anthropic", "oauth", true, "active", true, 1, 5, int64(1_500_000), nil, false, nil, hour1, hour1},
				}, nil
			case strings.Contains(query, `"ledger_accounts"`):
				return ledgeraccount.Columns, nil, nil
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
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}

	// Exclude self cost (default true)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/billing/profit?site_key=site-alpha&start=2026-12-01&end=2026-12-01&exclude_self=true", nil)
	if err := h.ledgerProfit(rec, req, owner); err != nil {
		t.Fatalf("ledgerProfit error: %v", err)
	}
	var got LedgerProfitSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Degraded {
		t.Fatalf("expected non-degraded center profit, got %+v", got)
	}
	if !near(microsToUSD(got.ExternalRevenueMicros), 12.0) || !near(microsToUSD(got.UpstreamCostMicros), 4.0) ||
		!near(microsToUSD(got.GrossProfitMicros), 8.0) || !near(microsToUSD(got.NetProfitMicros), 8.0) ||
		!near(microsToUSD(got.SelfRevenueMicros), 5.0) || !near(microsToUSD(got.SelfUpstreamCostMicros), 2.0) {
		t.Fatalf("unexpected excluded profit totals: %+v", got)
	}
	if len(got.ByAccount) != 1 || got.ByAccount[0].AccountName != "主号A" || got.ByAccount[0].EffectiveMultiplier == nil || !near(*got.ByAccount[0].EffectiveMultiplier, 1.5) {
		t.Fatalf("unexpected ByAccount: %+v", got.ByAccount)
	}

	// Include self cost (exclude_self=false): self key counts toward cost, NOT revenue.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/admin/billing/profit?site_key=site-alpha&start=2026-12-01&end=2026-12-01&exclude_self=false", nil)
	if err := h.ledgerProfit(rec2, req2, owner); err != nil {
		t.Fatalf("ledgerProfit error: %v", err)
	}
	var got2 LedgerProfitSummary
	if err := json.Unmarshal(rec2.Body.Bytes(), &got2); err != nil {
		t.Fatal(err)
	}
	if !near(microsToUSD(got2.ExternalRevenueMicros), 12.0) || !near(microsToUSD(got2.UpstreamCostMicros), 6.0) || !near(microsToUSD(got2.NetProfitMicros), 6.0) {
		t.Fatalf("unexpected included profit totals: %+v", got2)
	}

	// Issuer cannot access profit (403 not_allowed).
	issuer := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 2, RoleCode: platform.RoleIssuer, Status: platform.OperatorStatusActive,
		Grants: []platform.OperatorGrant{{RoleCode: platform.RoleIssuer, SiteID: 1}},
	}}
	err := h.ledgerProfit(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/admin/billing/profit?site_key=site-alpha&start=2026-12-01&end=2026-12-01", nil), issuer)
	assertProblemStatus(t, err, http.StatusForbidden, "not_allowed")
}

func TestLedgerProfitDegradedWhenCenterEmpty(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			switch {
			case strings.Contains(query, `"sites"`):
				return []string{site.FieldID}, [][]any{{int64(1)}}, nil
			case strings.Contains(query, `"runtime_settings"`):
				return []string{"id", "key", "value", "updated"}, [][]any{{int64(1), LedgerSettingsKey, `{"excluded_self_user_ids":[1]}`, int64(100)}}, nil
			case strings.Contains(query, `"usage_key_hours"`):
				return usagekeyhour.Columns, nil, nil
			case strings.Contains(query, `"usage_hours"`):
				return usagehour.Columns, nil, nil
			case strings.Contains(query, `"usage_days"`):
				return usageday.Columns, nil, nil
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
	owner := core.SessionAuth{Operator: platform.OperatorPrincipal{
		ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive,
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/billing/profit?site_key=site-alpha&start=2026-12-01&end=2026-12-02&exclude_self=true", nil)
	rec := httptest.NewRecorder()
	if err := h.ledgerProfit(rec, req, owner); err != nil {
		t.Fatalf("ledgerProfit failed: %v", err)
	}
	var got LedgerProfitSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Degraded || got.DegradedReason != centerProfitUnavailableReason || got.UpstreamCostSource != "unavailable" || got.ExcludeSelf {
		t.Fatalf("expected degraded response, got %+v", got)
	}
}

func TestLedgerLocalMultipliersReadsSiteAccountMicros(t *testing.T) {
	now := time.Now().Unix()
	db := ent.NewClient(ent.Driver(&fakeLedgerDriver{
		queryFn: func(query string, _ any) ([]string, [][]any, error) {
			if !strings.Contains(query, `"site_accounts"`) {
				return nil, nil, errors.New("expected site_accounts query")
			}
			return siteaccount.Columns, [][]any{
				{int64(1), int64(1), int64(10), "A", "anthropic", "oauth", true, "active", true, 1, 5, int64(1_250_000), nil, false, nil, now, now},
				{int64(2), int64(1), int64(20), "B", "openai", "apikey", false, "active", true, 1, 5, int64(500_000), nil, false, nil, now, now},
			}, nil
		},
	}))
	accounts := []*ent.LedgerAccount{{AccountID: 10}, {AccountID: 20}, {AccountID: 10}}
	got, err := ledgerLocalMultipliers(context.Background(), db, 1, accounts)
	if err != nil {
		t.Fatalf("ledgerLocalMultipliers failed: %v", err)
	}
	if len(got) != 2 || got[10] == nil || *got[10] != 1_250_000 || got[20] == nil || *got[20] != 500_000 {
		t.Fatalf("unexpected multipliers: %+v", got)
	}
}
