package billing

import (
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
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/ledgersample"
	"sub2api-panel/ent/ledgerwallet"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type fakeSummaryRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *fakeSummaryRows) Columns() ([]string, error)              { return r.cols, nil }
func (r *fakeSummaryRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *fakeSummaryRows) NextResultSet() bool                     { return false }
func (r *fakeSummaryRows) Close() error                            { return nil }
func (r *fakeSummaryRows) Err() error                              { return nil }
func (r *fakeSummaryRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *fakeSummaryRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(row[i]); err != nil {
				return err
			}
			continue
		}
		target := reflect.ValueOf(dest[i]).Elem()
		if row[i] == nil {
			target.Set(reflect.Zero(target.Type()))
			continue
		}
		rv := reflect.ValueOf(row[i])
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type fakeSummaryDriver struct {
	sites        map[string]int64
	siteAccounts map[int64][]int64 // site_id -> account_ids
	balances     map[int64]float64 // account_id -> balance USD
	now          int64
}

func (d *fakeSummaryDriver) Close() error                                 { return nil }
func (d *fakeSummaryDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeSummaryDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeSummaryDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeSummaryDriver) Query(_ context.Context, query string, args, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	argSlice, _ := args.([]any)
	switch {
	case strings.Contains(query, `FROM "sites"`):
		var rows [][]any
		if len(argSlice) > 0 {
			if key, ok := argSlice[0].(string); ok {
				if id, exists := d.sites[key]; exists {
					rows = append(rows, []any{id})
				}
			}
		}
		*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: []string{site.FieldID}, data: rows}}
		return nil

	case strings.Contains(query, `FROM "site_accounts"`):
		if strings.Contains(query, `SELECT DISTINCT`) || (strings.Contains(query, `SELECT "site_accounts"."account_id"`) && !strings.Contains(query, `rate_micros`)) {
			var rows [][]any
			for _, a := range argSlice {
				if sid, ok := toInt64Arg(a); ok {
					for _, accID := range d.siteAccounts[sid] {
						rows = append(rows, []any{accID})
					}
				}
			}
			*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: []string{siteaccount.FieldAccountID}, data: rows}}
			return nil
		}
		// Full site_account query (e.g. local multipliers).
		var rows [][]any
		allowed := map[int64]bool{}
		for _, a := range argSlice {
			if n, ok := toInt64Arg(a); ok {
				allowed[n] = true
			}
		}
		rowID := 1
		for sid, accs := range d.siteAccounts {
			for _, accID := range accs {
				if len(allowed) > 0 && !allowed[accID] && !allowed[sid] {
					continue
				}
				rows = append(rows, []any{
					int64(rowID), sid, accID, "acct", "openai", "apikey", false, "active", true,
					int64(1), int64(5), int64(1_000_000), nil, false, nil, d.now, d.now,
				})
				rowID++
			}
		}
		*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: siteaccount.Columns, data: rows}}
		return nil

	case strings.Contains(query, `FROM "ledger_accounts"`):
		filterIDs := map[int64]bool{}
		if strings.Contains(query, `"account_id" IN`) {
			for _, a := range argSlice {
				if n, ok := toInt64Arg(a); ok {
					filterIDs[n] = true
				}
			}
		}
		var rows [][]any
		id := int64(1)
		for _, accID := range []int64{101, 201} {
			if len(filterIDs) > 0 && !filterIDs[accID] {
				continue
			}
			rows = append(rows, []any{id, accID, int64(1), "fp", "acct", "openai", nil, d.now, d.now})
			id++
		}
		*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: ledgeraccount.Columns, data: rows}}
		return nil

	case strings.Contains(query, `FROM "ledger_wallets"`):
		rows := [][]any{{int64(1), "w1", "newapi", "api.example.com", float64(500000), int64(1), false, d.now, d.now}}
		*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: ledgerwallet.Columns, data: rows}}
		return nil

	case strings.Contains(query, `FROM "ledger_samples"`):
		if len(argSlice) == 0 {
			*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: ledgersample.Columns}}
			return nil
		}
		accID, ok := toInt64Arg(argSlice[0])
		if !ok {
			*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: ledgersample.Columns}}
			return nil
		}
		bal, exists := d.balances[accID]
		if !exists {
			*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: ledgersample.Columns}}
			return nil
		}
		rows := [][]any{{int64(1), int64(1), accID, d.now - 60, d.now - 30, bal, float64(10), nil, float64(1), "key", "USD"}}
		*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: ledgersample.Columns, data: rows}}
		return nil
	}

	*out = entsql.Rows{ColumnScanner: &fakeSummaryRows{cols: []string{"id"}, data: nil}}
	return nil
}

func toInt64Arg(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	default:
		return 0, false
	}
}

func TestLedgerSummaryFiltersBySiteKey(t *testing.T) {
	drv := &fakeSummaryDriver{
		sites: map[string]int64{
			"site-a": 1,
			"site-b": 2,
			"site-c": 3,
		},
		siteAccounts: map[int64][]int64{
			1: {101},
			2: {201},
			3: {},
		},
		balances: map[int64]float64{
			101: 100.0,
			201: 25.0,
		},
		now: time.Now().Unix(),
	}
	h := &handler{
		s: &core.Server{
			Database: ent.NewClient(ent.Driver(drv)),
		},
	}
	owner := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       1,
			Email:    "owner@panel.test",
			RoleCode: platform.RoleOwner,
			Status:   platform.OperatorStatusActive,
		},
	}

	callSummary := func(target string, auth core.SessionAuth) (*LedgerSummaryView, error) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		if err := h.ledgerSummary(rec, req, auth); err != nil {
			return nil, err
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned status %d: %s", target, rec.Code, rec.Body.String())
		}
		var view LedgerSummaryView
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatalf("%s decode: %v", target, err)
		}
		return &view, nil
	}

	va, err := callSummary("/api/admin/ledger/summary?site_key=site-a", owner)
	if err != nil {
		t.Fatalf("site-a error: %v", err)
	}
	if len(va.Accounts) != 1 || va.Accounts[0].AccountID != 101 || va.Totals.BalanceMicros != 100_000_000 {
		t.Fatalf("unexpected site-a summary: %+v", va)
	}

	vb, err := callSummary("/api/admin/ledger/summary?site_key=site-b", owner)
	if err != nil {
		t.Fatalf("site-b error: %v", err)
	}
	if len(vb.Accounts) != 1 || vb.Accounts[0].AccountID != 201 || vb.Totals.BalanceMicros != 25_000_000 {
		t.Fatalf("unexpected site-b summary: %+v", vb)
	}

	vc, err := callSummary("/api/admin/ledger/summary?site_key=site-c", owner)
	if err != nil {
		t.Fatalf("site-c error: %v", err)
	}
	if len(vc.Accounts) != 0 || vc.Totals.BalanceMicros != 0 {
		t.Fatalf("unexpected site-c summary: %+v", vc)
	}

	// Omitting site_key aggregates across all authorized sites.
	vAll, err := callSummary("/api/admin/ledger/summary", owner)
	if err != nil {
		t.Fatalf("all-sites error: %v", err)
	}
	if len(vAll.Accounts) != 2 || vAll.Totals.BalanceMicros != 125_000_000 {
		t.Fatalf("unexpected all-sites summary: %+v", vAll)
	}

	// Scoped operator gets 403 on unauthorized site_key and only their own site when omitted.
	opSiteA := core.SessionAuth{
		Operator: platform.OperatorPrincipal{
			ID:       2,
			Email:    "ops-a@panel.test",
			RoleCode: platform.RoleOperator,
			Status:   platform.OperatorStatusActive,
			Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
		},
	}
	_, err = callSummary("/api/admin/ledger/summary?site_key=site-b", opSiteA)
	var prob *platform.Problem
	if !errors.As(err, &prob) || prob.Status != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized site_key, got %v", err)
	}
	vScoped, err := callSummary("/api/admin/ledger/summary", opSiteA)
	if err != nil {
		t.Fatalf("scoped all error: %v", err)
	}
	if len(vScoped.Accounts) != 1 || vScoped.Accounts[0].AccountID != 101 || vScoped.Totals.BalanceMicros != 100_000_000 {
		t.Fatalf("scoped operator leaked other site ledger data: %+v", vScoped)
	}

	// Legacy numeric site_id rejected with 400.
	_, err = callSummary("/api/admin/ledger/summary?site_id=1", owner)
	if !errors.As(err, &prob) || prob.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for legacy site_id, got %v", err)
	}
}
