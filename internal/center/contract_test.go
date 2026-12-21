package center_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sub2api-panel/internal/center/fleetapi"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/jobs"
	"sub2api-panel/internal/center/upgrade"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/auth"
	"sub2api-panel/internal/server/core"
)

func i64(v int64) *int64   { return &v }
func str(v string) *string { return &v }

type contractFleetRepo struct {
	sites         []fleetapi.SiteRow
	devices       []fleetapi.GateDeviceRow
	commands      map[string]fleetapi.CommandRow
	accounts      []fleetstore.SiteAccountRecord
	groups        []fleetstore.SiteGroupRecord
	accountGroups []fleetstore.SiteAccountGroupRecord
	users         []fleetstore.SiteUserRecord
	apiKeys       []fleetstore.SiteAPIKeyRecord
	purposes      []fleetstore.KeyPurposeRecord
	suppliers     []fleetstore.SupplierRecord
	usageDays     []fleetstore.UsageDayRecord
	usageHours    []fleetstore.UsageHourRecord
}

func (f *contractFleetRepo) ListSites(context.Context) ([]fleetapi.SiteRow, error) {
	return f.sites, nil
}
func (f *contractFleetRepo) GetSite(_ context.Context, id int64) (*fleetapi.SiteRow, error) {
	for _, s := range f.sites {
		if s.ID == id {
			cp := s
			return &cp, nil
		}
	}
	return nil, fleetapi.ErrNotFound
}
func (f *contractFleetRepo) GetSiteByKey(_ context.Context, key string) (*fleetapi.SiteRow, error) {
	for _, s := range f.sites {
		if s.SiteKey == key {
			cp := s
			return &cp, nil
		}
	}
	return nil, fleetapi.ErrNotFound
}
func (f *contractFleetRepo) UpdateSiteMeta(_ context.Context, id int64, patch fleetapi.SiteMetaPatch, nowUnix int64) (*fleetapi.SiteRow, error) {
	for i := range f.sites {
		if f.sites[i].ID == id {
			if patch.Name != nil {
				f.sites[i].Name = *patch.Name
			}
			f.sites[i].UpdatedAt = nowUnix
			cp := f.sites[i]
			return &cp, nil
		}
	}
	return nil, fleetapi.ErrNotFound
}
func (f *contractFleetRepo) ListGateDevices(context.Context, []string) ([]fleetapi.GateDeviceRow, error) {
	return f.devices, nil
}
func (f *contractFleetRepo) GetCommand(_ context.Context, id string) (*fleetapi.CommandRow, error) {
	c, ok := f.commands[id]
	if !ok {
		return nil, fleetapi.ErrNotFound
	}
	return &c, nil
}
func (f *contractFleetRepo) ListAccounts(context.Context, []int64) ([]fleetstore.SiteAccountRecord, error) {
	var out []fleetstore.SiteAccountRecord
	for _, a := range f.accounts {
		if a.Status != "deleted" {
			out = append(out, a)
		}
	}
	return out, nil
}
func (f *contractFleetRepo) ListAccountsIncludingDeleted(context.Context, []int64) ([]fleetstore.SiteAccountRecord, error) {
	return f.accounts, nil
}
func (f *contractFleetRepo) GetAccount(_ context.Context, siteID, accountID int64) (*fleetstore.SiteAccountRecord, error) {
	for _, a := range f.accounts {
		if a.SiteID == siteID && a.AccountID == accountID {
			cp := a
			return &cp, nil
		}
	}
	return nil, fleetapi.ErrNotFound
}
func (f *contractFleetRepo) ListGroups(_ context.Context, _ []int64) ([]fleetstore.SiteGroupRecord, error) {
	var out []fleetstore.SiteGroupRecord
	for _, g := range f.groups {
		if g.Status != "deleted" {
			out = append(out, g)
		}
	}
	return out, nil
}
func (f *contractFleetRepo) ListAccountGroups(context.Context, []int64) ([]fleetstore.SiteAccountGroupRecord, error) {
	return f.accountGroups, nil
}
func (f *contractFleetRepo) ListUsers(context.Context, []int64) ([]fleetstore.SiteUserRecord, error) {
	var out []fleetstore.SiteUserRecord
	for _, u := range f.users {
		if !u.Deleted {
			out = append(out, u)
		}
	}
	return out, nil
}
func (f *contractFleetRepo) ListUsersIncludingDeleted(context.Context, []int64) ([]fleetstore.SiteUserRecord, error) {
	return f.users, nil
}
func (f *contractFleetRepo) ListAPIKeys(_ context.Context, _ []int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	var out []fleetstore.SiteAPIKeyRecord
	for _, k := range f.apiKeys {
		if k.Status != "deleted" {
			out = append(out, k)
		}
	}
	return out, nil
}
func (f *contractFleetRepo) ListAPIKeysIncludingDeleted(context.Context, []int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	return f.apiKeys, nil
}
func (f *contractFleetRepo) ListUserAPIKeys(_ context.Context, siteID, userID int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	var out []fleetstore.SiteAPIKeyRecord
	for _, k := range f.apiKeys {
		if k.SiteID == siteID && k.UserID == userID && k.Status != "deleted" {
			out = append(out, k)
		}
	}
	return out, nil
}
func (f *contractFleetRepo) ListKeyPurposeRecords(context.Context, []int64) ([]fleetstore.KeyPurposeRecord, error) {
	return f.purposes, nil
}
func (f *contractFleetRepo) UpsertKeyPurpose(_ context.Context, rec fleetstore.KeyPurposeRecord, nowUnix int64) error {
	rec.UpdatedAt = nowUnix
	f.purposes = append(f.purposes, rec)
	return nil
}
func (f *contractFleetRepo) ListSuppliers(context.Context) ([]fleetstore.SupplierRecord, error) {
	return f.suppliers, nil
}
func (f *contractFleetRepo) ListUsageDays(_ context.Context, _ []int64, startDay, endDay, dim string) ([]fleetstore.UsageDayRecord, error) {
	var out []fleetstore.UsageDayRecord
	for _, d := range f.usageDays {
		if d.Dimension == dim && d.Day >= startDay && d.Day <= endDay {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *contractFleetRepo) ListUsageHours(context.Context, []int64, int64, int64) ([]fleetstore.UsageHourRecord, error) {
	return f.usageHours, nil
}
func (f *contractFleetRepo) ListUsageKeyHours(context.Context, []int64, int64, int64) ([]fleetstore.UsageKeyHourRecord, error) {
	return nil, nil
}

type contractJobsStore struct {
	sites     []jobs.SiteTarget
	templates []jobs.TemplateRecord
	drifts    []jobs.DriftRecord
	jobs      map[string]jobs.JobRecord
	items     map[string][]jobs.JobItemRecord
}

func (s *contractJobsStore) ListTemplates(context.Context) ([]jobs.TemplateRecord, error) {
	return s.templates, nil
}
func (s *contractJobsStore) GetTemplate(_ context.Context, id int64) (*jobs.TemplateRecord, error) {
	for _, t := range s.templates {
		if t.ID == id {
			cp := t
			return &cp, nil
		}
	}
	return nil, jobs.ErrNotFound
}
func (s *contractJobsStore) CreateTemplate(_ context.Context, rec jobs.TemplateRecord) (*jobs.TemplateRecord, error) {
	rec.ID = int64(len(s.templates) + 1)
	s.templates = append(s.templates, rec)
	cp := rec
	return &cp, nil
}
func (s *contractJobsStore) UpdateTemplateCAS(context.Context, int64, int, string, string, map[string]any, int64) (*jobs.TemplateRecord, error) {
	return nil, jobs.ErrConflict
}
func (s *contractJobsStore) ListBindings(context.Context) ([]jobs.BindingRecord, error) {
	return nil, nil
}
func (s *contractJobsStore) GetBinding(context.Context, string) (*jobs.BindingRecord, error) {
	return nil, jobs.ErrNotFound
}
func (s *contractJobsStore) UpsertBinding(context.Context, jobs.BindingRecord) error { return nil }
func (s *contractJobsStore) ListDrifts(context.Context, []int64, bool) ([]jobs.DriftRecord, error) {
	return s.drifts, nil
}
func (s *contractJobsStore) UpsertDrift(context.Context, jobs.DriftRecord) (bool, error) {
	return false, nil
}
func (s *contractJobsStore) ResolveDrift(context.Context, int64, string, int64) (bool, error) {
	return false, nil
}
func (s *contractJobsStore) CreateJobWithItems(_ context.Context, job jobs.JobRecord, items []jobs.JobItemRecord) error {
	s.jobs[job.JobID] = job
	s.items[job.JobID] = items
	return nil
}
func (s *contractJobsStore) GetJob(_ context.Context, jobID string) (*jobs.JobRecord, error) {
	j, ok := s.jobs[jobID]
	if !ok {
		return nil, jobs.ErrNotFound
	}
	return &j, nil
}
func (s *contractJobsStore) ListJobs(context.Context, int) ([]jobs.JobRecord, error) {
	out := make([]jobs.JobRecord, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j)
	}
	return out, nil
}
func (s *contractJobsStore) UpdateJob(_ context.Context, job jobs.JobRecord) error {
	s.jobs[job.JobID] = job
	return nil
}
func (s *contractJobsStore) ListJobItems(_ context.Context, jobID string) ([]jobs.JobItemRecord, error) {
	return s.items[jobID], nil
}
func (s *contractJobsStore) GetJobItem(_ context.Context, jobID string, siteID int64) (*jobs.JobItemRecord, error) {
	for _, it := range s.items[jobID] {
		if it.SiteID == siteID {
			cp := it
			return &cp, nil
		}
	}
	return nil, jobs.ErrNotFound
}
func (s *contractJobsStore) ListItemsByStatus(context.Context, []string, int) ([]jobs.JobItemRecord, error) {
	return nil, nil
}
func (s *contractJobsStore) ListWaitingGateItemsBySite(context.Context, string, int) ([]jobs.JobItemRecord, error) {
	return nil, nil
}
func (s *contractJobsStore) UpdateJobItem(context.Context, jobs.JobItemRecord) error { return nil }
func (s *contractJobsStore) GetSitesByIDs(_ context.Context, ids []int64) ([]jobs.SiteTarget, error) {
	var out []jobs.SiteTarget
	for _, id := range ids {
		for _, t := range s.sites {
			if t.SiteID == id {
				out = append(out, t)
			}
		}
	}
	return out, nil
}
func (s *contractJobsStore) GetSitesByKeys(_ context.Context, keys []string) ([]jobs.SiteTarget, error) {
	var out []jobs.SiteTarget
	for _, k := range keys {
		for _, t := range s.sites {
			if t.SiteKey == k {
				out = append(out, t)
			}
		}
	}
	return out, nil
}
func (s *contractJobsStore) UpdateSiteDriftCount(context.Context, string, int, int64) error {
	return nil
}

type contractUpgradeStore struct {
	sites []upgrade.SiteSnapshot
	plans map[string]upgrade.PlanRecord
	waves map[string][]upgrade.WaveRecord
}

func (s *contractUpgradeStore) CreatePlanWithWaves(_ context.Context, plan upgrade.PlanRecord, waves []upgrade.WaveRecord) error {
	s.plans[plan.PlanID] = plan
	s.waves[plan.PlanID] = waves
	return nil
}
func (s *contractUpgradeStore) GetPlan(_ context.Context, id string) (*upgrade.PlanRecord, error) {
	p, ok := s.plans[id]
	if !ok {
		return nil, upgrade.ErrNotFound
	}
	return &p, nil
}
func (s *contractUpgradeStore) ListPlans(context.Context, int) ([]upgrade.PlanRecord, error) {
	out := make([]upgrade.PlanRecord, 0, len(s.plans))
	for _, p := range s.plans {
		out = append(out, p)
	}
	return out, nil
}
func (s *contractUpgradeStore) ListRunningPlans(context.Context, int) ([]upgrade.PlanRecord, error) {
	return nil, nil
}
func (s *contractUpgradeStore) UpdatePlan(_ context.Context, plan upgrade.PlanRecord) error {
	s.plans[plan.PlanID] = plan
	return nil
}
func (s *contractUpgradeStore) ListWaves(_ context.Context, planID string) ([]upgrade.WaveRecord, error) {
	return s.waves[planID], nil
}
func (s *contractUpgradeStore) GetWave(context.Context, string, int) (*upgrade.WaveRecord, error) {
	return nil, upgrade.ErrNotFound
}
func (s *contractUpgradeStore) UpdateWave(context.Context, upgrade.WaveRecord) error { return nil }
func (s *contractUpgradeStore) ListSitesByIDs(_ context.Context, ids []int64) ([]upgrade.SiteSnapshot, error) {
	var out []upgrade.SiteSnapshot
	for _, id := range ids {
		for _, sn := range s.sites {
			if sn.SiteID == id {
				out = append(out, sn)
			}
		}
	}
	return out, nil
}
func (s *contractUpgradeStore) ListSitesByKeys(_ context.Context, keys []string) ([]upgrade.SiteSnapshot, error) {
	var out []upgrade.SiteSnapshot
	for _, k := range keys {
		for _, sn := range s.sites {
			if sn.SiteKey == k {
				out = append(out, sn)
			}
		}
	}
	return out, nil
}
func (s *contractUpgradeStore) ListAllSiteVersions(context.Context) ([]string, error) {
	return []string{"0.2.23", "0.2.25"}, nil
}

type contractPresenceMap struct {
	data map[string]fleetapi.GatePresence
}

func (p *contractPresenceMap) Presence(_ context.Context, deviceIDs []string) map[string]fleetapi.GatePresence {
	out := make(map[string]fleetapi.GatePresence, len(deviceIDs))
	for _, id := range deviceIDs {
		if v, ok := p.data[id]; ok {
			out[id] = v
		}
	}
	return out
}

type contractReleases struct{}

func (contractReleases) List(context.Context, string, int) ([]ghrelease.Release, error) {
	return []ghrelease.Release{{
		Tag:       "v0.2.25",
		Published: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
		Assets: []ghrelease.Asset{{
			Name:   "sub2api-linux-amd64.tar.gz",
			URL:    "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.25/app.tar.gz",
			Digest: "sha256:" + strings.Repeat("a", 64),
		}},
	}}, nil
}
func (contractReleases) Tag(context.Context, string, string) (ghrelease.Release, error) {
	return ghrelease.Release{
		Tag:       "v0.2.25",
		Published: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
		Assets: []ghrelease.Asset{{
			Name:   "sub2api-linux-amd64.tar.gz",
			URL:    "https://github.com/Wei-Shaw/sub2api/releases/download/v0.2.25/app.tar.gz",
			Digest: "sha256:" + strings.Repeat("a", 64),
		}},
	}, nil
}
func (contractReleases) URLs(raw string) ([]string, error) { return []string{raw}, nil }

type contractFailingReleases struct{}

func (contractFailingReleases) List(context.Context, string, int) ([]ghrelease.Release, error) {
	return nil, errors.New("upstream unreachable")
}
func (contractFailingReleases) Tag(context.Context, string, string) (ghrelease.Release, error) {
	return ghrelease.Release{}, errors.New("upstream unreachable")
}
func (contractFailingReleases) URLs(raw string) ([]string, error) { return []string{raw}, nil }

type noopDispatcher struct{}

func (noopDispatcher) EnqueueCommand(_ context.Context, dev, opID string, kind fleetproto.CommandKind, _ any, _ time.Duration) (*gatehub.CommandRecord, bool, error) {
	return &gatehub.CommandRecord{CommandID: "cmd_" + opID, DeviceID: dev, Kind: kind, Status: fleetproto.CommandStatusPending}, true, nil
}
func (noopDispatcher) GetCommand(context.Context, string) (*gatehub.CommandRecord, error) {
	return nil, errors.New("not found")
}

func TestFleetContractFixtures(t *testing.T) {
	now := time.Date(2026, 12, 20, 4, 0, 0, 0, time.UTC)
	today := "2026-12-20"
	owner := platform.OperatorPrincipal{
		ID:       1,
		Email:    "owner@panel.test",
		RoleCode: platform.RoleOwner,
		Status:   platform.OperatorStatusActive,
	}

	fleetRepo := &contractFleetRepo{
		sites: []fleetapi.SiteRow{
			{ID: 1, SiteKey: "site-alpha", Name: "Alpha", Domain: "alpha.example.com", Region: "sg", Tags: []string{"prod"}, DeployMode: "docker", Sub2APIVersion: "0.2.23", HealthStatus: "healthy", ConfigDriftCount: 1, LastHealthAt: now.Unix(), GatewayErrorRatePPM: 12000},
			{ID: 2, SiteKey: "site-beta", Name: "Beta", Domain: "beta.example.com", Region: "us", Tags: []string{"staging"}, DeployMode: "systemd", Sub2APIVersion: "0.2.25", HealthStatus: "healthy", LastHealthAt: now.Unix()},
		},
		devices: []fleetapi.GateDeviceRow{
			{DeviceID: "dev-1", SiteKey: "site-alpha", Status: "active", Version: "1.0.0", LastSeenAt: now.Add(-10 * time.Second).Unix()},
			{DeviceID: "dev-2", SiteKey: "site-beta", Status: "active", Version: "1.0.0", LastSeenAt: now.Add(-10 * time.Second).Unix()},
		},
		commands: map[string]fleetapi.CommandRow{
			"cmd_12345678": {CommandID: "cmd_12345678", DeviceID: "dev-1", SiteKey: "site-alpha", Kind: "account.action", Status: "succeeded", Result: json.RawMessage(`{"ok":true}`), UpdatedAt: now.Unix()},
		},
		accounts: []fleetstore.SiteAccountRecord{
			{SiteID: 1, AccountID: 10, Name: "Relay-A", Platform: "openai", AccountType: "apikey", Official: false, Status: "active", Schedulable: true, Priority: 1, Concurrency: 5, RateMicros: 1_500_000, UpstreamRateMicros: i64(1_000_000), UpstreamHost: str("relay.example.com")},
			{SiteID: 2, AccountID: 20, Name: "Official-B", Platform: "anthropic", AccountType: "oauth", Official: true, Status: "active", Schedulable: true, Priority: 2, Concurrency: 3, RateMicros: 1_000_000, UpstreamHost: str("api.anthropic.com")},
		},
		groups: []fleetstore.SiteGroupRecord{
			{SiteID: 1, GroupID: 100, Name: "GPT-Main", Platform: "openai", RateMicros: 1_200_000, Status: "active"},
		},
		accountGroups: []fleetstore.SiteAccountGroupRecord{
			{SiteID: 1, AccountID: 10, GroupID: 100, Priority: 1},
		},
		users: []fleetstore.SiteUserRecord{
			{SiteID: 1, UserID: 101, Email: "alice@example.com", BalanceMicros: 1_000_000, Status: "active", SiteUpdatedAt: now.Unix()},
			{SiteID: 2, UserID: 202, Email: "alice@example.com", BalanceMicros: 500_000, Status: "active", SiteUpdatedAt: now.Unix()},
		},
		apiKeys: []fleetstore.SiteAPIKeyRecord{
			{SiteID: 1, KeyID: 1, UserID: 101, Name: "Alice-Main", Prefix: "sk-al", Mask: "sk-al••••1111", Status: "active", UpdatedAt: now.Unix()},
			{SiteID: 1, KeyID: 2, UserID: 101, Name: "Alice-Reseller", Prefix: "sk-al", Mask: "sk-al••••2222", Status: "active", UpdatedAt: now.Unix()},
			{SiteID: 2, KeyID: 3, UserID: 202, Name: "Alice-Beta", Prefix: "sk-be", Mask: "sk-be••••3333", Status: "active", UpdatedAt: now.Unix()},
		},
		purposes: []fleetstore.KeyPurposeRecord{
			{SiteID: 1, KeyID: 2, Purpose: "downstream", DownstreamName: "PartnerX"},
		},
		suppliers: []fleetstore.SupplierRecord{
			{Host: "relay.example.com", DisplayName: "Relay Example", Kind: "relay"},
			{Host: "api.anthropic.com", DisplayName: "Anthropic", Kind: "official", MonthlyFeeMicros: i64(200_000_000)},
		},
		usageDays: []fleetstore.UsageDayRecord{
			{SiteID: 1, Day: today, Dimension: "key", RefID: 1, ActualMicros: 5_000_000, AccountCostMicros: 2_000_000, Requests: 10},
			{SiteID: 1, Day: today, Dimension: "key", RefID: 2, ActualMicros: 4_000_000, AccountCostMicros: 1_000_000, Requests: 8},
			{SiteID: 2, Day: today, Dimension: "key", RefID: 3, ActualMicros: 3_000_000, AccountCostMicros: 1_500_000, Requests: 5},
			{SiteID: 1, Day: today, Dimension: "account", RefID: 10, StdMicros: 3_000_000, AccountCostMicros: 3_000_000},
		},
		usageHours: []fleetstore.UsageHourRecord{
			{SiteID: 1, Hour: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC).Unix(), GroupID: 100, AccountID: 10, Requests: 7, ActualMicros: 8_000_000, AccountCostMicros: 3_000_000},
		},
	}

	contractPresence := &contractPresenceMap{
		data: map[string]fleetapi.GatePresence{
			"dev-1": {Online: true, LastSeenAt: now.Add(-10 * time.Second).Unix()},
			"dev-2": {Online: true, LastSeenAt: now.Add(-10 * time.Second).Unix()},
		},
	}
	mux := http.NewServeMux()
	srv := &core.Server{Origin: "https://panel.test"}
	fleetapi.RegisterRoutes(mux, fleetapi.Config{
		Server:          srv,
		Repo:            fleetRepo,
		Presence:        contractPresence,
		LatestReleaseFn: func() (string, bool) { return "0.2.25", true },
		NowFn:           func() time.Time { return now },
		AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
			return core.SessionAuth{Operator: owner}, nil
		},
	})

	unknownFleetMux := http.NewServeMux()
	fleetapi.RegisterRoutes(unknownFleetMux, fleetapi.Config{
		Server:          srv,
		Repo:            fleetRepo,
		Presence:        contractPresence,
		LatestReleaseFn: nil,
		NowFn:           func() time.Time { return now },
		AuthFn: func(http.ResponseWriter, *http.Request) (core.SessionAuth, error) {
			return core.SessionAuth{Operator: owner}, nil
		},
	})
	doUnknownFleetReq := func(target string) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		unknownFleetMux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("unknown fleet GET %s returned %d: %s", target, rec.Code, rec.Body.String())
		}
		raw := rec.Body.Bytes()
		if bytes.Contains(raw, []byte(`"site_id"`)) {
			t.Fatalf("unknown fleet GET %s leaked forbidden site_id field: %s", target, string(raw))
		}
		return raw
	}

	jStore := &contractJobsStore{
		sites: []jobs.SiteTarget{
			{SiteID: 1, SiteKey: "site-alpha", SiteName: "Alpha", DeviceID: "dev-1", GateOnline: true},
			{SiteID: 2, SiteKey: "site-beta", SiteName: "Beta", DeviceID: "dev-2", GateOnline: true},
		},
		templates: []jobs.TemplateRecord{{
			ID: 1, Name: "prod-default", Description: "Default prod settings", Version: 2,
			Config: map[string]any{"registration_enabled": false}, CreatedAt: now.Unix(), UpdatedAt: now.Unix(),
		}},
		drifts: []jobs.DriftRecord{{
			SiteID: 1, SiteKey: "site-alpha", TemplateID: 1, Field: "registration_enabled",
			TemplateValue: json.RawMessage(`false`), ActualValue: json.RawMessage(`true`),
			Status: "open", DetectedAt: now.Unix(),
		}},
		jobs: map[string]jobs.JobRecord{
			"job_seed0001": {JobID: "job_seed0001", Operation: jobs.OpSyncRate, Status: "completed", CreatedAt: now.Unix(), FinishedAt: now.Unix()},
		},
		items: map[string][]jobs.JobItemRecord{
			"job_seed0001": {{JobID: "job_seed0001", SiteID: 1, SiteKey: "site-alpha", SiteName: "Alpha", Status: "succeeded", DurationMS: i64(120)}},
		},
	}
	jobsSvc, err := jobs.NewService(jobs.Options{Store: jStore, Dispatcher: noopDispatcher{}, NowFn: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	jobs.RegisterRoutes(mux, jobsSvc, func(*http.Request) (platform.OperatorPrincipal, error) { return owner, nil })

	uStore := &contractUpgradeStore{
		sites: []upgrade.SiteSnapshot{
			{SiteID: 1, SiteKey: "site-alpha", SiteName: "Alpha", Version: "0.2.23", DeviceID: "dev-1", GateOnline: true},
			{SiteID: 2, SiteKey: "site-beta", SiteName: "Beta", Version: "0.2.25", DeviceID: "dev-2", GateOnline: true},
		},
		plans: map[string]upgrade.PlanRecord{
			"upg_seed0001": {PlanID: "upg_seed0001", Version: "0.2.25", Status: "running", CurrentWave: 0, CreatedAt: now.Unix()},
		},
		waves: map[string][]upgrade.WaveRecord{
			"upg_seed0001": {{
				PlanID: "upg_seed0001", WaveIndex: 0, IsCanary: true, Status: "running", Health: "pending",
				Sites: []upgrade.WaveSiteState{{SiteID: 1, SiteKey: "site-alpha", SiteName: "Alpha", Status: "running"}},
			}},
		},
	}
	upgradeSvc, err := upgrade.NewService(upgrade.Options{Store: uStore, Releases: contractReleases{}, NowFn: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	upgrade.RegisterRoutes(mux, upgradeSvc, func(*http.Request) (platform.OperatorPrincipal, error) { return owner, nil })

	offlineMux := http.NewServeMux()
	upgradeOfflineSvc, err := upgrade.NewService(upgrade.Options{Store: uStore, Releases: contractFailingReleases{}, NowFn: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	upgrade.RegisterRoutes(offlineMux, upgradeOfflineSvc, func(*http.Request) (platform.OperatorPrincipal, error) { return owner, nil })
	doOfflineReleases := func() []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/fleet/upgrades/releases", nil)
		rec := httptest.NewRecorder()
		offlineMux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("offline GET /api/fleet/upgrades/releases returned %d: %s", rec.Code, rec.Body.String())
		}
		raw := rec.Body.Bytes()
		if bytes.Contains(raw, []byte(`"site_id"`)) {
			t.Fatalf("offline GET /api/fleet/upgrades/releases leaked forbidden site_id field: %s", string(raw))
		}
		return raw
	}

	doReq := func(method, target string, body any) []byte {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, target, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://panel.test")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted && rec.Code != http.StatusCreated {
			t.Fatalf("%s %s returned %d: %s", method, target, rec.Code, rec.Body.String())
		}
		raw := rec.Body.Bytes()
		if bytes.Contains(raw, []byte(`"site_id"`)) {
			t.Fatalf("%s %s leaked forbidden site_id field: %s", method, target, string(raw))
		}
		return raw
	}

	mustMarshalNoSiteID := func(name string, v any) []byte {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		if bytes.Contains(raw, []byte(`"site_id"`)) {
			t.Fatalf("%s leaked forbidden site_id field: %s", name, string(raw))
		}
		return raw
	}
	meta := auth.SessionResponseMeta{
		CSRF:              "csrf-fixture-token",
		SessionID:         1,
		Remember:          false,
		ExpiresAt:         now.Add(24 * time.Hour).UTC().Format(time.RFC3339),
		AbsoluteExpiresAt: now.Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339),
	}
	opSiteAlpha := platform.OperatorPrincipal{
		ID:       2,
		Email:    "ops-alpha@panel.test",
		RoleCode: platform.RoleOperator,
		Status:   platform.OperatorStatusActive,
		Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 1}},
	}
	opGlobal := platform.OperatorPrincipal{
		ID:       3,
		Email:    "ops-global@panel.test",
		RoleCode: platform.RoleOperator,
		Status:   platform.OperatorStatusActive,
		Grants:   []platform.OperatorGrant{{RoleCode: platform.RoleOperator, SiteID: 0}},
	}

	auditTotal := int64(2)
	auditFixture := platform.PageResult[platform.AuditEventView]{
		Items: []platform.AuditEventView{
			{
				ID:            1,
				OperatorID:    1,
				OperatorEmail: "owner@panel.test",
				RoleCode:      platform.RoleOwner,
				Action:        "key.purpose",
				SiteKey:       "site-alpha",
				TargetType:    "api_key",
				TargetKey:     "site-alpha/2",
				Result:        platform.AuditResultSuccess,
				StatusCode:    http.StatusOK,
				RequestID:     "req_seed0001",
				IP:            "127.0.0.1",
				Method:        http.MethodPut,
				Path:          "/api/fleet/keys/site-alpha/2/purpose",
				CreatedAt:     now.UTC().Format(time.RFC3339),
			},
			{
				ID:            2,
				OperatorID:    1,
				OperatorEmail: "owner@panel.test",
				RoleCode:      platform.RoleOwner,
				Action:        platform.ActionGatePair,
				SiteKey:       "",
				TargetType:    "gate_pair",
				TargetKey:     "",
				Result:        platform.AuditResultSuccess,
				StatusCode:    http.StatusOK,
				RequestID:     "req_seed0002",
				IP:            "127.0.0.1",
				Method:        http.MethodPost,
				Path:          "/api/fleet/sites/pairing",
				CreatedAt:     now.UTC().Format(time.RFC3339),
			},
		},
		More:  false,
		Pages: 1,
		Total: &auditTotal,
	}

	fixtures := map[string][]byte{
		"session_owner.json":                 mustMarshalNoSiteID("session_owner.json", auth.BuildSessionResponse(owner, nil, meta)),
		"session_operator_site.json":         mustMarshalNoSiteID("session_operator_site.json", auth.BuildSessionResponse(opSiteAlpha, map[int64]string{1: "site-alpha"}, meta)),
		"session_operator_global.json":       mustMarshalNoSiteID("session_operator_global.json", auth.BuildSessionResponse(opGlobal, nil, meta)),
		"audit.json":                         mustMarshalNoSiteID("audit.json", auditFixture),
		"overview.json":                      doReq(http.MethodGet, "/api/fleet/overview?period=today", nil),
		"todos.json":                         doReq(http.MethodGet, "/api/fleet/todos", nil),
		"todos_upgrade_unknown.json":         doUnknownFleetReq("/api/fleet/todos"),
		"sites.json":                         doReq(http.MethodGet, "/api/fleet/sites?filter=all", nil),
		"sites_upgrade_unknown.json":         doUnknownFleetReq("/api/fleet/sites?filter=all"),
		"site_detail.json":                   doReq(http.MethodGet, "/api/fleet/sites/site-alpha", nil),
		"site_detail_upgrade_unknown.json":   doUnknownFleetReq("/api/fleet/sites/site-alpha"),
		"suppliers.json":                     doReq(http.MethodGet, "/api/fleet/suppliers", nil),
		"accounts.json":                      doReq(http.MethodGet, "/api/fleet/accounts", nil),
		"account_detail.json":                doReq(http.MethodGet, "/api/fleet/accounts/site-alpha/10", nil),
		"groups.json":                        doReq(http.MethodGet, "/api/fleet/groups", nil),
		"users.json":                         doReq(http.MethodGet, "/api/fleet/users", nil),
		"users_merged.json":                  doReq(http.MethodGet, "/api/fleet/users?merge=1", nil),
		"user_keys.json":                     doReq(http.MethodGet, "/api/fleet/users/site-alpha/101/keys", nil),
		"command_status.json":                doReq(http.MethodGet, "/api/fleet/commands/cmd_12345678", nil),
		"jobs_list.json":                     doReq(http.MethodGet, "/api/fleet/jobs", nil),
		"job_plan.json":                      doReq(http.MethodPost, "/api/fleet/jobs/plan", map[string]any{"operation": "apply_template", "params": map[string]any{"template_id": "1"}, "sites": []string{"site-alpha"}}),
		"job_detail.json":                    doReq(http.MethodGet, "/api/fleet/jobs/job_seed0001", nil),
		"templates.json":                     doReq(http.MethodGet, "/api/fleet/templates", nil),
		"drifts.json":                        doReq(http.MethodGet, "/api/fleet/templates/drift", nil),
		"upgrades_releases.json":             doReq(http.MethodGet, "/api/fleet/upgrades/releases", nil),
		"upgrades_releases_unavailable.json": doOfflineReleases(),
		"upgrades_list.json":                 doReq(http.MethodGet, "/api/fleet/upgrades", nil),
		"upgrade_detail.json":                doReq(http.MethodGet, "/api/fleet/upgrades/upg_seed0001", nil),
	}

	outDir := strings.TrimSpace(os.Getenv("CONTRACT_OUT_DIR"))
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, raw := range fixtures {
			if err := os.WriteFile(filepath.Join(outDir, name), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
