// Package collect implements bounded, read-only incremental collection from
// a local official Sub2API PostgreSQL database into strongly typed reports.
package collect

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate/collect/compat"
	officialent "sub2api-panel/official"
)

const (
	defaultBatchSize    = 500
	maxBatchSize        = 5000
	defaultMaxBatches   = 4
	maxBatchesLimit     = 50
	defaultMaxOpenHours = 48
	maxOpenHoursLimit   = 168
)

var (
	// ErrMissingOfficialDB indicates the collector was constructed without an
	// official read-only Ent client.
	ErrMissingOfficialDB = errors.New("collect: official database client is required")
	// ErrInvalidCommitToken indicates Commit was called with a stale or unknown token.
	ErrInvalidCommitToken = errors.New("collect: invalid or expired commit token")
)

// TwoPhaseCollector extends Collector with prepare/commit semantics so Gate only
// advances persisted cursors after the center acknowledges receipt.
type TwoPhaseCollector interface {
	Collector
	Prepare(ctx context.Context) (fleetproto.Report, uint64, error)
	Commit(token uint64) error
	Abort(token uint64)
}

type pendingReport struct {
	token          uint64
	report         fleetproto.Report
	now            time.Time
	cursor         fleetproto.ReportCursor
	cursorChanged  bool
	nextAgg        *usageAggregator
	versionChecked bool
	adapter        *compat.Adapter
}

// Collector gathers incremental site status, hourly usage buckets, and catalog
// deltas from the local official Sub2API database.
type Collector interface {
	Collect(ctx context.Context) (fleetproto.Report, error)
}

// Config configures a read-only Gate collector.
type Config struct {
	OfficialDB           *officialent.Client
	OfficialURL          string
	HTTPClient           *http.Client
	DataDir              string
	DeployMode           string
	BatchSize            int
	MaxBatchesPerCollect int
	MaxOpenHours         int
	VersionProvider      func(ctx context.Context) (string, error)
	VersionInfoProvider  func(ctx context.Context) (compat.DetectedVersion, error)
	Now                  func() time.Time
}

// Service implements Collector with strictly bounded memory, monotonic cursor
// progression, atomic cursor persistence, and zero idle output/writes.
type Service struct {
	db                  *officialent.Client
	statePath           string
	deployMode          string
	batchSize           int
	maxBatches          int
	versionInfoProvider func(ctx context.Context) (compat.DetectedVersion, error)
	now                 func() time.Time

	mu             sync.Mutex
	cursor         fleetproto.ReportCursor
	agg            *usageAggregator
	versionChecked bool
	adapter        *compat.Adapter
	nextToken      uint64
	pending        *pendingReport
}

// New validates cfg, restores persisted cursors (failing closed on corruption),
// and returns a ready collector Service.
func New(cfg Config) (*Service, error) {
	if cfg.OfficialDB == nil {
		return nil, ErrMissingOfficialDB
	}
	batchSize := cfg.BatchSize
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	} else if batchSize > maxBatchSize {
		batchSize = maxBatchSize
	}
	maxBatches := cfg.MaxBatchesPerCollect
	if maxBatches <= 0 {
		maxBatches = defaultMaxBatches
	} else if maxBatches > maxBatchesLimit {
		maxBatches = maxBatchesLimit
	}
	maxOpenHours := cfg.MaxOpenHours
	if maxOpenHours <= 0 {
		maxOpenHours = defaultMaxOpenHours
	} else if maxOpenHours > maxOpenHoursLimit {
		maxOpenHours = maxOpenHoursLimit
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	versionInfoProvider := cfg.VersionInfoProvider
	if versionInfoProvider == nil && cfg.VersionProvider != nil {
		legacy := cfg.VersionProvider
		versionInfoProvider = func(ctx context.Context) (compat.DetectedVersion, error) {
			ver, err := legacy(ctx)
			if err != nil {
				return compat.DetectedVersion{}, err
			}
			return compat.DetectedVersion{Version: ver, Source: compat.VersionSourceMigrationsInferred}, nil
		}
	}
	if versionInfoProvider == nil {
		resolver := compat.NewVersionResolver(cfg.OfficialURL, cfg.HTTPClient, cfg.OfficialDB)
		versionInfoProvider = resolver.Resolve
	}
	var statePath string
	if cfg.DataDir != "" {
		statePath = filepath.Join(cfg.DataDir, stateFileName)
	}
	cursor, err := loadCursor(statePath)
	if err != nil {
		return nil, err
	}
	return &Service{
		db:                  cfg.OfficialDB,
		statePath:           statePath,
		deployMode:          cfg.DeployMode,
		batchSize:           batchSize,
		maxBatches:          maxBatches,
		versionInfoProvider: versionInfoProvider,
		now:                 nowFn,
		cursor:              cursor,
		agg:                 newUsageAggregator(maxOpenHours),
	}, nil
}

// Collect performs one bounded incremental collection cycle and immediately
// commits the cursor and aggregated bucket state. For remote reporting, prefer
// Prepare + Commit so cursors advance only after center acknowledgment.
func (s *Service) Collect(ctx context.Context) (fleetproto.Report, error) {
	report, token, err := s.Prepare(ctx)
	if err != nil {
		return report, err
	}
	if token == 0 {
		return report, nil
	}
	if err := s.Commit(token); err != nil {
		return fleetproto.Report{}, err
	}
	return report, nil
}

// Prepare collects the next bounded incremental report without advancing the
// persisted cursor or mutating committed aggregator state. If a prior prepared
// report has not yet been committed or aborted, Prepare returns that exact same
// report and token so retries never lose or duplicate data.
func (s *Service) Prepare(ctx context.Context) (fleetproto.Report, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.pending != nil {
		return s.pending.report, s.pending.token, nil
	}

	now := s.now().UTC()
	var status *fleetproto.SiteStatus
	versionChecked := s.versionChecked
	adapter := s.adapter

	if !versionChecked {
		det, err := s.versionInfoProvider(ctx)
		if err != nil {
			status = &fleetproto.SiteStatus{
				MinSupportedVersion: compat.MinSupportedVersion,
				Compatible:          false,
				CollectorState:      fleetproto.CollectorStateIncompatible,
				RejectReason:        err.Error(),
				DeployMode:          s.deployMode,
				Health:              "incompatible",
				ObservedAt:          now,
			}
			return fleetproto.Report{
				SchemaVersion: fleetproto.ReportSchemaVersion,
				GeneratedAt:   now,
				Status:        status,
			}, 0, err
		}
		res, evaluated := compat.Evaluate(det.Version)
		if !res.Compatible {
			status = &fleetproto.SiteStatus{
				OfficialVersion:       res.OfficialVersion,
				OfficialVersionSource: det.Source,
				MinSupportedVersion:   res.MinSupportedVersion,
				Compatible:            false,
				CollectorState:        fleetproto.CollectorStateIncompatible,
				RejectReason:          res.RejectReason,
				DeployMode:            s.deployMode,
				Health:                "incompatible",
				ObservedAt:            now,
			}
			_, checkErr := compat.Check(det.Version)
			return fleetproto.Report{
				SchemaVersion: fleetproto.ReportSchemaVersion,
				GeneratedAt:   now,
				Status:        status,
			}, 0, checkErr
		}
		adapter = evaluated
		versionChecked = true
		status = &fleetproto.SiteStatus{
			OfficialVersion:       res.OfficialVersion,
			OfficialVersionSource: det.Source,
			MinSupportedVersion:   res.MinSupportedVersion,
			Compatible:            true,
			CollectorState:        fleetproto.CollectorStateActive,
			DeployMode:            s.deployMode,
			Health:                "healthy",
			ObservedAt:            now,
		}
	}

	nextCursor := s.cursor

	prevUsageCursor := nextCursor.UsageLogID
	usageCursor, stageUsage, err := collectUsage(ctx, s.db, prevUsageCursor, s.batchSize, s.maxBatches, s.agg.maxOpenHours)
	if err != nil {
		return fleetproto.Report{}, 0, err
	}
	nextCursor.UsageLogID = usageCursor

	catalogDelta, nextCursor, err := collectCatalog(ctx, s.db, nextCursor, s.batchSize, s.maxBatches)
	if err != nil {
		return fleetproto.Report{}, 0, err
	}

	redeemActs, rTime, rID, err := collectRedeemActivations(ctx, s.db, nextCursor.RedeemUsedAt, nextCursor.RedeemID, s.batchSize, s.maxBatches)
	if err != nil {
		return fleetproto.Report{}, 0, err
	}
	nextCursor.RedeemUsedAt, nextCursor.RedeemID = rTime, rID

	promoUsages, pTime, pID, err := collectPromoUsages(ctx, s.db, nextCursor.PromoUsedAt, nextCursor.PromoID, s.batchSize, s.maxBatches)
	if err != nil {
		return fleetproto.Report{}, 0, err
	}
	nextCursor.PromoUsedAt, nextCursor.PromoID = pTime, pID

	paymentHours, payTime, payID, err := collectPaymentHours(ctx, s.db, nextCursor.PaymentUpdatedAt, nextCursor.PaymentID, s.batchSize, s.maxBatches)
	if err != nil {
		return fleetproto.Report{}, 0, err
	}
	nextCursor.PaymentUpdatedAt, nextCursor.PaymentID = payTime, payID

	cursorChanged := nextCursor != s.cursor
	nextAgg := s.agg.clone()
	if usageCursor != prevUsageCursor {
		currentHourUnix := now.Truncate(time.Hour).Unix()
		replaced := make(map[int64]struct{})
		for _, h := range stageUsage.touchedHours() {
			// Reload any hour that is not currently open in memory when either
			// the hour is historical (< currentHour) or the collector resumed
			// from a persisted cursor (restart mid-hour / late-arriving row).
			if !nextAgg.hasOpenHour(h) && (prevUsageCursor > 0 || h < currentHourUnix) {
				fullHour, err := recomputeUsageHour(ctx, s.db, h, usageCursor, s.batchSize)
				if err != nil {
					return fleetproto.Report{}, 0, err
				}
				nextAgg.replaceHour(h, fullHour)
				replaced[h] = struct{}{}
			}
		}
		nextAgg.mergeFromExcluding(stageUsage, replaced)
	}

	usageBuckets, keyBuckets := nextAgg.flush(now)
	hasCatalog := catalogDelta.HasChanges()
	hasSources := len(redeemActs) > 0 || len(promoUsages) > 0
	hasPayments := len(paymentHours) > 0

	if status == nil && len(usageBuckets) == 0 && len(keyBuckets) == 0 && !hasCatalog && !hasSources && !hasPayments && !cursorChanged {
		return fleetproto.Report{}, 0, nil
	}

	report := fleetproto.Report{
		SchemaVersion:     fleetproto.ReportSchemaVersion,
		GeneratedAt:       now,
		Status:            status,
		UsageBuckets:      usageBuckets,
		KeyUsageBuckets:   keyBuckets,
		RedeemActivations: redeemActs,
		PromoUsages:       promoUsages,
		PaymentHours:      paymentHours,
	}
	if hasCatalog {
		c := catalogDelta
		report.Catalog = &c
	}
	if cursorChanged {
		cur := nextCursor
		report.Cursor = &cur
	}

	s.nextToken++
	token := s.nextToken
	s.pending = &pendingReport{
		token:          token,
		report:         report,
		now:            now,
		cursor:         nextCursor,
		cursorChanged:  cursorChanged,
		nextAgg:        nextAgg,
		versionChecked: versionChecked,
		adapter:        adapter,
	}
	return report, token, nil
}

// Commit atomically persists the prepared cursor (only when changed) and applies
// the prepared aggregator transition. If disk persistence fails, pending state
// remains intact so the next retry can succeed without losing data.
func (s *Service) Commit(token uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if token == 0 || s.pending == nil || s.pending.token != token {
		return ErrInvalidCommitToken
	}
	p := s.pending
	if p.cursorChanged {
		if err := saveCursorAtomic(s.statePath, p.cursor, p.now); err != nil {
			return err
		}
		s.cursor = p.cursor
	}
	s.agg = p.nextAgg
	if p.versionChecked {
		s.versionChecked = true
		s.adapter = p.adapter
	}
	s.pending = nil
	return nil
}

// Abort discards the matching pending report without advancing cursors or
// mutating committed aggregator state.
func (s *Service) Abort(token uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if token != 0 && s.pending != nil && s.pending.token == token {
		s.pending = nil
	}
}
