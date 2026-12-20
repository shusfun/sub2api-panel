// Package collect implements bounded, read-only incremental collection from
// a local official Sub2API PostgreSQL database into strongly typed reports.
package collect

import (
	"context"
	"errors"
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
)

// Collector gathers incremental site status, hourly usage buckets, and catalog
// deltas from the local official Sub2API database.
type Collector interface {
	Collect(ctx context.Context) (fleetproto.Report, error)
}

// Config configures a read-only Gate collector.
type Config struct {
	OfficialDB           *officialent.Client
	DataDir              string
	DeployMode           string
	BatchSize            int
	MaxBatchesPerCollect int
	MaxOpenHours         int
	VersionProvider      func(ctx context.Context) (string, error)
	Now                  func() time.Time
}

// Service implements Collector with strictly bounded memory, monotonic cursor
// progression, atomic cursor persistence, and zero idle output/writes.
type Service struct {
	db              *officialent.Client
	statePath       string
	deployMode      string
	batchSize       int
	maxBatches      int
	versionProvider func(ctx context.Context) (string, error)
	now             func() time.Time

	mu             sync.Mutex
	cursor         fleetproto.ReportCursor
	agg            *usageAggregator
	versionChecked bool
	adapter        *compat.Adapter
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
	versionProvider := cfg.VersionProvider
	if versionProvider == nil {
		db := cfg.OfficialDB
		versionProvider = func(ctx context.Context) (string, error) {
			return compat.DetectVersionFromMigrations(ctx, db)
		}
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
		db:              cfg.OfficialDB,
		statePath:       statePath,
		deployMode:      cfg.DeployMode,
		batchSize:       batchSize,
		maxBatches:      maxBatches,
		versionProvider: versionProvider,
		now:             nowFn,
		cursor:          cursor,
		agg:             newUsageAggregator(maxOpenHours),
	}, nil
}

// Collect performs one bounded incremental collection cycle.
// If the official version is below compat.MinSupportedVersion, Collect refuses
// to read data tables and returns both a SiteStatus report explaining the
// rejection and an error wrapping compat.ErrUnsupportedVersion (or invalid error).
// When no rows changed and no hourly buckets sealed, Collect returns a zero
// Report with nil error and performs zero disk writes.
func (s *Service) Collect(ctx context.Context) (fleetproto.Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	var status *fleetproto.SiteStatus

	if !s.versionChecked {
		rawVer, err := s.versionProvider(ctx)
		if err != nil {
			status = &fleetproto.SiteStatus{
				MinSupportedVersion: compat.MinSupportedVersion,
				Compatible:          false,
				RejectReason:        err.Error(),
				DeployMode:          s.deployMode,
				Health:              "incompatible",
				ObservedAt:          now,
			}
			return fleetproto.Report{
				SchemaVersion: fleetproto.ReportSchemaVersion,
				GeneratedAt:   now,
				Status:        status,
			}, err
		}
		res, adapter := compat.Evaluate(rawVer)
		if !res.Compatible {
			status = &fleetproto.SiteStatus{
				OfficialVersion:     res.OfficialVersion,
				MinSupportedVersion: res.MinSupportedVersion,
				Compatible:          false,
				RejectReason:        res.RejectReason,
				DeployMode:          s.deployMode,
				Health:              "incompatible",
				ObservedAt:          now,
			}
			_, checkErr := compat.Check(rawVer)
			return fleetproto.Report{
				SchemaVersion: fleetproto.ReportSchemaVersion,
				GeneratedAt:   now,
				Status:        status,
			}, checkErr
		}
		s.adapter = adapter
		s.versionChecked = true
		status = &fleetproto.SiteStatus{
			OfficialVersion:     res.OfficialVersion,
			MinSupportedVersion: res.MinSupportedVersion,
			Compatible:          true,
			DeployMode:          s.deployMode,
			Health:              "healthy",
			ObservedAt:          now,
		}
	}

	nextCursor := s.cursor

	usageCursor, stageUsage, err := collectUsage(ctx, s.db, nextCursor.UsageLogID, s.batchSize, s.maxBatches)
	if err != nil {
		return fleetproto.Report{}, err
	}
	nextCursor.UsageLogID = usageCursor

	catalogDelta, nextCursor, err := collectCatalog(ctx, s.db, nextCursor, s.batchSize, s.maxBatches)
	if err != nil {
		return fleetproto.Report{}, err
	}

	cursorChanged := nextCursor != s.cursor
	if cursorChanged {
		if err := saveCursorAtomic(s.statePath, nextCursor, now); err != nil {
			return fleetproto.Report{}, err
		}
		s.cursor = nextCursor
		s.agg.mergeFrom(stageUsage)
	}

	usageBuckets, keyBuckets := s.agg.flush(now)
	hasCatalog := catalogDelta.HasChanges()

	if status == nil && len(usageBuckets) == 0 && len(keyBuckets) == 0 && !hasCatalog {
		return fleetproto.Report{}, nil
	}

	report := fleetproto.Report{
		SchemaVersion:   fleetproto.ReportSchemaVersion,
		GeneratedAt:     now,
		Status:          status,
		UsageBuckets:    usageBuckets,
		KeyUsageBuckets: keyBuckets,
	}
	if hasCatalog {
		c := catalogDelta
		report.Catalog = &c
	}
	if cursorChanged {
		cur := s.cursor
		report.Cursor = &cur
	}
	return report, nil
}
