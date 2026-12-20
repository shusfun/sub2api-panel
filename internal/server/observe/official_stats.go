package observe

import (
	"context"
	"time"

	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/server/core"
)

// ObserveGroupTraffic reads recent request counts for a group strictly from the
// center UsageHour rollup table (no direct official DB access).
// Distinct active user counts are not stored in hourly rollups and remain 0.
func ObserveGroupTraffic(ctx context.Context, s *core.Server, groupID int64, windowMinutes int) (activeUsers int, requests int64) {
	if s == nil || s.Database == nil || groupID < 1 {
		return 0, 0
	}
	if windowMinutes < 1 {
		windowMinutes = 15
	}
	now := time.Now().UTC()
	startHour := now.Add(-time.Duration(windowMinutes) * time.Minute).Truncate(time.Hour).Unix()
	rows, err := s.Database.UsageHour.Query().
		Where(
			usagehour.GroupIDEQ(groupID),
			usagehour.HourGTE(startHour),
		).
		Select(usagehour.FieldRequests).
		Limit(5000).
		All(ctx)
	if err != nil {
		return 0, 0
	}
	for _, r := range rows {
		requests += r.Requests
	}
	return 0, requests
}

// ObserveAccountTraffic reads recent request counts for an account strictly from
// the center UsageHour rollup table (no direct official DB access).
func ObserveAccountTraffic(ctx context.Context, s *core.Server, accountID int64, windowMinutes int) (activeUsers int, requests int64) {
	if s == nil || s.Database == nil || accountID < 1 {
		return 0, 0
	}
	if windowMinutes < 1 {
		windowMinutes = 15
	}
	now := time.Now().UTC()
	startHour := now.Add(-time.Duration(windowMinutes) * time.Minute).Truncate(time.Hour).Unix()
	rows, err := s.Database.UsageHour.Query().
		Where(
			usagehour.AccountIDEQ(accountID),
			usagehour.HourGTE(startHour),
		).
		Select(usagehour.FieldRequests).
		Limit(5000).
		All(ctx)
	if err != nil {
		return 0, 0
	}
	for _, r := range rows {
		requests += r.Requests
	}
	return 0, requests
}
