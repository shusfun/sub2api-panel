package observe

import (
	"context"

	"sub2api-panel/internal/server/core"
)

// GateDataUnavailableNotice is returned when a center endpoint previously backed
// by direct official database access awaits Gate reporting integration.
const GateDataUnavailableNotice = "数据由站点 Gate 提供，尚未接入"

// ObserveGroupTraffic returns zero traffic until site Gate reporting is wired.
// Direct official database reads from the center process have been removed per ADR 0012.
func ObserveGroupTraffic(_ context.Context, _ *core.Server, _ int64, _ int) (activeUsers int, requests int64) {
	return 0, 0
}

// ObserveAccountTraffic returns zero traffic until site Gate reporting is wired.
// Direct official database reads from the center process have been removed per ADR 0012.
func ObserveAccountTraffic(_ context.Context, _ *core.Server, _ int64, _ int) (activeUsers int, requests int64) {
	return 0, 0
}

// officialUsageModelSeries is disabled in the center process; model-level
// hourly series are collected by site Gates and will be served from center rollups.
func officialUsageModelSeries(_ context.Context, _ *core.Server, _ UsageFilter, _ int64, _ *UsageSummary) (bool, error) {
	return false, nil
}
