package pool

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/opserrorlog"
	"sub2api-panel/official/usagelog"
)

type adminGroupStatsView struct {
	TotalKeys     int64   `json:"total_api_keys"`
	ActiveKeys    int64   `json:"active_api_keys"`
	TotalRequests int64   `json:"total_requests"`
	TotalCost     float64 `json:"total_cost"`
}

func (h *handler) adminGroupStats(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	totalKeys, activeKeys, err := h.countGroupAPIKeys(r.Context(), a.Tokens.Access, id)
	if err != nil {
		return err
	}
	stats := adminGroupStatsView{
		TotalKeys:  totalKeys,
		ActiveKeys: activeKeys,
	}
	if h.s.OfficialDB != nil {
		var agg []struct {
			Requests int64    `json:"requests"`
			Cost     *float64 `json:"cost"`
		}
		if dbErr := h.s.OfficialDB.UsageLog.Query().
			Where(usagelog.GroupIDEQ(id)).
			Aggregate(
				officialent.As(officialent.Count(), "requests"),
				officialent.As(officialent.Sum(usagelog.FieldActualCost), "cost"),
			).
			Scan(r.Context(), &agg); dbErr == nil && len(agg) > 0 {
			stats.TotalRequests = agg[0].Requests
			if agg[0].Cost != nil {
				stats.TotalCost = *agg[0].Cost
			}
		}
	}
	if h.s.OfficialDB == nil || stats.TotalCost == 0 {
		usageRows, usageErr := platform.Upstream[[]struct {
			GroupID   int64   `json:"group_id"`
			TotalCost float64 `json:"total_cost"`
		}](r.Context(), h.s.Upstream, "GET", "/admin/groups/usage-summary", a.Tokens.Access, "", "", nil)
		if usageErr == nil {
			for _, u := range usageRows {
				if u.GroupID == id && u.TotalCost >= 0 {
					stats.TotalCost = u.TotalCost
					break
				}
			}
		}
	}
	if h.s.OfficialDB == nil && stats.TotalRequests == 0 {
		uPage, uErr := platform.Upstream[platform.WirePage[struct{}]](r.Context(), h.s.Upstream, "GET", fmt.Sprintf("/admin/usage?group_id=%d&page=1&page_size=1", id), a.Tokens.Access, "", "", nil)
		if uErr == nil {
			if uPage.Total != nil && *uPage.Total >= 0 {
				stats.TotalRequests = *uPage.Total
			} else if uPage.Pages != nil && *uPage.Pages > 0 {
				stats.TotalRequests = int64(*uPage.Pages)
			}
		}
	}
	return platform.Send(w, 200, stats, nil)
}

func (h *handler) countGroupAPIKeys(ctx context.Context, token string, groupID int64) (int64, int64, error) {
	type keyStatusWire struct {
		Status string `json:"status"`
	}
	first, err := platform.Upstream[platform.WirePage[keyStatusWire]](ctx, h.s.Upstream, "GET", fmt.Sprintf("/admin/groups/%d/api-keys?page=1&page_size=1", groupID), token, "", "", nil)
	if err != nil {
		return 0, 0, err
	}
	if first.Total != nil && *first.Total < 0 {
		return 0, 0, platform.Fail(502, "invalid_upstream")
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
		pg, pErr := platform.Upstream[platform.WirePage[keyStatusWire]](ctx, h.s.Upstream, "GET", fmt.Sprintf("/admin/groups/%d/api-keys?page=%d&page_size=%d", groupID, page, pageSize), token, "", "", nil)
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

func (h *handler) applyFallbackGroupHealth(ctx context.Context, items []adminGroupView) {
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
	officialScores := h.groupOfficialHealth24h(ctx, missingIDs, since)
	patrolScores := h.groupPatrolHealth24h(ctx, missingIDs, since)
	for i := range items {
		id := items[i].ID
		if !need[id] {
			continue
		}
		off, hasOff := officialScores[id]
		pat, hasPat := patrolScores[id]
		if !hasOff && !hasPat {
			continue
		}
		var raw float64
		switch {
		case hasOff && hasPat:
			raw = off*0.7 + pat*0.3
		case hasOff:
			raw = off
		default:
			raw = pat
		}
		score := math.Round(raw*10) / 10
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

func (h *handler) groupOfficialHealth24h(ctx context.Context, groupIDs []int64, since time.Time) map[int64]float64 {
	out := make(map[int64]float64)
	if h.s.OfficialDB == nil || len(groupIDs) == 0 {
		return out
	}
	var usage []struct {
		GroupID   *int64 `json:"group_id"`
		AccountID int64  `json:"account_id"`
		Count     int64  `json:"count"`
	}
	if err := h.s.OfficialDB.UsageLog.Query().
		Where(usagelog.GroupIDIn(groupIDs...), usagelog.CreatedAtGTE(since)).
		GroupBy(usagelog.FieldGroupID, usagelog.FieldAccountID).
		Aggregate(officialent.Count()).
		Scan(ctx, &usage); err != nil {
		return out
	}
	okCount := make(map[int64]int64)
	groupAccounts := make(map[int64]map[int64]bool)
	accountSet := make(map[int64]bool)
	for _, row := range usage {
		if row.GroupID == nil || *row.GroupID < 1 {
			continue
		}
		gid := *row.GroupID
		okCount[gid] += row.Count
		if row.AccountID > 0 {
			if groupAccounts[gid] == nil {
				groupAccounts[gid] = make(map[int64]bool)
			}
			groupAccounts[gid][row.AccountID] = true
			accountSet[row.AccountID] = true
		}
	}
	errCount := make(map[int64]int64)
	if len(accountSet) > 0 {
		accIDs := make([]int64, 0, len(accountSet))
		for aid := range accountSet {
			accIDs = append(accIDs, aid)
		}
		var failures []struct {
			AccountID *int64 `json:"account_id"`
			Count     int64  `json:"count"`
		}
		if err := h.s.OfficialDB.OpsErrorLog.Query().
			Where(opserrorlog.AccountIDIn(accIDs...), opserrorlog.CreatedAtGTE(since)).
			GroupBy(opserrorlog.FieldAccountID).
			Aggregate(officialent.Count()).
			Scan(ctx, &failures); err == nil {
			for _, f := range failures {
				if f.AccountID != nil && *f.AccountID > 0 {
					errCount[*f.AccountID] += f.Count
				}
			}
		}
	}
	for gid, ok := range okCount {
		var errs int64
		for aid := range groupAccounts[gid] {
			errs += errCount[aid]
		}
		total := ok + errs
		if total > 0 {
			out[gid] = float64(ok) / float64(total) * 100
		}
	}
	return out
}

func (h *handler) groupPatrolHealth24h(ctx context.Context, groupIDs []int64, since time.Time) map[int64]float64 {
	out := make(map[int64]float64)
	if h.s.Database == nil || len(groupIDs) == 0 {
		return out
	}
	runs, err := h.s.Database.PatrolRun.Query().
		Where(
			patrolrun.GroupIDIn(groupIDs...),
			patrolrun.CreatedAtGTE(since),
			patrolrun.VerdictIn("ok", "degraded", "failed"),
		).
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
