package ingest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
)

type memFleetStore struct {
	users         map[key2]fleetstore.SiteUserRecord
	keys          map[key2]fleetstore.SiteAPIKeyRecord
	accounts      map[key2]fleetstore.SiteAccountRecord
	groups        map[key2]fleetstore.SiteGroupRecord
	accountGroups map[key3]fleetstore.SiteAccountGroupRecord
	purposes      map[fleetstore.KeyRef]fleetstore.KeyPurposeRecord
	suppliers     map[string]fleetstore.SupplierRecord
	usageHours    map[hourKey]fleetstore.UsageHourRecord
	usageKeyHours map[keyHourKey]fleetstore.UsageKeyHourRecord
	usageDays     map[dayKey]fleetstore.UsageDayRecord

	writes       int
	rollupCalls  int
	rollupDays   []string
	supplierPuts int
}

type key2 struct{ siteID, id int64 }
type key3 struct{ siteID, a, b int64 }
type hourKey struct {
	siteID, hour, groupID, accountID int64
	model                            string
}
type keyHourKey struct {
	siteID, hour, keyID int64
	model               string
}
type dayKey struct {
	siteID int64
	day    string
	dim    string
	refID  int64
	model  string
}

func newMemFleetStore() *memFleetStore {
	return &memFleetStore{
		users:         make(map[key2]fleetstore.SiteUserRecord),
		keys:          make(map[key2]fleetstore.SiteAPIKeyRecord),
		accounts:      make(map[key2]fleetstore.SiteAccountRecord),
		groups:        make(map[key2]fleetstore.SiteGroupRecord),
		accountGroups: make(map[key3]fleetstore.SiteAccountGroupRecord),
		purposes:      make(map[fleetstore.KeyRef]fleetstore.KeyPurposeRecord),
		suppliers:     make(map[string]fleetstore.SupplierRecord),
		usageHours:    make(map[hourKey]fleetstore.UsageHourRecord),
		usageKeyHours: make(map[keyHourKey]fleetstore.UsageKeyHourRecord),
		usageDays:     make(map[dayKey]fleetstore.UsageDayRecord),
	}
}

func (m *memFleetStore) resetCounters() {
	m.writes = 0
	m.rollupCalls = 0
	m.rollupDays = nil
	m.supplierPuts = 0
}

func (m *memFleetStore) UpsertSiteUsers(_ context.Context, siteID int64, items []fleetstore.SiteUserRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := key2{siteID, it.UserID}
		cur, ok := m.users[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.users[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		cmp := cur
		cmp.UpdatedAt = it.UpdatedAt
		if reflect.DeepEqual(cmp, it) {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.users[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) UpsertSiteAPIKeys(_ context.Context, siteID int64, items []fleetstore.SiteAPIKeyRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := key2{siteID, it.KeyID}
		cur, ok := m.keys[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.keys[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		cmp := cur
		cmp.UpdatedAt = it.UpdatedAt
		if reflect.DeepEqual(cmp, it) {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.keys[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) UpsertSiteAccounts(_ context.Context, siteID int64, items []fleetstore.SiteAccountRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := key2{siteID, it.AccountID}
		cur, ok := m.accounts[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.accounts[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		cmp := cur
		cmp.UpdatedAt = it.UpdatedAt
		if reflect.DeepEqual(cmp, it) {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.accounts[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) UpsertSiteGroups(_ context.Context, siteID int64, items []fleetstore.SiteGroupRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := key2{siteID, it.GroupID}
		cur, ok := m.groups[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.groups[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		cmp := cur
		cmp.UpdatedAt = it.UpdatedAt
		if reflect.DeepEqual(cmp, it) {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.groups[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) UpsertSiteAccountGroups(_ context.Context, siteID int64, items []fleetstore.SiteAccountGroupRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := key3{siteID, it.AccountID, it.GroupID}
		cur, ok := m.accountGroups[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.accountGroups[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		if cur.Priority == it.Priority {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.accountGroups[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) UpsertKeyPurpose(_ context.Context, item fleetstore.KeyPurposeRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	k := fleetstore.KeyRef{SiteID: item.SiteID, KeyID: item.KeyID}
	item.UpdatedAt = nowUnix
	m.purposes[k] = item
	m.writes++
	return fleetstore.UpsertResult{Inserted: 1}, nil
}

func (m *memFleetStore) ListKeyPurposes(_ context.Context, _ []int64) (map[fleetstore.KeyRef]string, error) {
	out := make(map[fleetstore.KeyRef]string, len(m.purposes))
	for k, v := range m.purposes {
		out[k] = v.Purpose
	}
	return out, nil
}

func (m *memFleetStore) UpsertSupplier(_ context.Context, item fleetstore.SupplierRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	h, err := fleetstore.NormalizeHost(item.Host)
	if err != nil {
		return fleetstore.UpsertResult{}, err
	}
	item.Host = h
	item.UpdatedAt = nowUnix
	m.suppliers[h] = item
	m.writes++
	m.supplierPuts++
	return fleetstore.UpsertResult{Inserted: 1}, nil
}

func (m *memFleetStore) GetSupplier(_ context.Context, host string) (*fleetstore.SupplierRecord, error) {
	h, err := fleetstore.NormalizeHost(host)
	if err != nil {
		return nil, err
	}
	s, ok := m.suppliers[h]
	if !ok {
		return nil, fleetstore.ErrNotFound
	}
	cp := s
	return &cp, nil
}

func (m *memFleetStore) UpsertUsageHours(_ context.Context, siteID int64, items []fleetstore.UsageHourRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := hourKey{siteID, it.Hour, it.GroupID, it.AccountID, it.Model}
		cur, ok := m.usageHours[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.usageHours[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		cmp := cur
		cmp.UpdatedAt = it.UpdatedAt
		if reflect.DeepEqual(cmp, it) {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.usageHours[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) UpsertUsageKeyHours(_ context.Context, siteID int64, items []fleetstore.UsageKeyHourRecord, nowUnix int64) (fleetstore.UpsertResult, error) {
	var res fleetstore.UpsertResult
	for _, it := range items {
		it.SiteID = siteID
		k := keyHourKey{siteID, it.Hour, it.KeyID, it.Model}
		cur, ok := m.usageKeyHours[k]
		if !ok {
			it.UpdatedAt = nowUnix
			m.usageKeyHours[k] = it
			res.Inserted++
			m.writes++
			continue
		}
		cmp := cur
		cmp.UpdatedAt = it.UpdatedAt
		if reflect.DeepEqual(cmp, it) {
			res.Unchanged++
			continue
		}
		it.UpdatedAt = nowUnix
		m.usageKeyHours[k] = it
		res.Updated++
		m.writes++
	}
	return res, nil
}

func (m *memFleetStore) RollupDayFromHours(_ context.Context, siteID int64, day string, loc *time.Location, nowUnix int64) (fleetstore.UpsertResult, error) {
	m.rollupCalls++
	m.rollupDays = append(m.rollupDays, day)
	start, end, err := fleetstore.DayUTCHourRange(day, loc)
	if err != nil {
		return fleetstore.UpsertResult{}, err
	}
	var accRows []fleetstore.UsageHourRecord
	for _, r := range m.usageHours {
		if r.SiteID == siteID && r.Hour >= start && r.Hour < end {
			accRows = append(accRows, r)
		}
	}
	var keyRows []fleetstore.UsageKeyHourRecord
	for _, r := range m.usageKeyHours {
		if r.SiteID == siteID && r.Hour >= start && r.Hour < end {
			keyRows = append(keyRows, r)
		}
	}
	desired := fleetstore.RollupDayRecords(siteID, day, accRows, keyRows, nowUnix)
	var res fleetstore.UpsertResult
	for _, it := range desired {
		k := dayKey{siteID, day, it.Dimension, it.RefID, it.Model}
		if _, ok := m.usageDays[k]; !ok {
			m.usageDays[k] = it
			res.Inserted++
			m.writes++
		} else {
			m.usageDays[k] = it
			res.Updated++
			m.writes++
		}
	}
	return res, nil
}

func (m *memFleetStore) PurgeExpiredHours(context.Context, int64, int, int, int) (fleetstore.PurgeResult, error) {
	return fleetstore.PurgeResult{}, nil
}

func (m *memFleetStore) AggregateProfitByHour(context.Context, fleetstore.HourRangeQuery) (fleetstore.ProfitSummary, error) {
	return fleetstore.ProfitSummary{}, nil
}

func (m *memFleetStore) AggregateProfitByDay(context.Context, fleetstore.DayRangeQuery) (fleetstore.ProfitSummary, error) {
	return fleetstore.ProfitSummary{}, nil
}

type memSiteStore struct {
	state  map[int64]SiteState
	hosts  map[key2]string
	writes int
}

func newMemSiteStore() *memSiteStore {
	return &memSiteStore{
		state: make(map[int64]SiteState),
		hosts: make(map[key2]string),
	}
}

func (s *memSiteStore) GetSiteState(_ context.Context, siteID int64) (*SiteState, error) {
	st, ok := s.state[siteID]
	if !ok {
		return nil, fleetstore.ErrNotFound
	}
	cp := st
	return &cp, nil
}

func (s *memSiteStore) UpdateSiteState(_ context.Context, state SiteState) error {
	s.state[state.ID] = state
	s.writes++
	return nil
}

func (s *memSiteStore) GetAccountUpstreamHosts(_ context.Context, siteID int64, accountIDs []int64) (map[int64]string, error) {
	out := make(map[int64]string)
	for _, id := range accountIDs {
		if h, ok := s.hosts[key2{siteID, id}]; ok {
			out[id] = h
		}
	}
	return out, nil
}

func TestHandleReportIdempotentAndSupplierAutoRegister(t *testing.T) {
	ctx := context.Background()
	fleet := newMemFleetStore()
	sites := newMemSiteStore()
	sites.state[1] = SiteState{ID: 1, HealthStatus: "unknown"}
	sites.hosts[key2{1, 10}] = "API.ANTHROPIC.COM"
	sites.hosts[key2{1, 11}] = "relay.example.com"
	sites.hosts[key2{1, 12}] = "custom.relay.test"

	fee := int64(200_000_000)
	fleet.suppliers["custom.relay.test"] = fleetstore.SupplierRecord{
		Host:             "custom.relay.test",
		DisplayName:      "自定义中转",
		Kind:             fleetstore.SupplierKindRelay,
		MonthlyFeeMicros: &fee,
		Note:             "operator note",
	}

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	ing := New(fleet, sites, WithLocation(loc), WithNow(func() time.Time { return now }))

	upRate := int64(1_200_000)
	deletedAt := now.Add(-time.Hour)
	report := fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   now,
		Status: &fleetproto.SiteStatus{
			OfficialVersion: "0.2.24",
			DeployMode:      "docker",
			Health:          "healthy",
			ObservedAt:      now,
		},
		Catalog: &fleetproto.CatalogDelta{
			Users: []fleetproto.UserSnapshot{
				{ID: 1, Email: "alice@example.com", Username: "alice", Role: "user", Status: "active", BalanceMicros: 5_000_000, Concurrency: 3, UpdatedAt: now},
				{ID: 2, Email: "gone@example.com", Status: "disabled", UpdatedAt: now, DeletedAt: &deletedAt},
			},
			APIKeys: []fleetproto.APIKeySnapshot{
				{ID: 100, UserID: 1, Name: "main", Prefix: "sk-12345", Mask: "sk-12345...abcd", Status: "active", QuotaMicros: 10_000_000, QuotaUsedMicros: 2_000_000, UpdatedAt: now},
			},
			Accounts: []fleetproto.AccountSnapshot{
				{ID: 10, Name: "Claude OAuth", Platform: "anthropic", Type: "oauth", Status: "active", Schedulable: true, Priority: 1, Concurrency: 5, RateMultiplierMicros: 1_000_000, UpdatedAt: now},
				{ID: 11, Name: "Relay OpenAI", Platform: "openai", Type: "apikey", Status: "active", Schedulable: true, Priority: 2, Concurrency: 10, RateMultiplierMicros: 1_500_000, UpstreamRateMultiplierMicros: &upRate, UpdatedAt: now},
				{ID: 12, Name: "Existing Relay", Platform: "openai", Type: "apikey", Status: "active", Schedulable: true, Priority: 3, Concurrency: 10, RateMultiplierMicros: 1_000_000, UpdatedAt: now},
			},
			Groups: []fleetproto.GroupSnapshot{
				{ID: 7, Name: "Claude-Pro", Platform: "anthropic", Status: "active", IsExclusive: true, RateMultiplierMicros: 1_200_000, UpdatedAt: now},
			},
			AccountGroups: []fleetproto.AccountGroupSnapshot{
				{AccountID: 10, GroupID: 7, Priority: 1},
			},
		},
		UsageBuckets: []fleetproto.UsageAccountHourBucket{
			{
				// 2026-12-19 20:00 UTC == 2026-12-20 04:00 Asia/Shanghai
				HourStart:         time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC),
				GroupID:           7,
				AccountID:         10,
				Model:             "claude-sonnet-4",
				Requests:          5,
				InputTokens:       1000,
				OutputTokens:      500,
				TotalCostMicros:   200_000,
				ActualCostMicros:  240_000,
				AccountCostMicros: 150_000,
			},
		},
		KeyUsageBuckets: []fleetproto.UsageKeyHourBucket{
			{
				HourStart:         time.Date(2026, 12, 19, 20, 0, 0, 0, time.UTC),
				APIKeyID:          100,
				Model:             "claude-sonnet-4",
				Requests:          5,
				TotalCostMicros:   200_000,
				ActualCostMicros:  240_000,
				AccountCostMicros: 150_000,
			},
		},
	}

	if err := ing.HandleReport(ctx, 1, report); err != nil {
		t.Fatalf("first HandleReport failed: %v", err)
	}
	if sites.writes != 1 || sites.state[1].Sub2APIVersion != "0.2.24" || sites.state[1].DeployMode != "docker" {
		t.Fatalf("unexpected site state=%+v writes=%d", sites.state[1], sites.writes)
	}
	if !fleet.users[key2{1, 2}].Deleted {
		t.Fatalf("expected deleted user flag set")
	}
	if !fleet.accounts[key2{1, 10}].Official || fleet.accounts[key2{1, 11}].Official {
		t.Fatalf("unexpected official classification: a10=%v a11=%v", fleet.accounts[key2{1, 10}].Official, fleet.accounts[key2{1, 11}].Official)
	}
	if got := fleet.accounts[key2{1, 10}].UpstreamHost; got == nil || *got != "api.anthropic.com" {
		t.Fatalf("expected preserved normalized host api.anthropic.com, got %v", got)
	}
	if sup := fleet.suppliers["api.anthropic.com"]; sup.Kind != fleetstore.SupplierKindOfficial {
		t.Fatalf("expected api.anthropic.com registered as official, got %+v", sup)
	}
	if sup := fleet.suppliers["relay.example.com"]; sup.Kind != fleetstore.SupplierKindRelay {
		t.Fatalf("expected relay.example.com registered as relay, got %+v", sup)
	}
	if sup := fleet.suppliers["custom.relay.test"]; sup.DisplayName != "自定义中转" || sup.Note != "operator note" {
		t.Fatalf("operator-edited supplier must not be overwritten, got %+v", sup)
	}
	if fleet.rollupCalls != 1 || len(fleet.rollupDays) != 1 || fleet.rollupDays[0] != "2026-12-20" {
		t.Fatalf("expected local Asia/Shanghai rollup day 2026-12-20, got calls=%d days=%v", fleet.rollupCalls, fleet.rollupDays)
	}

	// Second identical report must perform zero writes and zero rollups.
	fleet.resetCounters()
	sites.writes = 0
	if err := ing.HandleReport(ctx, 1, report); err != nil {
		t.Fatalf("second HandleReport failed: %v", err)
	}
	if sites.writes != 0 || fleet.writes != 0 || fleet.rollupCalls != 0 || fleet.supplierPuts != 0 {
		t.Fatalf("expected zero writes on identical report, got siteWrites=%d fleetWrites=%d rollups=%d supplierPuts=%d",
			sites.writes, fleet.writes, fleet.rollupCalls, fleet.supplierPuts)
	}
}

func TestHandleReportValidationAndEmptyReport(t *testing.T) {
	ctx := context.Background()
	fleet := newMemFleetStore()
	sites := newMemSiteStore()
	ing := New(fleet, sites)

	if err := ing.HandleReport(ctx, 0, fleetproto.Report{}); !errors.Is(err, fleetstore.ErrInvalidInput) {
		t.Fatalf("expected invalid site_id error, got %v", err)
	}
	if err := ing.HandleReport(ctx, 1, fleetproto.Report{SchemaVersion: 99}); !errors.Is(err, fleetstore.ErrInvalidInput) {
		t.Fatalf("expected unsupported schema error, got %v", err)
	}
	if err := ing.HandleReport(ctx, 1, fleetproto.Report{SchemaVersion: 1}); err != nil {
		t.Fatalf("expected empty report nil error, got %v", err)
	}
	if fleet.writes != 0 || sites.writes != 0 || fleet.rollupCalls != 0 {
		t.Fatalf("empty report must perform zero writes")
	}
}

func TestIsOfficialAccount(t *testing.T) {
	cases := []struct {
		platform, accType string
		want              bool
	}{
		{"anthropic", "oauth", true},
		{"OpenAI", "setup-token", true},
		{"anthropic", "apikey", false},
		{"custom-relay", "oauth", false},
		{"", "oauth", true},
		{"openai", "", false},
	}
	for _, tc := range cases {
		if got := IsOfficialAccount(tc.platform, tc.accType); got != tc.want {
			t.Errorf("IsOfficialAccount(%q, %q) = %v, want %v", tc.platform, tc.accType, got, tc.want)
		}
	}
}
