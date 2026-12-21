package observe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/usagecursor"
	"sub2api-panel/ent/usageobservation"
	"sub2api-panel/ent/usagesnapshot"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type observedUsageDay struct {
	Page       int                `json:"page"`
	Generation int64              `json:"generation"`
	Ready      bool               `json:"ready"`
	Total      UsageTotals        `json:"total"`
	Windows    []UsageBucket      `json:"windows"`
	Models     []UsageModelBucket `json:"models"`
}

func dashboardScopeSuffix(s *core.Server, actor int64, query url.Values, admin bool, source string) string {
	filter, _ := ParseUsageFilter(query, time.Now().In(s.UsageZone()), !query.Has("model"))
	target, _ := usageTarget(query, actor)
	dates := filter.Start.Format(UsageDateLayout) + "/" + filter.End.Format(UsageDateLayout)
	if filter.Period != "" {
		dates = filter.Period
	}
	extra := ""
	if filter.Group != 0 || filter.Account != 0 {
		extra = fmt.Sprintf("|g:%d|a:%d", filter.Group, filter.Account)
	}
	if sk := strings.TrimSpace(query.Get("site_key")); sk != "" {
		extra += "|s:" + sk
	}
	if s.UsageSampleVersion != "" {
		source = "preview:" + s.UsageSampleVersion
	}
	return fmt.Sprintf("dashboard3|%s|%t|%d|%d|%s|%s|%s|%t%s", source, admin, target, filter.Key, filter.Timezone, filter.Granularity, dates, query.Get("analysis") == "models", extra)
}

// DashboardScopeForPrincipal computes a mode- and session-isolated usage stream
// scope key. Standalone sessions never share sampling entries with center operators
// or with other standalone sessions of the same official user.
func DashboardScopeForPrincipal(s *core.Server, ref core.PrincipalRef, query url.Values, admin bool) string {
	source := "center"
	if ref.Standalone {
		source = "standalone"
	}
	return core.PrincipalScope(ref, dashboardScopeSuffix(s, ref.OperatorID, query, admin, source))
}

func observationScope(scope string, day time.Time) string {
	return scope + "/" + day.Format(UsageDateLayout)
}

func findObservedDay(ctx context.Context, db *ent.Client, scope string) (observedUsageDay, int, error) {
	row, err := db.UsageCursor.Query().Where(usagecursor.ScopeEQ(scope)).Only(ctx)
	if ent.IsNotFound(err) {
		return observedUsageDay{}, 0, nil
	}
	if err != nil {
		return observedUsageDay{}, 0, err
	}
	var value observedUsageDay
	err = json.Unmarshal([]byte(row.Cursor), &value)
	return value, row.ID, err
}

func readHourlyUsage(s *core.Server, ctx context.Context, scope string, filter UsageFilter, bucket UsageBucket, page int) (platform.PageResult[UsageRecord], error) {
	result := platform.PageResult[UsageRecord]{Items: []UsageRecord{}}
	if s.Database == nil {
		return result, platform.Fail(http.StatusConflict, "usage_sync_pending")
	}
	scope = observationScope(scope, bucket.Start)
	state, _, err := findObservedDay(ctx, s.Database, scope)
	if err != nil {
		return result, err
	}
	if !state.Ready {
		latest, snapshotErr := s.Database.UsageSnapshot.Query().Where(usagesnapshot.ScopeEQ(strings.TrimSuffix(scope, "/"+bucket.Start.Format(UsageDateLayout)))).Only(ctx)
		if snapshotErr == nil {
			payload, marshalErr := json.Marshal(latest.Payload)
			var snapshot UsageSummary
			if marshalErr == nil && json.Unmarshal(payload, &snapshot) == nil {
				for _, ready := range snapshot.ModelSeries.Buckets {
					if ready.Start.Equal(bucket.Start) && len(ready.Models) == 0 {
						return result, nil
					}
				}
			}
		}
		return result, platform.Fail(http.StatusConflict, "usage_sync_pending")
	}
	query := s.Database.UsageObservation.Query().Where(usageobservation.ScopeEQ(scope), usageobservation.CreatedAtGTE(bucket.Start), usageobservation.CreatedAtLT(bucket.End))
	if filter.Model != "" {
		query.Where(usageobservation.ModelEQ(filter.Model))
	}
	count, err := query.Clone().Count(ctx)
	if err != nil {
		return result, err
	}
	rows, err := query.Order(ent.Desc(usageobservation.FieldCreatedAt), ent.Desc(usageobservation.FieldUpstreamID)).Offset((page - 1) * platform.PageSize).Limit(platform.PageSize).All(ctx)
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		read, write := row.CacheReadTokens, row.CacheCreationTokens
		costMicros, cErr := sitecall.FloatPtrToMicros(row.ActualCost)
		if cErr != nil {
			return result, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		result.Items = append(result.Items, UsageRecord{UsageView: UsageView{row.UpstreamID, row.Model, row.CreatedAt.In(bucket.Start.Location()), row.InputTokens, row.OutputTokens, costMicros}, CacheRead: &read, CacheWrite: &write, KeyName: row.KeyName})
	}
	result.Pages = (count + platform.PageSize - 1) / platform.PageSize
	result.More = page < result.Pages
	return result, nil
}
