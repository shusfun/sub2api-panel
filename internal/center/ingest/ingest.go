// Package ingest persists incremental Gate reports into the center PostgreSQL
// store via fleetstore with idempotent no-op suppression, daily usage rollups,
// and automatic supplier registration.
package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
)

const lookupChunkSize = 500

// SiteState captures the Site columns updated from Gate status reports.
type SiteState struct {
	ID                   int64
	SiteKey              string
	DeployMode           string
	Sub2APIVersion       string
	Sub2APIVersionSource string
	HealthStatus         string
	HealthError          string
	CollectorState       string
	CollectorReason      string
	LastHealthAt         int64
	UpdatedAt            int64
}

// SiteStore abstracts reading and updating site metadata and preserving
// existing SiteAccount upstream_host values across incremental reports.
type SiteStore interface {
	GetSiteState(ctx context.Context, siteID int64) (*SiteState, error)
	UpdateSiteState(ctx context.Context, state SiteState) error
	GetAccountUpstreamHosts(ctx context.Context, siteID int64, accountIDs []int64) (map[int64]string, error)
}

// Option customizes an Ingestor.
type Option func(*Ingestor)

// WithLocation sets the local timezone used for daily usage rollups.
func WithLocation(loc *time.Location) Option {
	return func(in *Ingestor) {
		if loc != nil {
			in.loc = loc
		}
	}
}

// WithNow overrides the clock for deterministic tests.
func WithNow(fn func() time.Time) Option {
	return func(in *Ingestor) {
		if fn != nil {
			in.nowFn = fn
		}
	}
}

// WithBalanceSources configures the store for balance-source activations and promo usages.
func WithBalanceSources(bs BalanceSourceStore) Option {
	return func(in *Ingestor) {
		if bs != nil {
			in.balanceSources = bs
		}
	}
}

// Ingestor handles incremental fleetproto.Report payloads from site Gates.
type Ingestor struct {
	fleet          fleetstore.Store
	sites          SiteStore
	balanceSources BalanceSourceStore
	paymentDays    PaymentDayStore
	inviteBonusFn  InviteBonusHandler
	loc            *time.Location
	nowFn          func() time.Time
}

// New constructs an Ingestor backed by fleet and site stores.
func New(fleet fleetstore.Store, sites SiteStore, opts ...Option) *Ingestor {
	loc, _ := time.LoadLocation(fleetstore.DefaultTimezone)
	in := &Ingestor{
		fleet: fleet,
		sites: sites,
		loc:   loc,
		nowFn: time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(in)
		}
	}
	if in.loc == nil {
		in.loc = time.UTC
	}
	return in
}

// HandleReport validates and idempotently persists a Gate report for siteID.
// Unchanged fields produce zero writes, suppliers are auto-registered without
// overwriting operator-edited profiles, and daily rollups run only for local
// days whose hourly buckets changed.
func (in *Ingestor) HandleReport(ctx context.Context, siteID int64, report fleetproto.Report) error {
	if in == nil || in.fleet == nil {
		return errors.New("ingest: store is not configured")
	}
	if siteID <= 0 {
		return fmt.Errorf("%w: site_id must be positive", fleetstore.ErrInvalidInput)
	}
	if report.SchemaVersion != 0 && report.SchemaVersion != fleetproto.ReportSchemaVersion {
		return fmt.Errorf("%w: unsupported report schema_version %d", fleetstore.ErrInvalidInput, report.SchemaVersion)
	}
	if !report.HasChanges() {
		return nil
	}

	now := in.nowFn().UTC()
	nowUnix := now.Unix()
	if nowUnix <= 0 {
		nowUnix = time.Now().UTC().Unix()
	}

	if report.Status != nil {
		if err := in.applyStatus(ctx, siteID, *report.Status, nowUnix); err != nil {
			return err
		}
	}

	if report.Catalog != nil && report.Catalog.HasChanges() {
		if err := in.applyCatalog(ctx, siteID, *report.Catalog, nowUnix); err != nil {
			return err
		}
	}

	if err := in.applyBalanceSources(ctx, siteID, report, nowUnix); err != nil {
		return err
	}

	if err := in.applyPaymentDays(ctx, siteID, report, nowUnix); err != nil {
		return err
	}

	return in.applyUsageAndRollup(ctx, siteID, report, nowUnix)
}

func (in *Ingestor) applyStatus(ctx context.Context, siteID int64, status fleetproto.SiteStatus, nowUnix int64) error {
	if in.sites == nil {
		return nil
	}
	cur, err := in.sites.GetSiteState(ctx, siteID)
	if err != nil {
		return err
	}
	if cur == nil {
		return nil
	}
	next := *cur
	changed := false

	if v := strings.TrimSpace(status.OfficialVersion); v != "" && next.Sub2APIVersion != v {
		next.Sub2APIVersion = v
		changed = true
	}
	if src := strings.TrimSpace(status.OfficialVersionSource); src != "" && next.Sub2APIVersionSource != src {
		next.Sub2APIVersionSource = src
		changed = true
	}
	if d := strings.TrimSpace(status.DeployMode); d != "" && next.DeployMode != d {
		next.DeployMode = d
		changed = true
	}
	health := strings.TrimSpace(status.Health)
	if health != "" && next.HealthStatus != health {
		next.HealthStatus = health
		changed = true
	}
	reason := strings.TrimSpace(status.RejectReason)
	collectorState := strings.TrimSpace(status.CollectorState)
	if collectorState != "" {
		if next.CollectorState != collectorState {
			next.CollectorState = collectorState
			changed = true
		}
		if next.CollectorReason != reason {
			next.CollectorReason = reason
			changed = true
		}
	}
	// Do not overwrite site health_error when unconfigured collector leaves health empty.
	if health != "" || collectorState != fleetproto.CollectorStateUnconfigured {
		if next.HealthError != reason {
			next.HealthError = reason
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if !status.ObservedAt.IsZero() && status.ObservedAt.Unix() > 0 {
		next.LastHealthAt = status.ObservedAt.UTC().Unix()
	} else if next.LastHealthAt <= 0 {
		next.LastHealthAt = nowUnix
	}
	next.UpdatedAt = nowUnix
	return in.sites.UpdateSiteState(ctx, next)
}

func (in *Ingestor) applyCatalog(ctx context.Context, siteID int64, delta fleetproto.CatalogDelta, nowUnix int64) error {
	if len(delta.Users) > 0 {
		users := make([]fleetstore.SiteUserRecord, 0, len(delta.Users))
		for _, u := range delta.Users {
			users = append(users, fleetstore.SiteUserRecord{
				SiteID:        siteID,
				UserID:        u.ID,
				Email:         strings.TrimSpace(u.Email),
				Username:      strings.TrimSpace(u.Username),
				Role:          strings.TrimSpace(u.Role),
				BalanceMicros: u.BalanceMicros,
				Status:        strings.TrimSpace(u.Status),
				Concurrency:   u.Concurrency,
				SiteUpdatedAt: unixOrZero(u.UpdatedAt),
				Deleted:       u.DeletedAt != nil,
			})
		}
		if _, err := in.fleet.UpsertSiteUsers(ctx, siteID, users, nowUnix); err != nil {
			return err
		}
	}

	if len(delta.APIKeys) > 0 {
		keys := make([]fleetstore.SiteAPIKeyRecord, 0, len(delta.APIKeys))
		for _, k := range delta.APIKeys {
			keys = append(keys, fleetstore.SiteAPIKeyRecord{
				SiteID:          siteID,
				KeyID:           k.ID,
				UserID:          k.UserID,
				Name:            strings.TrimSpace(k.Name),
				Prefix:          strings.TrimSpace(k.Prefix),
				Mask:            strings.TrimSpace(k.Mask),
				GroupID:         cloneInt64Ptr(k.GroupID),
				Status:          strings.TrimSpace(k.Status),
				QuotaMicros:     k.QuotaMicros,
				QuotaUsedMicros: k.QuotaUsedMicros,
				ExpiresAt:       unixPtr(k.ExpiresAt),
			})
		}
		if _, err := in.fleet.UpsertSiteAPIKeys(ctx, siteID, keys, nowUnix); err != nil {
			return err
		}
	}

	if len(delta.Accounts) > 0 {
		ids := make([]int64, 0, len(delta.Accounts))
		for _, a := range delta.Accounts {
			ids = append(ids, a.ID)
		}
		var existingHosts map[int64]string
		if in.sites != nil {
			var err error
			existingHosts, err = in.sites.GetAccountUpstreamHosts(ctx, siteID, ids)
			if err != nil {
				return err
			}
		}
		accounts := make([]fleetstore.SiteAccountRecord, 0, len(delta.Accounts))
		supplierKinds := make(map[string]string)
		for _, a := range delta.Accounts {
			official := IsOfficialAccount(a.Platform, a.Type)
			status := strings.TrimSpace(a.Status)
			schedulable := a.Schedulable
			if a.DeletedAt != nil {
				status = "deleted"
				schedulable = false
			}
			var hostPtr *string
			if rawHost, ok := existingHosts[a.ID]; ok {
				if norm, err := fleetstore.NormalizeHost(rawHost); err == nil {
					hostPtr = cloneStringPtr(&norm)
					kind := fleetstore.SupplierKindRelay
					if official {
						kind = fleetstore.SupplierKindOfficial
					}
					if prev, exists := supplierKinds[norm]; !exists || (prev != fleetstore.SupplierKindOfficial && kind == fleetstore.SupplierKindOfficial) {
						supplierKinds[norm] = kind
					}
				}
			}
			accounts = append(accounts, fleetstore.SiteAccountRecord{
				SiteID:             siteID,
				AccountID:          a.ID,
				Name:               strings.TrimSpace(a.Name),
				Platform:           strings.TrimSpace(a.Platform),
				AccountType:        strings.TrimSpace(a.Type),
				Official:           official,
				Status:             status,
				Schedulable:        schedulable,
				Priority:           a.Priority,
				Concurrency:        a.Concurrency,
				RateMicros:         a.RateMultiplierMicros,
				UpstreamRateMicros: cloneInt64Ptr(a.UpstreamRateMultiplierMicros),
				RateSyncEnabled:    a.UpstreamRateSyncEnabled,
				UpstreamHost:       hostPtr,
				SiteUpdatedAt:      unixOrZero(a.UpdatedAt),
			})
		}
		if _, err := in.fleet.UpsertSiteAccounts(ctx, siteID, accounts, nowUnix); err != nil {
			return err
		}
		if err := in.ensureSuppliers(ctx, supplierKinds, nowUnix); err != nil {
			return err
		}
	}

	if len(delta.Groups) > 0 {
		groups := make([]fleetstore.SiteGroupRecord, 0, len(delta.Groups))
		for _, g := range delta.Groups {
			status := strings.TrimSpace(g.Status)
			if g.DeletedAt != nil {
				status = "deleted"
			}
			groups = append(groups, fleetstore.SiteGroupRecord{
				SiteID:     siteID,
				GroupID:    g.ID,
				Name:       strings.TrimSpace(g.Name),
				Platform:   strings.TrimSpace(g.Platform),
				RateMicros: g.RateMultiplierMicros,
				Status:     status,
				IsPrivate:  g.IsExclusive,
			})
		}
		if _, err := in.fleet.UpsertSiteGroups(ctx, siteID, groups, nowUnix); err != nil {
			return err
		}
	}

	if len(delta.AccountGroups) > 0 {
		ags := make([]fleetstore.SiteAccountGroupRecord, 0, len(delta.AccountGroups))
		for _, ag := range delta.AccountGroups {
			ags = append(ags, fleetstore.SiteAccountGroupRecord{
				SiteID:    siteID,
				AccountID: ag.AccountID,
				GroupID:   ag.GroupID,
				Priority:  ag.Priority,
			})
		}
		if _, err := in.fleet.UpsertSiteAccountGroups(ctx, siteID, ags, nowUnix); err != nil {
			return err
		}
	}

	return nil
}

func (in *Ingestor) ensureSuppliers(ctx context.Context, hosts map[string]string, nowUnix int64) error {
	for host, kind := range hosts {
		existing, err := in.fleet.GetSupplier(ctx, host)
		if err == nil && existing != nil {
			// Preserve operator-configured display name, monthly fee, billing day, and notes.
			continue
		}
		if err != nil && !errors.Is(err, fleetstore.ErrNotFound) {
			return err
		}
		if _, err := in.fleet.UpsertSupplier(ctx, fleetstore.SupplierRecord{
			Host:        host,
			DisplayName: host,
			Kind:        kind,
		}, nowUnix); err != nil {
			return err
		}
	}
	return nil
}

func (in *Ingestor) applyUsageAndRollup(ctx context.Context, siteID int64, report fleetproto.Report, nowUnix int64) error {
	changedHours := make([]int64, 0)

	if len(report.UsageBuckets) > 0 {
		rows := make([]fleetstore.UsageHourRecord, 0, len(report.UsageBuckets))
		hours := make([]int64, 0, len(report.UsageBuckets))
		for _, b := range report.UsageBuckets {
			if b.HourStart.IsZero() {
				return fmt.Errorf("%w: usage bucket hour_start is required", fleetstore.ErrInvalidInput)
			}
			h := fleetstore.TruncateUTCHour(b.HourStart)
			rows = append(rows, fleetstore.UsageHourRecord{
				SiteID:            siteID,
				Hour:              h,
				GroupID:           b.GroupID,
				AccountID:         b.AccountID,
				Model:             strings.TrimSpace(b.Model),
				Requests:          b.Requests,
				InputTokens:       b.InputTokens,
				OutputTokens:      b.OutputTokens,
				CacheReadTokens:   b.CacheReadTokens,
				CacheWriteTokens:  b.CacheCreationTokens,
				StdMicros:         b.TotalCostMicros,
				ActualMicros:      b.ActualCostMicros,
				AccountCostMicros: b.AccountCostMicros,
				Sealed:            b.Sealed,
			})
			hours = append(hours, h)
		}
		res, err := in.fleet.UpsertUsageHours(ctx, siteID, rows, nowUnix)
		if err != nil {
			return err
		}
		if res.Inserted > 0 || res.Updated > 0 {
			changedHours = append(changedHours, hours...)
		}
	}

	if len(report.KeyUsageBuckets) > 0 {
		rows := make([]fleetstore.UsageKeyHourRecord, 0, len(report.KeyUsageBuckets))
		hours := make([]int64, 0, len(report.KeyUsageBuckets))
		for _, b := range report.KeyUsageBuckets {
			if b.HourStart.IsZero() {
				return fmt.Errorf("%w: key usage bucket hour_start is required", fleetstore.ErrInvalidInput)
			}
			h := fleetstore.TruncateUTCHour(b.HourStart)
			rows = append(rows, fleetstore.UsageKeyHourRecord{
				SiteID:            siteID,
				Hour:              h,
				KeyID:             b.APIKeyID,
				Model:             strings.TrimSpace(b.Model),
				Requests:          b.Requests,
				InputTokens:       b.InputTokens,
				OutputTokens:      b.OutputTokens,
				CacheReadTokens:   b.CacheReadTokens,
				CacheWriteTokens:  b.CacheCreationTokens,
				StdMicros:         b.TotalCostMicros,
				ActualMicros:      b.ActualCostMicros,
				AccountCostMicros: b.AccountCostMicros,
				Sealed:            b.Sealed,
			})
			hours = append(hours, h)
		}
		res, err := in.fleet.UpsertUsageKeyHours(ctx, siteID, rows, nowUnix)
		if err != nil {
			return err
		}
		if res.Inserted > 0 || res.Updated > 0 {
			changedHours = append(changedHours, hours...)
		}
	}

	for _, day := range affectedLocalDays(changedHours, in.loc) {
		if _, err := in.fleet.RollupDayFromHours(ctx, siteID, day, in.loc, nowUnix); err != nil {
			return err
		}
	}
	return nil
}

// EntSiteStore implements SiteStore using the center PostgreSQL Ent client.
type EntSiteStore struct {
	db *ent.Client
}

// NewEntSiteStore constructs an Ent-backed SiteStore.
func NewEntSiteStore(db *ent.Client) *EntSiteStore {
	return &EntSiteStore{db: db}
}

func (s *EntSiteStore) GetSiteState(ctx context.Context, siteID int64) (*SiteState, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("ingest: site db is nil")
	}
	row, err := s.db.Site.Get(ctx, int(siteID))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, fmt.Errorf("%w: site %d", fleetstore.ErrNotFound, siteID)
		}
		return nil, err
	}
	return &SiteState{
		ID:                   int64(row.ID),
		SiteKey:              row.SiteKey,
		DeployMode:           row.DeployMode,
		Sub2APIVersion:       row.Sub2apiVersion,
		Sub2APIVersionSource: row.Sub2apiVersionSource,
		HealthStatus:         row.HealthStatus,
		HealthError:          row.HealthError,
		CollectorState:       row.CollectorState,
		CollectorReason:      row.CollectorReason,
		LastHealthAt:         row.LastHealthAt,
		UpdatedAt:            row.UpdatedAt,
	}, nil
}

func (s *EntSiteStore) UpdateSiteState(ctx context.Context, state SiteState) error {
	if s == nil || s.db == nil {
		return errors.New("ingest: site db is nil")
	}
	_, err := s.db.Site.UpdateOneID(int(state.ID)).
		SetDeployMode(state.DeployMode).
		SetSub2apiVersion(state.Sub2APIVersion).
		SetSub2apiVersionSource(state.Sub2APIVersionSource).
		SetHealthStatus(state.HealthStatus).
		SetHealthError(state.HealthError).
		SetCollectorState(state.CollectorState).
		SetCollectorReason(state.CollectorReason).
		SetLastHealthAt(state.LastHealthAt).
		SetUpdatedAt(state.UpdatedAt).
		Save(ctx)
	return err
}

func (s *EntSiteStore) GetAccountUpstreamHosts(ctx context.Context, siteID int64, accountIDs []int64) (map[int64]string, error) {
	out := make(map[int64]string)
	if s == nil || s.db == nil || len(accountIDs) == 0 {
		return out, nil
	}
	for start := 0; start < len(accountIDs); start += lookupChunkSize {
		end := min(start+lookupChunkSize, len(accountIDs))
		rows, err := s.db.SiteAccount.Query().
			Where(
				siteaccount.SiteIDEQ(siteID),
				siteaccount.AccountIDIn(accountIDs[start:end]...),
			).
			All(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.UpstreamHost != nil && strings.TrimSpace(*r.UpstreamHost) != "" {
				out[r.AccountID] = *r.UpstreamHost
			}
		}
	}
	return out, nil
}
