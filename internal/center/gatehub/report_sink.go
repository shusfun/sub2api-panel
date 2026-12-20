package gatehub

import (
	"context"
	"log/slog"
	"sync/atomic"

	"sub2api-panel/internal/fleetproto"
)

// ReportSink receives validated, strongly-typed Gate collection reports after
// authentication, size bounds, and schema validation succeed.
// Concrete center database persistence is implemented separately (Task 2-1).
type ReportSink interface {
	HandleReport(ctx context.Context, siteKey, deviceID string, report fleetproto.Report) error
}

// ReportSinkMetrics exposes bounded atomic counters for heartbeat report delivery.
type ReportSinkMetrics struct {
	Received int64
	Dropped  int64
	Errors   int64
}

type reportCounters struct {
	received atomic.Int64
	dropped  atomic.Int64
	errors   atomic.Int64
}

func (c *reportCounters) snapshot() ReportSinkMetrics {
	return ReportSinkMetrics{
		Received: c.received.Load(),
		Dropped:  c.dropped.Load(),
		Errors:   c.errors.Load(),
	}
}

type noopReportSink struct {
	counters *reportCounters
}

func (n noopReportSink) HandleReport(_ context.Context, siteKey, deviceID string, report fleetproto.Report) error {
	n.counters.dropped.Add(1)
	slog.Debug("gatehub report dropped by default sink",
		"site_key", siteKey,
		"device_id", deviceID,
		"usage_buckets", len(report.UsageBuckets),
		"key_usage_buckets", len(report.KeyUsageBuckets),
		"has_catalog", report.Catalog != nil && report.Catalog.HasChanges(),
	)
	return nil
}
