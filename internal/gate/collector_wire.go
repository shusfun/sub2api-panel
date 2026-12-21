package gate

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate/collect"
	"sub2api-panel/internal/gate/collect/compat"
	officialent "sub2api-panel/official"
)

const (
	defaultOfficialDBMaxOpenConns = 4
	defaultOfficialDBMaxIdleConns = 2
	defaultOfficialDBConnMaxLife  = 15 * time.Minute
	unconfiguredReadDBReason      = "未配置官方只读数据库，用量、目录与支付汇总暂不上报"
)

// CollectorAttachOptions configures the single shared collector wiring used by
// production gate/standalone roles and preview/testkit harnesses.
type CollectorAttachOptions struct {
	OfficialDB           *officialent.Client
	OfficialDatabaseURL  SecretString
	OfficialURL          string
	HTTPClient           *http.Client
	DataDir              string
	DeployMode           string
	BatchSize            int
	MaxBatchesPerCollect int
	MaxOpenHours         int
	WrapCollector        func(*collect.Service) ReportCollector
	Now                  func() time.Time
}

// CollectorStatus describes the outcome of AttachCollector without leaking secrets.
type CollectorStatus struct {
	State           string
	Reason          string
	OfficialVersion string
	VersionSource   string
	Compatible      bool
}

// statusOnlyCollector emits a single SiteStatus report (when unconfigured,
// incompatible, or failed to initialize) so center is explicitly informed
// without spamming heartbeats or performing idle DB writes.
type statusOnlyCollector struct {
	mu      sync.Mutex
	status  fleetproto.SiteStatus
	sent    bool
	pending uint64
	nextTok uint64
	nowFn   func() time.Time
}

func newStatusOnlyCollector(status fleetproto.SiteStatus, nowFn func() time.Time) *statusOnlyCollector {
	if nowFn == nil {
		nowFn = time.Now
	}
	return &statusOnlyCollector{status: status, nowFn: nowFn}
}

func (s *statusOnlyCollector) Prepare(_ context.Context) (fleetproto.Report, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sent {
		return fleetproto.Report{}, 0, nil
	}
	now := s.nowFn().UTC()
	st := s.status
	st.ObservedAt = now
	if s.pending == 0 {
		s.nextTok++
		s.pending = s.nextTok
	}
	return fleetproto.Report{
		SchemaVersion: fleetproto.ReportSchemaVersion,
		GeneratedAt:   now,
		Status:        &st,
	}, s.pending, nil
}

func (s *statusOnlyCollector) Commit(token uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token != 0 && s.pending == token {
		s.sent = true
		s.pending = 0
	}
	return nil
}

func (s *statusOnlyCollector) Abort(token uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token != 0 && s.pending == token {
		s.pending = 0
	}
}

// AttachCollector wires the read-only Sub2API collector onto agent using one
// shared code path across production (gate / standalone) and testkit previews.
//
//   - If no read-only DB is configured, management transport continues normally
//     and Gate explicitly reports collector_state="unconfigured" in its heartbeat.
//   - Before enabling collection, OfficialURL/OfficialDB is checked via
//     compat.NewVersionResolver; incompatible or unresolvable versions refuse
//     collection and report collector_state="incompatible" with the reason.
//   - Connection or state-file failures are redacted and reported as
//     collector_state="error" instead of failing silently.
func AttachCollector(ctx context.Context, agent *Agent, opts CollectorAttachOptions) (CollectorStatus, func(), error) {
	noop := func() {}
	if agent == nil {
		return CollectorStatus{}, noop, nil
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	db := opts.OfficialDB
	var ownedDB *officialent.Client
	if db == nil && opts.OfficialDatabaseURL.IsEmpty() {
		st := fleetproto.SiteStatus{
			MinSupportedVersion: compat.MinSupportedVersion,
			Compatible:          false,
			CollectorState:      fleetproto.CollectorStateUnconfigured,
			RejectReason:        unconfiguredReadDBReason,
			DeployMode:          opts.DeployMode,
		}
		agent.Collector = newStatusOnlyCollector(st, nowFn)
		return CollectorStatus{
			State:  fleetproto.CollectorStateUnconfigured,
			Reason: unconfiguredReadDBReason,
		}, noop, nil
	}

	cleanup := noop
	if db == nil {
		rawDSN := opts.OfficialDatabaseURL.Reveal()
		rawDrv, err := entsql.Open("pgx", rawDSN)
		if err != nil {
			reason := RedactSecret(fmt.Sprintf("只读数据库连接失败: %v", err), rawDSN)
			st := fleetproto.SiteStatus{
				MinSupportedVersion: compat.MinSupportedVersion,
				Compatible:          false,
				CollectorState:      fleetproto.CollectorStateError,
				RejectReason:        truncateStatusReason(reason),
				DeployMode:          opts.DeployMode,
				Health:              "degraded",
			}
			agent.Collector = newStatusOnlyCollector(st, nowFn)
			slog.Warn("gate official read-only db open failed", "reason", st.RejectReason)
			return CollectorStatus{State: fleetproto.CollectorStateError, Reason: st.RejectReason}, noop, err
		}
		sqlDB := rawDrv.DB()
		sqlDB.SetMaxOpenConns(defaultOfficialDBMaxOpenConns)
		sqlDB.SetMaxIdleConns(defaultOfficialDBMaxIdleConns)
		sqlDB.SetConnMaxLifetime(defaultOfficialDBConnMaxLife)
		drv := entsql.OpenDB(dialect.Postgres, sqlDB)
		ownedDB = officialent.NewClient(officialent.Driver(drv))
		db = ownedDB
		cleanup = func() { _ = ownedDB.Close() }
	}

	resolver := compat.NewVersionResolver(opts.OfficialURL, opts.HTTPClient, db)
	preflightCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	det, resolveErr := resolver.Resolve(preflightCtx)
	cancel()
	if resolveErr != nil {
		reason := truncateStatusReason(RedactSecret(fmt.Sprintf("无法识别官方 Sub2API 版本: %v", resolveErr), opts.OfficialDatabaseURL.Reveal()))
		st := fleetproto.SiteStatus{
			MinSupportedVersion: compat.MinSupportedVersion,
			Compatible:          false,
			CollectorState:      fleetproto.CollectorStateIncompatible,
			RejectReason:        reason,
			DeployMode:          opts.DeployMode,
			Health:              "incompatible",
		}
		agent.Collector = newStatusOnlyCollector(st, nowFn)
		slog.Warn("gate official version check failed; collection refused", "reason", reason)
		return CollectorStatus{
			State:  fleetproto.CollectorStateIncompatible,
			Reason: reason,
		}, cleanup, resolveErr
	}

	eval, _ := compat.Evaluate(det.Version)
	if !eval.Compatible {
		reason := truncateStatusReason(eval.RejectReason)
		st := fleetproto.SiteStatus{
			OfficialVersion:       eval.OfficialVersion,
			OfficialVersionSource: det.Source,
			MinSupportedVersion:   eval.MinSupportedVersion,
			Compatible:            false,
			CollectorState:        fleetproto.CollectorStateIncompatible,
			RejectReason:          reason,
			DeployMode:            opts.DeployMode,
			Health:                "incompatible",
		}
		agent.Collector = newStatusOnlyCollector(st, nowFn)
		_, checkErr := compat.Check(det.Version)
		slog.Warn("gate official version incompatible; collection refused", "version", eval.OfficialVersion, "reason", reason)
		return CollectorStatus{
			State:           fleetproto.CollectorStateIncompatible,
			Reason:          reason,
			OfficialVersion: eval.OfficialVersion,
			VersionSource:   det.Source,
			Compatible:      false,
		}, cleanup, checkErr
	}

	svc, err := collect.New(collect.Config{
		OfficialDB:           db,
		OfficialURL:          opts.OfficialURL,
		HTTPClient:           opts.HTTPClient,
		DataDir:              opts.DataDir,
		DeployMode:           opts.DeployMode,
		BatchSize:            opts.BatchSize,
		MaxBatchesPerCollect: opts.MaxBatchesPerCollect,
		MaxOpenHours:         opts.MaxOpenHours,
		VersionInfoProvider:  resolver.Resolve,
		Now:                  nowFn,
	})
	if err != nil {
		reason := truncateStatusReason(RedactSecret(fmt.Sprintf("采集器初始化失败: %v", err), opts.OfficialDatabaseURL.Reveal()))
		st := fleetproto.SiteStatus{
			OfficialVersion:       eval.OfficialVersion,
			OfficialVersionSource: det.Source,
			MinSupportedVersion:   eval.MinSupportedVersion,
			Compatible:            true,
			CollectorState:        fleetproto.CollectorStateError,
			RejectReason:          reason,
			DeployMode:            opts.DeployMode,
			Health:                "degraded",
		}
		agent.Collector = newStatusOnlyCollector(st, nowFn)
		slog.Warn("gate collector init failed", "reason", reason)
		return CollectorStatus{
			State:           fleetproto.CollectorStateError,
			Reason:          reason,
			OfficialVersion: eval.OfficialVersion,
			VersionSource:   det.Source,
			Compatible:      true,
		}, cleanup, err
	}

	if opts.WrapCollector != nil {
		agent.Collector = opts.WrapCollector(svc)
	} else {
		agent.Collector = svc
	}
	return CollectorStatus{
		State:           fleetproto.CollectorStateActive,
		OfficialVersion: eval.OfficialVersion,
		VersionSource:   det.Source,
		Compatible:      true,
	}, cleanup, nil
}

func truncateStatusReason(s string) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) <= 950 {
		return trimmed
	}
	return string(runes[:950])
}
