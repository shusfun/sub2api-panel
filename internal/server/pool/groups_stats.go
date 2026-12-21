package pool

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type adminGroupStatsView struct {
	TotalKeys       int64 `json:"total_api_keys"`
	ActiveKeys      int64 `json:"active_api_keys"`
	TotalRequests   int64 `json:"total_requests"`
	TotalCostMicros int64 `json:"total_cost_micros"`
}

func (h *handler) adminGroupStats(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	stats := adminGroupStatsView{}
	if h.s.Database != nil {
		if total, kErr := h.s.Database.SiteAPIKey.Query().
			Where(siteapikey.SiteIDEQ(siteID), siteapikey.GroupIDEQ(id), siteapikey.StatusNEQ("deleted")).
			Count(r.Context()); kErr == nil {
			stats.TotalKeys = int64(total)
		}
		if active, kErr := h.s.Database.SiteAPIKey.Query().
			Where(siteapikey.SiteIDEQ(siteID), siteapikey.GroupIDEQ(id), siteapikey.StatusNEQ("deleted"), siteapikey.StatusEQ("active")).
			Count(r.Context()); kErr == nil {
			stats.ActiveKeys = int64(active)
		}
		// Accumulate UsageHour in int64 micros, bounded to recent 95-day retention.
		if rows, uErr := h.s.Database.UsageHour.Query().
			Where(usagehour.SiteIDEQ(siteID), usagehour.GroupIDEQ(id)).
			Select(usagehour.FieldRequests, usagehour.FieldActualMicros).
			Limit(20000).
			All(r.Context()); uErr == nil {
			var reqSum, costMicros int64
			for _, row := range rows {
				reqSum += row.Requests
				costMicros += row.ActualMicros
			}
			stats.TotalRequests = reqSum
			stats.TotalCostMicros = costMicros
		}
	} else {
		totalKeys, activeKeys, kErr := h.countGroupAPIKeys(r.Context(), siteID, id)
		if kErr != nil {
			return kErr
		}
		stats.TotalKeys = totalKeys
		stats.ActiveKeys = activeKeys
	}
	if stats.TotalCostMicros == 0 && h.s.GateHub != nil {
		if usageRows, uErr := siteQueryAs[[]sitecall.PoolGroupUsageView](h, r.Context(), siteID, "pool.groups.usage_summary", nil, nil, poolReadTimeout); uErr == nil {
			for _, u := range usageRows {
				if u.GroupID == id && u.TotalCostMicros >= 0 {
					stats.TotalCostMicros = u.TotalCostMicros
					break
				}
			}
		}
	}
	return platform.Send(w, http.StatusOK, stats, nil)
}

func (h *handler) countGroupAPIKeys(ctx context.Context, siteID, groupID int64) (int64, int64, error) {
	if h.s.GateHub == nil {
		return 0, 0, nil
	}
	params := idPathParams(groupID)
	first, err := siteQueryAs[sitecall.PoolPage[sitecall.PoolGroupKeyView]](h, ctx, siteID, "pool.group.keys", params, url.Values{"page": {"1"}, "page_size": {"1"}}, poolReadTimeout)
	if err != nil {
		return 0, 0, err
	}
	if first.Total != nil && *first.Total < 0 {
		return 0, 0, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	if first.Total != nil && *first.Total == 0 {
		return 0, 0, nil
	}
	if first.Total == nil && first.Pages != nil && *first.Pages == 0 {
		return 0, 0, nil
	}
	if first.Total != nil && *first.Total == 1 && len(first.Items) == 1 {
		var active int64
		if strings.EqualFold(first.Items[0].Status, "active") {
			active = 1
		}
		return 1, active, nil
	}
	const pageSize = 100
	const maxPages = 100
	var active, seen int64
	totalKnown := first.Total != nil
	var total int64
	if totalKnown {
		total = *first.Total
	}
	for page := 1; page <= maxPages; page++ {
		pg, pErr := siteQueryAs[sitecall.PoolPage[sitecall.PoolGroupKeyView]](h, ctx, siteID, "pool.group.keys", params, url.Values{
			"page":      {strconv.Itoa(page)},
			"page_size": {strconv.Itoa(pageSize)},
		}, poolReadTimeout)
		if pErr != nil {
			return 0, 0, pErr
		}
		if pg.Total != nil && *pg.Total >= 0 && !totalKnown {
			total = *pg.Total
			totalKnown = true
		}
		for _, item := range pg.Items {
			if strings.EqualFold(item.Status, "active") {
				active++
			}
		}
		seen += int64(len(pg.Items))
		if len(pg.Items) == 0 {
			break
		}
		if pg.Pages != nil && page >= *pg.Pages {
			break
		}
		if totalKnown && seen >= total {
			break
		}
	}
	if !totalKnown {
		total = seen
	}
	return total, active, nil
}

func (h *handler) applyFallbackGroupHealth(ctx context.Context, siteID int64, items []adminGroupView) {
	missingIDs := make([]int64, 0, len(items))
	need := make(map[int64]bool, len(items))
	for _, item := range items {
		if item.Health == "" || item.Health == "unavailable" || (item.Health == "unknown" && item.HealthScore == nil) {
			if !need[item.ID] {
				need[item.ID] = true
				missingIDs = append(missingIDs, item.ID)
			}
		}
	}
	if len(missingIDs) == 0 {
		return
	}
	since := time.Now().Add(-24 * time.Hour)
	patrolScores := h.groupPatrolHealth24h(ctx, siteID, missingIDs, since)
	for i := range items {
		id := items[i].ID
		if !need[id] {
			continue
		}
		pat, hasPat := patrolScores[id]
		if !hasPat {
			continue
		}
		score := math.Round(pat*10) / 10
		items[i].HealthScore = &score
		items[i].Health = classifyGroupHealth(score)
	}
}

func classifyGroupHealth(score float64) string {
	switch {
	case score >= 90:
		return "healthy"
	case score >= 60:
		return "warning"
	default:
		return "critical"
	}
}

func (h *handler) groupPatrolHealth24h(ctx context.Context, siteID int64, groupIDs []int64, since time.Time) map[int64]float64 {
	out := make(map[int64]float64)
	if h.s.Database == nil || siteID < 1 || len(groupIDs) == 0 {
		return out
	}
	runs, err := h.s.Database.PatrolRun.Query().
		Where(
			patrolrun.SiteIDEQ(siteID),
			patrolrun.GroupIDIn(groupIDs...),
			patrolrun.CreatedAtGTE(since),
			patrolrun.VerdictIn("ok", "degraded", "failed"),
		).
		Limit(500).
		All(ctx)
	if err != nil {
		return out
	}
	type tally struct {
		score float64
		count int
	}
	byGroup := make(map[int64]tally)
	for _, run := range runs {
		t := byGroup[run.GroupID]
		switch run.Verdict {
		case "ok":
			t.score += 100
		case "degraded":
			t.score += 60
		case "failed":
			t.score += 0
		default:
			continue
		}
		t.count++
		byGroup[run.GroupID] = t
	}
	for gid, t := range byGroup {
		if t.count > 0 {
			out[gid] = t.score / float64(t.count)
		}
	}
	return out
}
