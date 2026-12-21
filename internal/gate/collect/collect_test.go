package collect

import (
	"context"
	stdsql "database/sql"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate/collect/compat"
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

type recordedQuery struct {
	query string
	args  []any
}

type fakeDB struct {
	mu      sync.Mutex
	queries []recordedQuery
	usage   []usageFixture
	users   []userFixture
	keys    []keyFixture
	accts   []accountFixture
	groups  []groupFixture
	ags     []accountGroupFixture
}

type usageFixture struct {
	id                    int64
	userID                int64
	apiKeyID              int64
	groupID               int64
	accountID             int64
	model                 string
	inputTokens           int64
	outputTokens          int64
	cacheReadTokens       int64
	cacheCreationTokens   int64
	totalCost             float64
	actualCost            float64
	accountStatsCost      *float64
	accountRateMultiplier *float64
	createdAt             time.Time
}

type userFixture struct {
	id             int64
	email          string
	username       string
	role           string
	balance        float64
	frozenBalance  float64
	totalRecharged float64
	concurrency    int
	rpmLimit       int
	status         string
	updatedAt      time.Time
}

type keyFixture struct {
	id        int64
	userID    int64
	key       string
	name      string
	groupID   *int64
	status    string
	quota     float64
	quotaUsed float64
	updatedAt time.Time
}

type accountFixture struct {
	id             int64
	name           string
	platform       string
	typ            string
	extraJSON      []byte
	concurrency    int
	priority       int
	rateMultiplier float64
	status         string
	schedulable    bool
	updatedAt      time.Time
}

type groupFixture struct {
	id                 int64
	name               string
	platform           string
	status             string
	isExclusive        bool
	rateMultiplier     float64
	peakRateEnabled    bool
	peakStart          string
	peakEnd            string
	peakRateMultiplier float64
	updatedAt          time.Time
}

type accountGroupFixture struct {
	accountID int64
	groupID   int64
	priority  int
	createdAt time.Time
}

func (f *fakeDB) Exec(context.Context, string, any, any) error { return nil }
func (f *fakeDB) Tx(context.Context) (dialect.Tx, error)       { return nil, errors.New("no tx") }
func (f *fakeDB) Close() error                                 { return nil }
func (f *fakeDB) Dialect() string                              { return dialect.Postgres }

func (f *fakeDB) Query(_ context.Context, query string, args, v any) error {
	var argSlice []any
	if s, ok := args.([]any); ok {
		argSlice = append([]any(nil), s...)
	}
	f.mu.Lock()
	f.queries = append(f.queries, recordedQuery{query: query, args: argSlice})
	f.mu.Unlock()

	cols, rows := f.dispatch(query, argSlice)
	if out, ok := v.(*entsql.Rows); ok {
		*out = entsql.Rows{ColumnScanner: &fakeRows{cols: cols, data: rows}}
	}
	return nil
}

var limitRe = regexp.MustCompile(`LIMIT\s+(\d+)`)

func extractLimit(query string, args []any) int {
	if m := limitRe.FindStringSubmatch(query); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			return n
		}
	}
	if strings.Contains(query, "LIMIT $") && len(args) > 0 {
		switch v := args[len(args)-1].(type) {
		case int:
			return v
		case int64:
			return int(v)
		}
	}
	return math.MaxInt
}

func (f *fakeDB) dispatch(query string, args []any) ([]string, [][]any) {
	limit := extractLimit(query, args)
	switch {
	case strings.Contains(query, `"usage_logs"`):
		var minID int64
		if len(args) > 0 {
			if id, ok := args[0].(int64); ok {
				minID = id
			}
		}
		var rows [][]any
		for _, u := range f.usage {
			if u.id <= minID {
				continue
			}
			var stats, mult any
			if u.accountStatsCost != nil {
				stats = *u.accountStatsCost
			}
			if u.accountRateMultiplier != nil {
				mult = *u.accountRateMultiplier
			}
			rows = append(rows, []any{
				u.id, u.userID, u.apiKeyID, u.groupID, u.accountID,
				u.model, u.inputTokens, u.outputTokens, u.cacheReadTokens, u.cacheCreationTokens,
				u.totalCost, u.actualCost, mult, stats, int8(0), nil, u.createdAt,
			})
			if len(rows) >= limit {
				break
			}
		}
		return []string{
			"id", "user_id", "api_key_id", "group_id", "account_id",
			"model", "input_tokens", "output_tokens", "cache_read_tokens", "cache_creation_tokens",
			"total_cost", "actual_cost", "account_rate_multiplier", "account_stats_cost", "billing_type", "duration_ms", "created_at",
		}, rows

	case strings.Contains(query, `"users"`):
		curT, curID := parseTimeIDCursor(query, args)
		var rows [][]any
		for _, u := range f.users {
			if !afterTimeID(u.updatedAt, u.id, curT, curID) {
				continue
			}
			rows = append(rows, []any{
				u.id, u.email, u.username, u.role, u.balance, u.frozenBalance, u.totalRecharged,
				u.concurrency, u.rpmLimit, u.status, u.updatedAt, u.updatedAt, nil,
			})
			if len(rows) >= limit {
				break
			}
		}
		return []string{
			"id", "email", "username", "role", "balance", "frozen_balance", "total_recharged",
			"concurrency", "rpm_limit", "status", "created_at", "updated_at", "deleted_at",
		}, rows

	case strings.Contains(query, `"api_keys"`):
		curT, curID := parseTimeIDCursor(query, args)
		var rows [][]any
		for _, k := range f.keys {
			if !afterTimeID(k.updatedAt, k.id, curT, curID) {
				continue
			}
			var gid any
			if k.groupID != nil {
				gid = *k.groupID
			}
			rows = append(rows, []any{
				k.id, k.userID, k.key, k.name, gid, k.status, k.quota, k.quotaUsed,
				nil, nil, k.updatedAt, k.updatedAt, nil,
			})
			if len(rows) >= limit {
				break
			}
		}
		return []string{
			"id", "user_id", "key", "name", "group_id", "status", "quota", "quota_used",
			"last_used_at", "expires_at", "created_at", "updated_at", "deleted_at",
		}, rows

	case strings.Contains(query, `"accounts"`):
		curT, curID := parseTimeIDCursor(query, args)
		var rows [][]any
		for _, a := range f.accts {
			if !afterTimeID(a.updatedAt, a.id, curT, curID) {
				continue
			}
			rows = append(rows, []any{
				a.id, a.name, a.platform, a.typ, a.extraJSON, a.concurrency, a.priority,
				a.rateMultiplier, a.status, a.schedulable, nil, nil, a.updatedAt, a.updatedAt, nil,
			})
			if len(rows) >= limit {
				break
			}
		}
		return []string{
			"id", "name", "platform", "type", "extra", "concurrency", "priority",
			"rate_multiplier", "status", "schedulable", "last_used_at", "expires_at", "created_at", "updated_at", "deleted_at",
		}, rows

	case strings.Contains(query, `"account_groups"`):
		want := map[int64]bool{}
		for _, a := range args {
			if id, ok := a.(int64); ok {
				want[id] = true
			}
		}
		var rows [][]any
		for _, ag := range f.ags {
			if len(want) > 0 && !want[ag.accountID] {
				continue
			}
			rows = append(rows, []any{ag.accountID, ag.groupID, ag.priority, ag.createdAt})
		}
		return []string{"account_id", "group_id", "priority", "created_at"}, rows

	case strings.Contains(query, `"groups"`):
		curT, curID := parseTimeIDCursor(query, args)
		var rows [][]any
		for _, g := range f.groups {
			if !afterTimeID(g.updatedAt, g.id, curT, curID) {
				continue
			}
			rows = append(rows, []any{
				g.id, g.name, g.platform, g.status, g.isExclusive, g.rateMultiplier,
				g.peakRateEnabled, g.peakStart, g.peakEnd, g.peakRateMultiplier,
				g.updatedAt, g.updatedAt, nil,
			})
			if len(rows) >= limit {
				break
			}
		}
		return []string{
			"id", "name", "platform", "status", "is_exclusive", "rate_multiplier",
			"peak_rate_enabled", "peak_start", "peak_end", "peak_rate_multiplier",
			"created_at", "updated_at", "deleted_at",
		}, rows
	}
	return nil, nil
}

func parseTimeIDCursor(query string, args []any) (time.Time, int64) {
	if strings.Contains(query, "LIMIT $") && len(args) > 0 {
		args = args[:len(args)-1]
	}
	var curT time.Time
	var curID int64
	for _, a := range args {
		switch v := a.(type) {
		case time.Time:
			curT = v.UTC()
		case int64:
			curID = v
		}
	}
	return curT, curID
}

func afterTimeID(t time.Time, id int64, curT time.Time, curID int64) bool {
	tu := t.UTC()
	if curT.IsZero() {
		return id > curID
	}
	if tu.After(curT) {
		return true
	}
	return tu.Equal(curT) && id > curID
}

func f64p(v float64) *float64 { return &v }
func i64p(v int64) *int64     { return &v }

func TestAccountCostFormulaAndMasking(t *testing.T) {
	tests := []struct {
		name  string
		total int64
		stats *int64
		mult  *int64
		want  int64
	}{
		{name: "nil stats nil mult", total: 1_500_000, want: 1_500_000},
		{name: "stats overrides total", total: 1_000_000, stats: i64p(2_000_000), mult: i64p(1_500_000), want: 3_000_000},
		{name: "zero multiplier yields zero", total: 9_999_999, stats: i64p(5_000_000), mult: i64p(0), want: 0},
		{name: "fractional rounding half away from zero", total: 3, mult: i64p(500_000), want: 2},
		{name: "large value no overflow", total: 1_000_000_000_000, mult: i64p(2_500_000), want: 2_500_000_000_000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := fleetproto.AccountCostMicros(tc.total, tc.stats, tc.mult); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}

	raw := "sk-live-secret-1234567890abcdef"
	prefix, mask := fleetproto.MaskAPIKey(raw)
	if prefix == "" || mask == "" || strings.Contains(mask, "secret") || mask == raw {
		t.Fatalf("unsafe mask: prefix=%q mask=%q", prefix, mask)
	}
	for _, short := range []string{"", "abc", "123456", "123456789"} {
		_, m := fleetproto.MaskAPIKey(short)
		if short != "" && m == short {
			t.Fatalf("short key leaked plaintext: %q -> %q", short, m)
		}
	}
	if _, err := fleetproto.FloatToMicros(math.NaN()); err == nil {
		t.Fatal("expected error for NaN")
	}
	if _, err := fleetproto.FloatToMicros(math.Inf(1)); err == nil {
		t.Fatal("expected error for +Inf")
	}
}

func TestCollectIncrementalBatchCapSealAndIdleZeroWrite(t *testing.T) {
	dir := t.TempDir()
	h10 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	h11 := h10.Add(time.Hour)
	now := h10.Add(20 * time.Minute)

	db := &fakeDB{
		usage: []usageFixture{
			{
				id: 1, userID: 7, apiKeyID: 11, groupID: 3, accountID: 100, model: "gpt-5",
				inputTokens: 100, outputTokens: 50, totalCost: 1.0, actualCost: 2.0,
				accountStatsCost: f64p(1.5), accountRateMultiplier: f64p(0.8),
				createdAt: h10.Add(5 * time.Minute),
			},
			{
				id: 2, userID: 7, apiKeyID: 11, groupID: 3, accountID: 100, model: "gpt-5",
				inputTokens: 200, outputTokens: 100, totalCost: 2.0, actualCost: 3.0,
				accountStatsCost: nil, accountRateMultiplier: nil,
				createdAt: h10.Add(10 * time.Minute),
			},
			{
				id: 3, userID: 7, apiKeyID: 11, groupID: 3, accountID: 100, model: "gpt-5",
				inputTokens: 50, outputTokens: 10, totalCost: 4.0, actualCost: 5.0,
				accountStatsCost: f64p(4.0), accountRateMultiplier: f64p(0.0),
				createdAt: h10.Add(15 * time.Minute),
			},
		},
	}

	client := officialent.NewClient(officialent.Driver(db))
	svc, err := New(Config{
		OfficialDB:           client,
		DataDir:              dir,
		DeployMode:           "docker",
		BatchSize:            2,
		MaxBatchesPerCollect: 1, // Force strict single-batch cap per Collect call.
		VersionProvider:      func(context.Context) (string, error) { return "0.2.22", nil },
		Now:                  func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	// First collect reads only IDs 1 and 2 (batchSize=2, maxBatches=1).
	r1, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("first Collect failed: %v", err)
	}
	if r1.Status == nil || !r1.Status.Compatible || r1.Status.OfficialVersion != "0.2.22" {
		t.Fatalf("unexpected status: %+v", r1.Status)
	}
	if r1.Cursor == nil || r1.Cursor.UsageLogID != 2 {
		t.Fatalf("expected cursor at 2, got %+v", r1.Cursor)
	}
	if len(r1.UsageBuckets) != 1 || r1.UsageBuckets[0].Requests != 2 || r1.UsageBuckets[0].Sealed {
		t.Fatalf("unexpected first usage buckets: %+v", r1.UsageBuckets)
	}
	// Row 1 account cost: 1.5 * 0.8 = 1.2 (1_200_000)
	// Row 2 account cost: 2.0 * 1.0 = 2.0 (2_000_000)
	// Total = 3_200_000
	if got := r1.UsageBuckets[0].AccountCostMicros; got != 3_200_000 {
		t.Fatalf("expected account cost 3200000, got %d", got)
	}
	if len(r1.KeyUsageBuckets) != 1 || r1.KeyUsageBuckets[0].APIKeyID != 11 || r1.KeyUsageBuckets[0].AccountCostMicros != 3_200_000 {
		t.Fatalf("unexpected key usage buckets: %+v", r1.KeyUsageBuckets)
	}

	// Verify every usage_logs query carried a LIMIT clause.
	for _, q := range db.queries {
		if strings.Contains(q.query, `"usage_logs"`) && !strings.Contains(q.query, "LIMIT") {
			t.Fatalf("unbounded usage_logs query detected: %s", q.query)
		}
	}

	// Second collect reads ID 3 (with multiplier=0 -> account cost +0).
	r2, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("second Collect failed: %v", err)
	}
	if r2.Status != nil {
		t.Fatalf("expected nil status on subsequent collect, got %+v", r2.Status)
	}
	if r2.Cursor == nil || r2.Cursor.UsageLogID != 3 {
		t.Fatalf("expected cursor at 3, got %+v", r2.Cursor)
	}
	if len(r2.UsageBuckets) != 1 || r2.UsageBuckets[0].Requests != 3 || r2.UsageBuckets[0].AccountCostMicros != 3_200_000 {
		t.Fatalf("unexpected cumulative bucket after zero-mult row: %+v", r2.UsageBuckets)
	}

	// Idle tick: zero output and state file must NOT be rewritten.
	statePath := filepath.Join(dir, stateFileName)
	statBefore, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("stat state file: %v", err)
	}
	time.Sleep(15 * time.Millisecond)
	r3, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("idle Collect failed: %v", err)
	}
	if r3.HasChanges() || r3.Cursor != nil {
		t.Fatalf("expected empty report when idle, got %+v", r3)
	}
	statAfter, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("stat state file after idle: %v", err)
	}
	if !statAfter.ModTime().Equal(statBefore.ModTime()) {
		t.Fatalf("state file was rewritten during idle collect: before=%v after=%v", statBefore.ModTime(), statAfter.ModTime())
	}

	// Cross-hour sealing: advance clock to 11:01 -> hour 10 bucket emits Sealed=true and is evicted.
	now = h11.Add(time.Minute)
	r4, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("seal Collect failed: %v", err)
	}
	if len(r4.UsageBuckets) != 1 || !r4.UsageBuckets[0].Sealed || r4.UsageBuckets[0].Requests != 3 {
		t.Fatalf("expected sealed hour 10 bucket, got %+v", r4.UsageBuckets)
	}
	if len(svc.agg.openAccount) != 0 || len(svc.agg.openKey) != 0 {
		t.Fatalf("expected open buckets evicted after seal, got acct=%d key=%d", len(svc.agg.openAccount), len(svc.agg.openKey))
	}

	// Next tick after sealing is idle again (zero output).
	r5, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("post-seal idle Collect failed: %v", err)
	}
	if r5.HasChanges() {
		t.Fatalf("expected zero output after seal, got %+v", r5)
	}

	// Reload new Collector from persisted state file: cursor must resume at ID 3.
	reloaded, err := New(Config{
		OfficialDB:      client,
		DataDir:         dir,
		VersionProvider: func(context.Context) (string, error) { return "0.2.22", nil },
		Now:             func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("reload New failed: %v", err)
	}
	if reloaded.cursor.UsageLogID != 3 {
		t.Fatalf("expected reloaded cursor 3, got %d", reloaded.cursor.UsageLogID)
	}
}

func TestCollectCatalogRedactsAPIKeysAndExtractsProbe(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	rawSecretKey := "sk-super-secret-plaintext-key-999999"
	probeJSON, _ := json.Marshal(map[string]any{
		"upstream_billing_rate_sync_enabled": true,
		"upstream_billing_probe": map[string]any{
			"status":                 "ok",
			"received_at":            t0.Format(time.RFC3339),
			"synced_rate_multiplier": 0.75,
			"data": map[string]any{
				"resolved_rate_multiplier":  0.75,
				"effective_rate_multiplier": 0.80,
			},
		},
		"unrelated_secret": "must-not-leak",
	})

	db := &fakeDB{
		users: []userFixture{
			{id: 1, email: "owner@example.com", username: "owner", role: "admin", balance: 12.5, status: "active", updatedAt: t0},
			{id: 2, email: "dev@example.com", username: "dev", role: "user", balance: 5.0, status: "active", updatedAt: t0}, // same updated_at tie-break
		},
		keys: []keyFixture{
			{id: 10, userID: 1, key: rawSecretKey, name: "prod", groupID: i64p(5), status: "active", quota: 100, quotaUsed: 2.5, updatedAt: t0},
		},
		accts: []accountFixture{
			{id: 20, name: "upstream-a", platform: "openai", typ: "apikey", extraJSON: probeJSON, concurrency: 5, priority: 10, rateMultiplier: 0.75, status: "active", schedulable: true, updatedAt: t0},
		},
		groups: []groupFixture{
			{id: 5, name: "default", platform: "openai", status: "active", rateMultiplier: 1.2, peakRateEnabled: true, peakStart: "14:00", peakEnd: "18:00", peakRateMultiplier: 1.5, updatedAt: t0},
		},
		ags: []accountGroupFixture{
			{accountID: 20, groupID: 5, priority: 10, createdAt: t0},
		},
	}

	client := officialent.NewClient(officialent.Driver(db))
	svc, err := New(Config{
		OfficialDB:           client,
		BatchSize:            1, // Force tie-breaking across batches for identical updated_at!
		MaxBatchesPerCollect: 4,
		VersionProvider:      func(context.Context) (string, error) { return "0.2.23", nil },
		Now:                  func() time.Time { return t0 },
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	report, err := svc.Collect(context.Background())
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if report.Catalog == nil {
		t.Fatal("expected catalog delta")
	}
	if len(report.Catalog.Users) != 2 {
		t.Fatalf("expected 2 users with tie-break cursor, got %d", len(report.Catalog.Users))
	}
	if len(report.Catalog.APIKeys) != 1 {
		t.Fatalf("expected 1 api key, got %d", len(report.Catalog.APIKeys))
	}
	rawJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	if strings.Contains(string(rawJSON), rawSecretKey) || strings.Contains(string(rawJSON), "super-secret") {
		t.Fatalf("plaintext API key leaked into report JSON: %s", string(rawJSON))
	}
	if strings.Contains(string(rawJSON), "must-not-leak") {
		t.Fatalf("raw accounts.extra leaked into report JSON: %s", string(rawJSON))
	}
	if len(report.Catalog.Accounts) != 1 {
		t.Fatalf("expected 1 account, got %d", len(report.Catalog.Accounts))
	}
	acct := report.Catalog.Accounts[0]
	if acct.RateMultiplierMicros != 750_000 || !acct.UpstreamRateSyncEnabled || acct.UpstreamProbeStatus != "ok" {
		t.Fatalf("unexpected account snapshot: %+v", acct)
	}
	if acct.UpstreamRateMultiplierMicros == nil || *acct.UpstreamRateMultiplierMicros != 750_000 {
		t.Fatalf("unexpected upstream resolved rate: %+v", acct.UpstreamRateMultiplierMicros)
	}
	if len(acct.GroupIDs) != 1 || acct.GroupIDs[0] != 5 {
		t.Fatalf("expected group 5 attached to account, got %+v", acct.GroupIDs)
	}
	if len(report.Catalog.Groups) != 1 || report.Catalog.Groups[0].PeakRateMultiplierMicros != 1_500_000 {
		t.Fatalf("unexpected group snapshot: %+v", report.Catalog.Groups)
	}
}

func TestCollectRejectsUnsupportedVersionAndCorruptState(t *testing.T) {
	dir := t.TempDir()
	db := &fakeDB{
		usage: []usageFixture{{id: 1, accountID: 1, model: "m", createdAt: time.Now().UTC()}},
	}
	client := officialent.NewClient(officialent.Driver(db))

	svc, err := New(Config{
		OfficialDB:      client,
		DataDir:         dir,
		VersionProvider: func(context.Context) (string, error) { return "0.2.21", nil },
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	report, err := svc.Collect(context.Background())
	if !errors.Is(err, compat.ErrUnsupportedVersion) {
		t.Fatalf("expected ErrUnsupportedVersion, got %v", err)
	}
	if report.Status == nil || report.Status.Compatible || report.Status.RejectReason == "" {
		t.Fatalf("expected incompatible status report, got %+v", report.Status)
	}
	if len(db.queries) != 0 {
		t.Fatalf("collector must not query tables when version is unsupported, got %d queries", len(db.queries))
	}

	// Corrupt state file must fail closed on startup.
	if err := os.WriteFile(filepath.Join(dir, stateFileName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatalf("write corrupt state: %v", err)
	}
	if _, err := New(Config{OfficialDB: client, DataDir: dir}); !errors.Is(err, ErrCorruptState) {
		t.Fatalf("expected ErrCorruptState, got %v", err)
	}
}

func TestUsageAggregatorMaxOpenHoursBound(t *testing.T) {
	agg := newUsageAggregator(2)
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		agg.addRow(&officialent.UsageLog{
			ID:        int64(i + 1),
			AccountID: 1,
			Model:     "m",
			TotalCost: 1.0,
			CreatedAt: base.Add(time.Duration(i) * time.Hour),
		})
	}
	buckets, _ := agg.flush(base)
	if len(buckets) != 4 {
		t.Fatalf("expected 4 emitted buckets, got %d", len(buckets))
	}
	if got := agg.openHourCount(); got != 2 {
		t.Fatalf("expected openHourCount bounded at 2, got %d", got)
	}
}
