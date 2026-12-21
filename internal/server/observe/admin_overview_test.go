package observe

import (
	"context"
	"errors"
	"strings"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/internal/server/core"
)

type fakeOverviewAccountsDriver struct {
	rows [][]any
}

func (d *fakeOverviewAccountsDriver) Close() error                                 { return nil }
func (d *fakeOverviewAccountsDriver) Dialect() string                              { return dialect.Postgres }
func (d *fakeOverviewAccountsDriver) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (d *fakeOverviewAccountsDriver) Exec(context.Context, string, any, any) error { return nil }
func (d *fakeOverviewAccountsDriver) Query(_ context.Context, query string, _, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	if strings.Contains(query, `"site_accounts"`) {
		*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{"status", "schedulable"}, data: d.rows}}
		return nil
	}
	*out = entsql.Rows{ColumnScanner: &fakeObsRows{cols: []string{"id"}, data: nil}}
	return nil
}

func TestAdminOverviewNormalAccountsRequiresSchedulable(t *testing.T) {
	db := ent.NewClient(ent.Driver(&fakeOverviewAccountsDriver{
		rows: [][]any{
			{"active", true},
			{"active", false},
			{"normal", false},
			{"error", false},
			{"rate_limited", true},
		},
	}))
	s := &core.Server{Database: db}
	ov, err := buildAdminOverview(context.Background(), s, true, nil)
	if err != nil {
		t.Fatalf("buildAdminOverview failed: %v", err)
	}
	if ov.Accounts.Total != 5 || ov.Accounts.Normal != 1 || ov.Accounts.Error != 1 || ov.Accounts.RateLimited != 1 {
		t.Fatalf("expected total=5 normal=1 error=1 rate_limited=1, got %+v", ov.Accounts)
	}
}
