package observe

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/usagelog"
)

type patrolAccountBreakdown struct {
	AccountID    int64    `json:"account_id"`
	AccountName  string   `json:"account_name"`
	TotalRuns    int      `json:"total_runs"`
	OkRuns       int      `json:"ok_runs"`
	DegradedRuns int      `json:"degraded_runs"`
	FailedRuns   int      `json:"failed_runs"`
	HealthyRate  *float64 `json:"healthy_rate"`
}

func attributeGroupPatrolRun(
	ctx context.Context,
	s *core.Server,
	adminToken string,
	pol *ent.PatrolPolicy,
	patrolKeyID int64,
	model string,
	startedAt, finishedAt time.Time,
) (int64, string) {
	if s == nil || pol == nil || pol.TargetType == "account" || pol.GroupID < 1 {
		return 0, ""
	}
	if finishedAt.Before(startedAt) {
		finishedAt = startedAt
	}
	winStart := startedAt.Add(-2 * time.Second)
	winEnd := finishedAt.Add(5 * time.Second)
	expectedKeyName := fmt.Sprintf("panel-patrol-plan-%d-group-%d", pol.ID, pol.GroupID)
	if patrolKeyID == 0 && adminToken != "" {
		patrolKeyID = resolvePatrolKeyID(ctx, s, adminToken, pol.PatrolAPIKey, expectedKeyName)
	}

	if s.OfficialDB != nil {
		if rows, err := s.OfficialDB.UsageLog.Query().
			Where(
				usagelog.GroupIDEQ(pol.GroupID),
				usagelog.CreatedAtGTE(winStart),
				usagelog.CreatedAtLTE(winEnd),
			).
			Order(officialent.Desc(usagelog.FieldCreatedAt), officialent.Desc(usagelog.FieldID)).
			Limit(20).
			All(ctx); err == nil {
			if match := pickOfficialPatrolMatch(rows, patrolKeyID, model); match != nil {
				return match.AccountID, resolvePatrolAccountName(ctx, s, adminToken, match.AccountID)
			}
		}
	}

	if s.OfficialDB == nil && adminToken != "" {
		query := url.Values{
			"group_id":  {strconv.FormatInt(pol.GroupID, 10)},
			"page":      {"1"},
			"page_size": {"5"},
		}
		if page, err := platform.Upstream[platform.WirePage[usageRecordWire]](ctx, s.Upstream, "GET", "/admin/usage?"+query.Encode(), adminToken, "", "", nil); err == nil {
			if match := pickUpstreamPatrolMatch(page.Items, pol.GroupID, patrolKeyID, expectedKeyName, model, winStart, winEnd); match != nil && match.AccountID != nil && *match.AccountID > 0 {
				accountID := *match.AccountID
				if match.Account != nil && strings.TrimSpace(match.Account.Name) != "" {
					return accountID, strings.TrimSpace(match.Account.Name)
				}
				return accountID, resolvePatrolAccountName(ctx, s, adminToken, accountID)
			}
		}
	}

	return 0, ""
}

func resolvePatrolKeyID(ctx context.Context, s *core.Server, adminToken, apiKey, expectedName string) int64 {
	if adminToken == "" || (apiKey == "" && expectedName == "") {
		return 0
	}
	res, err := platform.Upstream[platform.WirePage[struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Key  string `json:"key"`
	}]](ctx, s.Upstream, "GET", "/keys?page=1&page_size=100", adminToken, "", "", nil)
	if err != nil {
		return 0
	}
	for _, k := range res.Items {
		if k.ID < 1 {
			continue
		}
		if apiKey != "" && k.Key == apiKey {
			return k.ID
		}
		if expectedName != "" && k.Name == expectedName {
			return k.ID
		}
	}
	return 0
}

func pickOfficialPatrolMatch(rows []*officialent.UsageLog, patrolKeyID int64, model string) *officialent.UsageLog {
	wantModel := strings.TrimSpace(model)
	var fallback *officialent.UsageLog
	for _, row := range rows {
		if row == nil || row.AccountID < 1 {
			continue
		}
		if patrolKeyID > 0 && (row.APIKeyID == nil || *row.APIKeyID != patrolKeyID) {
			continue
		}
		if wantModel == "" || strings.EqualFold(strings.TrimSpace(row.Model), wantModel) {
			return row
		}
		if fallback == nil {
			fallback = row
		}
	}
	return fallback
}

func pickUpstreamPatrolMatch(
	rows []usageRecordWire,
	groupID, patrolKeyID int64,
	expectedKeyName, model string,
	winStart, winEnd time.Time,
) *usageRecordWire {
	wantModel := strings.TrimSpace(model)
	bestScore := -1
	var best *usageRecordWire
	for i := range rows {
		row := &rows[i]
		if row.AccountID == nil || *row.AccountID < 1 {
			continue
		}
		if row.GroupID != nil && *row.GroupID != groupID {
			continue
		}
		if row.Created.IsZero() || row.Created.Before(winStart) || row.Created.After(winEnd) {
			continue
		}
		if patrolKeyID > 0 && row.KeyID != patrolKeyID {
			continue
		}
		score := 0
		if patrolKeyID > 0 && row.KeyID == patrolKeyID {
			score += 4
		} else if expectedKeyName != "" && row.Key != nil && row.Key.Name == expectedKeyName {
			score += 3
		}
		if wantModel != "" && strings.EqualFold(strings.TrimSpace(row.Model), wantModel) {
			score += 2
		}
		if score > bestScore {
			bestScore = score
			best = row
		}
	}
	return best
}

func resolvePatrolAccountName(ctx context.Context, s *core.Server, adminToken string, accountID int64) string {
	if accountID < 1 {
		return ""
	}
	if s.Database != nil {
		if acct, err := s.Database.LedgerAccount.Query().Where(ledgeraccount.AccountIDEQ(accountID)).Only(ctx); err == nil && strings.TrimSpace(acct.Name) != "" {
			return strings.TrimSpace(acct.Name)
		}
		if pol, err := s.Database.PatrolPolicy.Query().Where(patrolpolicy.AccountIDEQ(accountID), patrolpolicy.AccountNameNEQ("")).First(ctx); err == nil && strings.TrimSpace(pol.AccountName) != "" {
			return strings.TrimSpace(pol.AccountName)
		}
		if prev, err := s.Database.PatrolRun.Query().Where(patrolrun.AccountIDEQ(accountID), patrolrun.AccountNameNEQ("")).Order(ent.Desc(patrolrun.FieldID)).First(ctx); err == nil && strings.TrimSpace(prev.AccountName) != "" {
			return strings.TrimSpace(prev.AccountName)
		}
	}
	if adminToken != "" {
		if acct, err := platform.Upstream[struct {
			Name string `json:"name"`
		}](ctx, s.Upstream, "GET", fmt.Sprintf("/admin/accounts/%d", accountID), adminToken, "", "", nil); err == nil && strings.TrimSpace(acct.Name) != "" {
			return strings.TrimSpace(acct.Name)
		}
	}
	return fmt.Sprintf("上游账号 %d", accountID)
}

func resolvePatrolRunPolicy(ctx context.Context, db *ent.Client, run *ent.PatrolRun, publicOnly bool) (*ent.PatrolPolicy, error) {
	if db == nil || run == nil {
		return nil, platform.Fail(404, "not_found")
	}
	if run.PolicyID != nil && *run.PolicyID > 0 {
		pol, err := db.PatrolPolicy.Query().Where(patrolpolicy.IDEQ(*run.PolicyID)).Only(ctx)
		if err == nil {
			return pol, nil
		}
		if !ent.IsNotFound(err) {
			return nil, err
		}
	}
	if run.GroupID < 1 {
		return nil, platform.Fail(404, "not_found")
	}
	q := db.PatrolPolicy.Query().Where(
		patrolpolicy.GroupIDEQ(run.GroupID),
		patrolpolicy.TargetTypeNEQ("account"),
	)
	if publicOnly {
		q = q.Where(patrolpolicy.PublicVisibleEQ(true), patrolpolicy.EnabledEQ(true))
	}
	return q.Order(ent.Asc(patrolpolicy.FieldID)).First(ctx)
}

func buildPatrolAccountBreakdown(runs []*ent.PatrolRun) []patrolAccountBreakdown {
	byAcc := make(map[int64]*patrolAccountBreakdown)
	for _, r := range runs {
		if r == nil || r.AccountID < 1 || r.Verdict == "skipped_idle" {
			continue
		}
		item := byAcc[r.AccountID]
		if item == nil {
			item = &patrolAccountBreakdown{
				AccountID:   r.AccountID,
				AccountName: strings.TrimSpace(r.AccountName),
			}
			byAcc[r.AccountID] = item
		} else if item.AccountName == "" && strings.TrimSpace(r.AccountName) != "" {
			item.AccountName = strings.TrimSpace(r.AccountName)
		}
		item.TotalRuns++
		switch r.Verdict {
		case "ok":
			item.OkRuns++
		case "degraded":
			item.DegradedRuns++
		case "failed":
			item.FailedRuns++
		}
	}
	if len(byAcc) == 0 {
		return nil
	}
	out := make([]patrolAccountBreakdown, 0, len(byAcc))
	for _, item := range byAcc {
		if item.AccountName == "" {
			item.AccountName = fmt.Sprintf("上游账号 %d", item.AccountID)
		}
		if valid := item.OkRuns + item.DegradedRuns; valid > 0 {
			rate := (float64(item.OkRuns) / float64(valid)) * 100
			item.HealthyRate = &rate
		}
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalRuns != out[j].TotalRuns {
			return out[i].TotalRuns > out[j].TotalRuns
		}
		return out[i].AccountID < out[j].AccountID
	})
	return out
}
