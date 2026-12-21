package observe

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	patrolPruneBatch    = 500
	patrolDueBatchLimit = 24
	patrolLeaseKey      = "patrol:scheduler-lease"
	patrolLeaseTTL      = 25 * time.Second
)

func StartPatrolScheduler(ctx context.Context, s *core.Server) {
	if s == nil || s.Database == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runDuePatrols(ctx, s)
			}
		}
	}()
}

// runDuePatrols performs bounded, idle-zero-write retention cleanup and executes due policies
// grouped by site_id. When Redis KV is configured, a short TTL lease ensures only one center
// instance runs each tick. Offline sites are skipped and recorded without blocking other sites.
func runDuePatrols(ctx context.Context, s *core.Server) {
	enabled, _, _, _, retentionDays := s.PatrolVisibility()
	if !enabled || s.Database == nil {
		return
	}
	if s.KV != nil {
		token := hex.EncodeToString(platform.RandomBytes(16))
		ok, err := s.KV.SetNX(ctx, patrolLeaseKey, token, patrolLeaseTTL)
		if err != nil {
			slog.Warn("patrol scheduler lease acquire failed", "error", err)
			return
		}
		if !ok {
			return
		}
		defer func() {
			if cur, exists, gErr := s.KV.Get(context.Background(), patrolLeaseKey); gErr == nil && exists && cur == token {
				_ = s.KV.Del(context.Background(), patrolLeaseKey)
			}
		}()
	}
	ctx, end := platform.BackgroundFlow(ctx, "执行智能巡检")
	defer end()

	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	if expiredIDs, err := s.Database.PatrolRun.Query().
		Where(patrolrun.CreatedAtLT(cutoff)).
		Limit(patrolPruneBatch).
		IDs(ctx); err == nil && len(expiredIDs) > 0 {
		_, _ = s.Database.PatrolRun.Delete().Where(patrolrun.IDIn(expiredIDs...)).Exec(ctx)
	}

	now := time.Now().Unix()
	due, err := s.Database.PatrolPolicy.Query().
		Where(patrolpolicy.EnabledEQ(true), patrolpolicy.NextCheckAtLTE(now)).
		Order(ent.Asc(patrolpolicy.FieldSiteID), ent.Asc(patrolpolicy.FieldNextCheckAt), ent.Asc(patrolpolicy.FieldID)).
		Limit(patrolDueBatchLimit).
		All(ctx)
	if err != nil || len(due) == 0 {
		return
	}

	// Group due policies by site_id in deterministic order so each site's Gate status
	// is checked once and an offline site never stalls other sites.
	bySite := make(map[int64][]*ent.PatrolPolicy)
	siteOrder := make([]int64, 0, len(due))
	for _, pol := range due {
		if _, exists := bySite[pol.SiteID]; !exists {
			siteOrder = append(siteOrder, pol.SiteID)
		}
		bySite[pol.SiteID] = append(bySite[pol.SiteID], pol)
	}
	slices.Sort(siteOrder)

	for _, siteID := range siteOrder {
		policies := bySite[siteID]
		if !isPatrolSiteOnline(ctx, s, siteID) {
			for _, pol := range policies {
				if _, rErr := skipPatrolSiteOffline(ctx, s, pol, time.Now()); rErr != nil {
					slog.Info("patrol offline skip record failed", "trace_id", platform.Meta(ctx).Trace, "site_id", siteID, "policy_id", pol.ID, "error", rErr)
				}
			}
			continue
		}
		for _, pol := range policies {
			if _, err := executePatrolCycle(ctx, s, pol, false); err != nil {
				slog.Info("patrol cycle skipped", "trace_id", platform.Meta(ctx).Trace, "site_id", pol.SiteID, "group_id", pol.GroupID, "error", err)
			}
		}
	}
}

func isPatrolSiteOnline(ctx context.Context, s *core.Server, siteID int64) bool {
	if s == nil || s.GateHub == nil || siteID < 1 {
		return false
	}
	online, err := s.GateHub.IsSiteOnline(ctx, siteID)
	return err == nil && online
}

func skipPatrolSiteOffline(ctx context.Context, s *core.Server, pol *ent.PatrolPolicy, now time.Time) (*ent.PatrolRun, error) {
	intervalMin := max(1, pol.IntervalMinutes)
	nextAt := now.Unix() + int64(intervalMin)*60
	_, _ = pol.Update().SetNextCheckAt(nextAt).Save(ctx)
	return s.Database.PatrolRun.Create().
		SetSiteID(pol.SiteID).
		SetPolicyID(pol.ID).
		SetGroupID(pol.GroupID).
		SetGroupName(pol.GroupName).
		SetAccountID(pol.AccountID).
		SetAccountName(pol.AccountName).
		SetTrigger("site_offline").
		SetVerdict("skipped_idle").
		SetEngine(pol.Engine).
		SetModel(pol.Model).
		SetSummary("站点 Gate 当前离线，跳过本轮巡检").
		SetCreatedAt(now).
		Save(ctx)
}

func executePatrolCycle(ctx context.Context, s *core.Server, pol *ent.PatrolPolicy, manual bool) (*ent.PatrolRun, error) {
	now := time.Now()
	if !isPatrolSiteOnline(ctx, s, pol.SiteID) {
		if manual {
			return nil, platform.Fail(http.StatusServiceUnavailable, "gate_offline")
		}
		return skipPatrolSiteOffline(ctx, s, pol, now)
	}

	var activeUsers int
	var winReqs int64
	if pol.TargetType == "account" {
		activeUsers, winReqs = ObserveAccountTraffic(ctx, s, pol.SiteID, pol.AccountID, pol.WindowMinutes)
	} else {
		activeUsers, winReqs = ObserveGroupTraffic(ctx, s, pol.SiteID, pol.GroupID, pol.WindowMinutes)
	}

	if !manual {
		// 1. 单日 Token 与美分预算熔断检查（仅查本站当策略当日有限行）
		loc := s.UsageZone()
		nowLocal := now.In(loc)
		dayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
		todayRuns, _ := s.Database.PatrolRun.Query().
			Where(patrolrun.SiteIDEQ(pol.SiteID), patrolrun.PolicyIDEQ(pol.ID), patrolrun.CreatedAtGTE(dayStart)).
			Select(patrolrun.FieldInputTokens, patrolrun.FieldOutputTokens, patrolrun.FieldEstimatedMicros).
			Limit(1000).
			All(ctx)
		var usedTokens, usedMicros int64
		for _, r := range todayRuns {
			usedTokens += r.InputTokens + r.OutputTokens
			usedMicros += r.EstimatedMicros
		}
		if (pol.DailyTokenLimit > 0 && usedTokens >= pol.DailyTokenLimit) ||
			(pol.DailyBudgetCents > 0 && usedMicros >= pol.DailyBudgetCents*10000) {
			nextDay := dayStart.AddDate(0, 0, 1).Unix()
			_, _ = pol.Update().SetNextCheckAt(nextDay).Save(ctx)
			return s.Database.PatrolRun.Create().
				SetSiteID(pol.SiteID).
				SetPolicyID(pol.ID).
				SetGroupID(pol.GroupID).
				SetGroupName(pol.GroupName).
				SetAccountID(pol.AccountID).
				SetAccountName(pol.AccountName).
				SetTrigger("budget_fuse").
				SetVerdict("skipped_idle").
				SetEngine(pol.Engine).
				SetModel(pol.Model).
				SetActiveUsers(activeUsers).
				SetWindowRequests(winReqs).
				SetSummary("已达当日巡检预算上限，自动熔断免检").
				SetCreatedAt(now).
				Save(ctx)
		}

		// 2. 在用门控检查（仅在开启 active_only 时按请求量/活跃度决定是否免检）
		if pol.ActiveOnly && activeUsers < pol.MinActiveUsers && winReqs < int64(pol.MinWindowRequests) {
			nextAt := now.Unix() + int64(pol.IntervalMinutes)*60
			_, _ = pol.Update().SetNextCheckAt(nextAt).Save(ctx)
			idleReason := fmt.Sprintf("近 %d 分钟仅 %d 次请求（阈值 %d），自动静默免检省 Token", pol.WindowMinutes, winReqs, pol.MinWindowRequests)
			return s.Database.PatrolRun.Create().
				SetSiteID(pol.SiteID).
				SetPolicyID(pol.ID).
				SetGroupID(pol.GroupID).
				SetGroupName(pol.GroupName).
				SetAccountID(pol.AccountID).
				SetAccountName(pol.AccountName).
				SetTrigger("idle_skip").
				SetVerdict("skipped_idle").
				SetEngine(pol.Engine).
				SetModel(pol.Model).
				SetActiveUsers(activeUsers).
				SetWindowRequests(winReqs).
				SetSummary(idleReason).
				SetCreatedAt(now).
				Save(ctx)
		}
	}

	// In the multi-site center + Gate architecture, active gateway probing runs on site Gate.
	nextAt := now.Unix() + int64(pol.RecheckMinutes)*60
	if nextAt <= now.Unix() {
		nextAt = now.Unix() + int64(pol.IntervalMinutes)*60
	}
	_, _ = pol.Update().SetNextCheckAt(nextAt).Save(ctx)

	trigger := "scheduled"
	if manual {
		trigger = "manual"
	}
	if pol.PatrolAPIKeyEnc == "" {
		if !manual {
			return s.Database.PatrolRun.Create().
				SetSiteID(pol.SiteID).
				SetPolicyID(pol.ID).
				SetGroupID(pol.GroupID).
				SetGroupName(pol.GroupName).
				SetAccountID(pol.AccountID).
				SetAccountName(pol.AccountName).
				SetTrigger(trigger).
				SetVerdict("failed").
				SetEngine(pol.Engine).
				SetModel(pol.Model).
				SetActiveUsers(activeUsers).
				SetWindowRequests(winReqs).
				SetSummary("缺少站点侧巡检密钥，主动探测已迁移至站点 Gate 执行").
				SetCreatedAt(now).
				Save(ctx)
		}
		return nil, platform.Fail(400, "operation_rejected")
	}
	return s.Database.PatrolRun.Create().
		SetSiteID(pol.SiteID).
		SetPolicyID(pol.ID).
		SetGroupID(pol.GroupID).
		SetGroupName(pol.GroupName).
		SetAccountID(pol.AccountID).
		SetAccountName(pol.AccountName).
		SetTrigger(trigger).
		SetVerdict("failed").
		SetEngine(pol.Engine).
		SetModel(pol.Model).
		SetActiveUsers(activeUsers).
		SetWindowRequests(winReqs).
		SetSummary("主动探测需在站点 Gate 本机执行，中控台不再直连上游网关").
		SetCreatedAt(now).
		Save(ctx)
}
