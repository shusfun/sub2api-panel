package observe

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/ledgeraccount"
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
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

func resolvePatrolAccountName(ctx context.Context, s *core.Server, siteID, accountID int64) string {
	if accountID < 1 {
		return ""
	}
	if s != nil && s.Database != nil && siteID > 0 {
		// catalog:history
		if acct, err := s.Database.SiteAccount.Query().
			Where(siteaccount.SiteIDEQ(siteID), siteaccount.AccountIDEQ(accountID), siteaccount.NameNEQ("")).
			First(ctx); err == nil && strings.TrimSpace(acct.Name) != "" {
			return strings.TrimSpace(acct.Name)
		}
		if acct, err := s.Database.LedgerAccount.Query().
			Where(ledgeraccount.AccountIDEQ(accountID)).
			Only(ctx); err == nil && strings.TrimSpace(acct.Name) != "" {
			return strings.TrimSpace(acct.Name)
		}
		if pol, err := s.Database.PatrolPolicy.Query().
			Where(patrolpolicy.SiteIDEQ(siteID), patrolpolicy.AccountIDEQ(accountID), patrolpolicy.AccountNameNEQ("")).
			First(ctx); err == nil && strings.TrimSpace(pol.AccountName) != "" {
			return strings.TrimSpace(pol.AccountName)
		}
		if prev, err := s.Database.PatrolRun.Query().
			Where(patrolrun.SiteIDEQ(siteID), patrolrun.AccountIDEQ(accountID), patrolrun.AccountNameNEQ("")).
			Order(ent.Desc(patrolrun.FieldID)).
			First(ctx); err == nil && strings.TrimSpace(prev.AccountName) != "" {
			return strings.TrimSpace(prev.AccountName)
		}
	}
	return fmt.Sprintf("上游账号 %d", accountID)
}

func resolvePatrolRunPolicy(ctx context.Context, db *ent.Client, run *ent.PatrolRun, publicOnly bool) (*ent.PatrolPolicy, error) {
	if db == nil || run == nil || run.SiteID < 1 {
		return nil, platform.Fail(404, "not_found")
	}
	if run.PolicyID != nil && *run.PolicyID > 0 {
		pol, err := db.PatrolPolicy.Query().Where(patrolpolicy.IDEQ(*run.PolicyID), patrolpolicy.SiteIDEQ(run.SiteID)).Only(ctx)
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
		patrolpolicy.SiteIDEQ(run.SiteID),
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
