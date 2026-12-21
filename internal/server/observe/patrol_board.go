package observe

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type patrolBarItem struct {
	ID                int64    `json:"id"`
	Verdict           string   `json:"verdict"` // ok | degraded | failed | skipped_idle
	Trigger           string   `json:"trigger,omitempty"`
	Model             string   `json:"model,omitempty"`
	DurationMs        int64    `json:"duration_ms"`
	Tokens            int64    `json:"tokens"`
	CreatedAt         string   `json:"created_at"`
	Summary           string   `json:"summary,omitempty"`
	ReplyExcerpt      string   `json:"reply_excerpt,omitempty"`
	Confidence        *float64 `json:"confidence,omitempty"`
	RoutedAccountID   *int64   `json:"routed_account_id,omitempty"`
	RoutedAccountName string   `json:"routed_account_name,omitempty"`
}

type patrolGroupBoardRow struct {
	PolicyID         int64                    `json:"policy_id"`
	SiteKey          string                   `json:"site_key"`
	SiteName         string                   `json:"site_name"`
	SiteOnline       bool                     `json:"site_online"`
	PlanName         string                   `json:"plan_name,omitempty"`
	TargetType       string                   `json:"target_type"`
	GroupID          int64                    `json:"group_id"`
	GroupName        string                   `json:"group_name"`
	AccountID        int64                    `json:"account_id,omitempty"`
	AccountName      string                   `json:"account_name,omitempty"`
	Platform         string                   `json:"platform"`
	RateMultiplier   float64                  `json:"rate_multiplier"`
	Engine           string                   `json:"engine"`
	Model            string                   `json:"model"`
	Effort           string                   `json:"effort,omitempty"`
	Enabled          bool                     `json:"enabled"`
	PublicVisible    bool                     `json:"public_visible"`
	ActiveOnly       bool                     `json:"active_only"`
	LatestVerdict    string                   `json:"latest_verdict"`
	HealthyRate      *float64                 `json:"healthy_rate"`
	ValidCount       int                      `json:"valid_count"`
	HealthyCount     int                      `json:"healthy_count"`
	FailedCount      int                      `json:"failed_count"`
	LatestMs         *int64                   `json:"latest_duration_ms"`
	LatestTokens     *int64                   `json:"latest_tokens"`
	LatestAt         string                   `json:"latest_at,omitempty"`
	LatestRunID      *int64                   `json:"latest_run_id,omitempty"`
	NextCheckAt      int64                    `json:"next_check_at"`
	MinActiveUsers   int                      `json:"min_active_users"`
	WindowMinutes    int                      `json:"window_minutes"`
	IntervalMin      int                      `json:"interval_minutes"`
	Bars             []patrolBarItem          `json:"bars"`
	AccountBreakdown []patrolAccountBreakdown `json:"account_breakdown,omitempty"`
}

type patrolBoardOverview struct {
	Enabled             bool                  `json:"enabled"`
	SyncedAt            string                `json:"synced_at"`
	NextCountdownSec    int64                 `json:"next_countdown_sec"`
	GroupCount          int                   `json:"group_count"`
	HealthyGroups       int                   `json:"healthy_groups"`
	DegradedGroups      int                   `json:"degraded_groups"`
	FailedGroups        int                   `json:"failed_groups"`
	IdleGroups          int                   `json:"idle_groups"`
	OverallHealthyRate  *float64              `json:"overall_healthy_rate"`
	TotalValidRuns      int                   `json:"total_valid_runs"`
	TotalHealthyRuns    int                   `json:"total_healthy_runs"`
	TotalFailedRuns     int                   `json:"total_failed_runs"`
	AvgDurationMs       *int64                `json:"avg_duration_ms"`
	RecentTokens        int64                 `json:"recent_tokens"`
	IdleSkippedToday    int                   `json:"idle_skipped_today"`
	EstimatedSavedToken int64                 `json:"estimated_saved_tokens"`
	Groups              []patrolGroupBoardRow `json:"groups"`
}

type patrolRunDetailView struct {
	ID                int64    `json:"id"`
	SiteKey           string   `json:"site_key"`
	SiteName          string   `json:"site_name"`
	GroupName         string   `json:"group_name"`
	Trigger           string   `json:"trigger"`
	Verdict           string   `json:"verdict"`
	Engine            string   `json:"engine"`
	Model             string   `json:"model"`
	Effort            string   `json:"effort,omitempty"`
	ActiveUsers       int      `json:"active_users"`
	WindowRequests    int64    `json:"window_requests"`
	DurationMs        int64    `json:"duration_ms"`
	TTFTMs            int64    `json:"ttft_ms"`
	InputTokens       int64    `json:"input_tokens"`
	OutputTokens      int64    `json:"output_tokens"`
	ReasoningTokens   int64    `json:"reasoning_tokens"`
	CachedTokens      int64    `json:"cached_tokens"`
	EstimatedMicros   int64    `json:"estimated_micros"`
	Confidence        *float64 `json:"confidence,omitempty"`
	PredictedModel    string   `json:"predicted_model,omitempty"`
	Summary           string   `json:"summary"`
	ReplyExcerpt      string   `json:"reply_excerpt,omitempty"`
	CreatedAt         string   `json:"created_at"`
	RoutedAccountID   *int64   `json:"routed_account_id,omitempty"`
	RoutedAccountName string   `json:"routed_account_name,omitempty"`
}

type patrolPolicyView struct {
	ID                  int64   `json:"id"`
	SiteKey             string  `json:"site_key"`
	Name                string  `json:"name"`
	TargetType          string  `json:"target_type"`
	GroupID             int64   `json:"group_id"`
	GroupName           string  `json:"group_name"`
	AccountID           int64   `json:"account_id"`
	AccountName         string  `json:"account_name"`
	Platform            string  `json:"platform"`
	RateMultiplier      float64 `json:"rate_multiplier"`
	Enabled             bool    `json:"enabled"`
	PublicVisible       bool    `json:"public_visible"`
	ActiveOnly          bool    `json:"active_only"`
	Engine              string  `json:"engine"`
	TemplateID          *int64  `json:"template_id,omitempty"`
	Model               string  `json:"model"`
	Protocol            string  `json:"protocol"`
	Effort              string  `json:"effort"`
	InspectorPreset     string  `json:"inspector_preset"`
	HasPatrolKey        bool    `json:"has_patrol_key"`
	PatrolKeyMask       string  `json:"patrol_key_mask"`
	WindowMinutes       int     `json:"window_minutes"`
	MinActiveUsers      int     `json:"min_active_users"`
	MinWindowRequests   int     `json:"min_window_requests"`
	PeakActiveUsers     int     `json:"peak_active_users"`
	IntervalMinutes     int     `json:"interval_minutes"`
	PeakIntervalMinutes int     `json:"peak_interval_minutes"`
	RecheckMinutes      int     `json:"recheck_minutes"`
	DailyTokenLimit     int64   `json:"daily_token_limit"`
	DailyBudgetCents    int64   `json:"daily_budget_cents"`
	NextCheckAt         int64   `json:"next_check_at"`
}

type probeTemplateView struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Protocol           string `json:"protocol"`
	SystemPrompt       string `json:"system_prompt"`
	UserPrompt         string `json:"user_prompt"`
	Effort             string `json:"effort"`
	Stream             bool   `json:"stream"`
	MaxTokens          int    `json:"max_tokens"`
	MatchKind          string `json:"match_kind"`
	Expected           string `json:"expected"`
	MinReasoningTokens int64  `json:"min_reasoning_tokens"`
	MaxTTFTMs          int64  `json:"max_ttft_ms"`
}

func projectPatrolPolicy(s *core.Server, row *ent.PatrolPolicy, siteKey string) patrolPolicyView {
	targetType := row.TargetType
	if targetType != "account" {
		targetType = "group"
	}
	hasKey, keyMask := maskPatrolAPIKey(s, row.SiteID, row.PatrolAPIKeyEnc)
	return patrolPolicyView{
		ID:                  int64(row.ID),
		SiteKey:             siteKey,
		Name:                row.Name,
		TargetType:          targetType,
		GroupID:             row.GroupID,
		GroupName:           row.GroupName,
		AccountID:           row.AccountID,
		AccountName:         row.AccountName,
		Platform:            row.Platform,
		RateMultiplier:      row.RateMultiplier,
		Enabled:             row.Enabled,
		PublicVisible:       row.PublicVisible,
		ActiveOnly:          row.ActiveOnly,
		Engine:              row.Engine,
		TemplateID:          row.TemplateID,
		Model:               row.Model,
		Protocol:            row.Protocol,
		Effort:              row.Effort,
		InspectorPreset:     row.InspectorPreset,
		HasPatrolKey:        hasKey,
		PatrolKeyMask:       keyMask,
		WindowMinutes:       row.WindowMinutes,
		MinActiveUsers:      row.MinActiveUsers,
		MinWindowRequests:   row.MinWindowRequests,
		PeakActiveUsers:     row.PeakActiveUsers,
		IntervalMinutes:     row.IntervalMinutes,
		PeakIntervalMinutes: row.PeakIntervalMinutes,
		RecheckMinutes:      row.RecheckMinutes,
		DailyTokenLimit:     row.DailyTokenLimit,
		DailyBudgetCents:    row.DailyBudgetCents,
		NextCheckAt:         row.NextCheckAt,
	}
}

func projectProbeTemplate(row *ent.ProbeTemplate) probeTemplateView {
	return probeTemplateView{
		ID:                 int64(row.ID),
		Name:               row.Name,
		Protocol:           row.Protocol,
		SystemPrompt:       row.SystemPrompt,
		UserPrompt:         row.UserPrompt,
		Effort:             row.Effort,
		Stream:             row.Stream,
		MaxTokens:          row.MaxTokens,
		MatchKind:          row.MatchKind,
		Expected:           row.Expected,
		MinReasoningTokens: row.MinReasoningTokens,
		MaxTTFTMs:          row.MaxTtftMs,
	}
}

func projectPatrolRunDetail(row *ent.PatrolRun, siteKey, siteName string, admin bool) patrolRunDetailView {
	view := patrolRunDetailView{
		ID:              int64(row.ID),
		SiteKey:         siteKey,
		SiteName:        siteName,
		GroupName:       row.GroupName,
		Trigger:         row.Trigger,
		Verdict:         row.Verdict,
		Engine:          row.Engine,
		Model:           row.Model,
		Effort:          row.Effort,
		ActiveUsers:     row.ActiveUsers,
		WindowRequests:  row.WindowRequests,
		DurationMs:      row.DurationMs,
		TTFTMs:          row.TtftMs,
		InputTokens:     row.InputTokens,
		OutputTokens:    row.OutputTokens,
		ReasoningTokens: row.ReasoningTokens,
		CachedTokens:    row.CachedTokens,
		EstimatedMicros: row.EstimatedMicros,
		Confidence:      row.Confidence,
		PredictedModel:  row.PredictedModel,
		Summary:         row.Summary,
		ReplyExcerpt:    row.ReplyExcerpt,
		CreatedAt:       row.CreatedAt.UTC().Format(time.RFC3339),
	}
	if admin && row.AccountID > 0 {
		id := row.AccountID
		view.RoutedAccountID = &id
		view.RoutedAccountName = row.AccountName
		if view.RoutedAccountName == "" {
			view.RoutedAccountName = fmt.Sprintf("上游账号 %d", id)
		}
	}
	return view
}

func buildPatrolBoard(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, publicOnly bool) (patrolBoardOverview, error) {
	enabled, _, _, _, _ := s.PatrolVisibility()
	now := time.Now().UTC()
	board := patrolBoardOverview{
		Enabled:  enabled,
		SyncedAt: now.Format(time.RFC3339),
		Groups:   []patrolGroupBoardRow{},
	}
	if s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return board, nil
	}
	q := s.Database.PatrolPolicy.Query()
	if !allSites {
		q = q.Where(patrolpolicy.SiteIDIn(siteIDs...))
	}
	if publicOnly {
		q = q.Where(patrolpolicy.EnabledEQ(true), patrolpolicy.PublicVisibleEQ(true), patrolpolicy.TargetTypeEQ("group"))
	}
	policies, err := q.Order(ent.Asc(patrolpolicy.FieldSiteID), ent.Asc(patrolpolicy.FieldID)).All(ctx)
	if err != nil {
		return board, err
	}

	siteIDSet := make(map[int64]struct{}, len(policies))
	policySiteIDs := make([]int64, 0, len(policies))
	for _, pol := range policies {
		if _, ok := siteIDSet[pol.SiteID]; !ok {
			siteIDSet[pol.SiteID] = struct{}{}
			policySiteIDs = append(policySiteIDs, pol.SiteID)
		}
	}
	siteMeta := lookupSiteMetaByIDs(ctx, s.Database, policySiteIDs)
	siteOnline := make(map[int64]bool, len(policySiteIDs))
	for _, sid := range policySiteIDs {
		if s.GateHub == nil {
			siteOnline[sid] = false
			continue
		}
		online, oErr := s.GateHub.IsSiteOnline(ctx, sid)
		siteOnline[sid] = oErr == nil && online
	}

	loc := s.UsageZone()
	nowLocal := now.In(loc)
	dayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
	skipQ := s.Database.PatrolRun.Query().
		Where(patrolrun.CreatedAtGTE(dayStart), patrolrun.VerdictEQ("skipped_idle"))
	if !allSites {
		skipQ = skipQ.Where(patrolrun.SiteIDIn(siteIDs...))
	}
	if skippedToday, cErr := skipQ.Count(ctx); cErr == nil {
		board.IdleSkippedToday = skippedToday
		board.EstimatedSavedToken = int64(skippedToday) * 4200
	}

	admin := !publicOnly
	var durSum int64
	var durCount int64
	var minNext int64
	for _, pol := range policies {
		runs, rErr := s.Database.PatrolRun.Query().
			Where(patrolrun.SiteIDEQ(pol.SiteID), patrolrun.PolicyIDEQ(pol.ID)).
			Order(ent.Desc(patrolrun.FieldCreatedAt), ent.Desc(patrolrun.FieldID)).
			Limit(60).
			All(ctx)
		if rErr != nil {
			continue
		}
		if len(runs) == 0 && pol.TargetType != "account" && pol.GroupID > 0 {
			if fallback, fErr := s.Database.PatrolRun.Query().
				Where(patrolrun.SiteIDEQ(pol.SiteID), patrolrun.GroupIDEQ(pol.GroupID), patrolrun.PolicyIDIsNil()).
				Order(ent.Desc(patrolrun.FieldCreatedAt), ent.Desc(patrolrun.FieldID)).
				Limit(60).
				All(ctx); fErr == nil {
				runs = fallback
			}
		}
		bars := make([]patrolBarItem, 0, len(runs))
		validCnt, okCnt, failCnt := 0, 0, 0
		latestVerdict := "unknown"
		var latestMs, latestTok *int64
		var latestRunID *int64
		latestAt := ""
		for i := len(runs) - 1; i >= 0; i-- {
			r := runs[i]
			tokTotal := r.InputTokens + r.OutputTokens
			bar := patrolBarItem{
				ID:           int64(r.ID),
				Verdict:      r.Verdict,
				Trigger:      r.Trigger,
				Model:        r.Model,
				DurationMs:   r.DurationMs,
				Tokens:       tokTotal,
				CreatedAt:    r.CreatedAt.UTC().Format(time.RFC3339),
				Summary:      r.Summary,
				ReplyExcerpt: r.ReplyExcerpt,
				Confidence:   r.Confidence,
			}
			if admin && r.AccountID > 0 {
				id := r.AccountID
				bar.RoutedAccountID = &id
				bar.RoutedAccountName = r.AccountName
				if bar.RoutedAccountName == "" {
					bar.RoutedAccountName = fmt.Sprintf("上游账号 %d", id)
				}
			}
			bars = append(bars, bar)
			board.RecentTokens += tokTotal
			switch r.Verdict {
			case "ok":
				validCnt++
				okCnt++
			case "degraded":
				validCnt++
			case "failed":
				failCnt++
			}
		}
		if len(runs) > 0 {
			head := runs[0]
			latestVerdict = head.Verdict
			latestAt = head.CreatedAt.UTC().Format(time.RFC3339)
			idCopy := int64(head.ID)
			latestRunID = &idCopy
			for _, r := range runs {
				if r.Verdict == "ok" || r.Verdict == "degraded" {
					ms := r.DurationMs
					tok := r.InputTokens + r.OutputTokens
					latestMs = &ms
					latestTok = &tok
					durSum += ms
					durCount++
					break
				}
			}
		}
		var rate *float64
		if validCnt > 0 {
			val := (float64(okCnt) / float64(validCnt)) * 100
			rate = &val
		}
		board.TotalValidRuns += validCnt
		board.TotalHealthyRuns += okCnt
		board.TotalFailedRuns += failCnt
		switch latestVerdict {
		case "ok":
			board.HealthyGroups++
		case "degraded":
			board.DegradedGroups++
		case "failed":
			board.FailedGroups++
		default:
			board.IdleGroups++
		}
		if pol.Enabled && pol.NextCheckAt > now.Unix() && (minNext == 0 || pol.NextCheckAt < minNext) {
			minNext = pol.NextCheckAt
		}
		targetType := pol.TargetType
		if targetType != "account" {
			targetType = "group"
		}
		displayName := pol.Name
		if displayName == "" {
			if targetType == "account" {
				displayName = pol.AccountName
			} else {
				displayName = pol.GroupName
			}
		}
		meta := siteMeta[pol.SiteID]
		row := patrolGroupBoardRow{
			PolicyID:       int64(pol.ID),
			SiteKey:        meta.Key,
			SiteName:       meta.Name,
			SiteOnline:     siteOnline[pol.SiteID],
			PlanName:       displayName,
			TargetType:     targetType,
			GroupID:        pol.GroupID,
			GroupName:      pol.GroupName,
			Platform:       pol.Platform,
			RateMultiplier: pol.RateMultiplier,
			Engine:         pol.Engine,
			Model:          pol.Model,
			Effort:         pol.Effort,
			Enabled:        pol.Enabled,
			PublicVisible:  pol.PublicVisible,
			ActiveOnly:     pol.ActiveOnly,
			LatestVerdict:  latestVerdict,
			HealthyRate:    rate,
			ValidCount:     validCnt,
			HealthyCount:   okCnt,
			FailedCount:    failCnt,
			LatestMs:       latestMs,
			LatestTokens:   latestTok,
			LatestAt:       latestAt,
			LatestRunID:    latestRunID,
			NextCheckAt:    pol.NextCheckAt,
			MinActiveUsers: pol.MinActiveUsers,
			WindowMinutes:  pol.WindowMinutes,
			IntervalMin:    pol.IntervalMinutes,
			Bars:           bars,
		}
		if admin {
			row.AccountID = pol.AccountID
			row.AccountName = pol.AccountName
			row.AccountBreakdown = buildPatrolAccountBreakdown(runs)
		}
		board.Groups = append(board.Groups, row)
	}
	board.GroupCount = len(board.Groups)
	if board.TotalValidRuns > 0 {
		v := (float64(board.TotalHealthyRuns) / float64(board.TotalValidRuns)) * 100
		board.OverallHealthyRate = &v
	}
	if durCount > 0 {
		avg := durSum / durCount
		board.AvgDurationMs = &avg
	}
	if minNext > now.Unix() {
		board.NextCountdownSec = minNext - now.Unix()
	}
	return board, nil
}

func adminPatrolBoard(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if !platform.CanAny(a.Operator, platform.ActionPoolRead) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		q := r.URL.Query()
		explicitSite := q.Has("site_key") || q.Has("site") || q.Has("site_id")
		allSites, siteIDs, err := resolvePatrolReadScope(r.Context(), s, r, a.Operator)
		if err != nil {
			return err
		}
		if explicitSite && !s.IsStandalone() && len(siteIDs) == 1 {
			if s.GateHub == nil {
				return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			online, oErr := s.GateHub.IsSiteOnline(r.Context(), siteIDs[0])
			if oErr != nil {
				if errors.Is(oErr, gatehub.ErrSiteNotFound) {
					return platform.Fail(http.StatusNotFound, "not_found")
				}
				if errors.Is(oErr, gatehub.ErrGateOffline) {
					return platform.Fail(http.StatusServiceUnavailable, "gate_offline")
				}
				return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			if !online {
				return platform.Fail(http.StatusServiceUnavailable, "gate_offline")
			}
		}
		board, err := buildPatrolBoard(s, r.Context(), allSites, siteIDs, false)
		return platform.Send(w, http.StatusOK, board, err)
	}
}

func adminPatrolRunDetail(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if !platform.CanAny(a.Operator, platform.ActionPoolRead) {
			return platform.Fail(http.StatusForbidden, "not_allowed")
		}
		if s.Database == nil {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		q := r.URL.Query()
		if q.Has("site") || q.Has("site_id") {
			return platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
		}
		var filterSiteID int64
		if q.Has("site_key") || s.IsStandalone() {
			sid, sErr := s.ResolveSiteID(r.Context(), r, a.Operator)
			if sErr != nil {
				return sErr
			}
			if err := platform.CheckAccess(a.Operator, platform.ActionPoolRead, sid); err != nil {
				return err
			}
			filterSiteID = sid
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		run, err := s.Database.PatrolRun.Get(r.Context(), int(id))
		if err != nil {
			return platform.Fail(http.StatusNotFound, "not_found")
		}
		if filterSiteID > 0 {
			if run.SiteID != filterSiteID {
				return platform.Fail(http.StatusNotFound, "not_found")
			}
		} else if err := platform.CheckAccess(a.Operator, platform.ActionPoolRead, run.SiteID); err != nil {
			return err
		}
		meta := lookupSiteMetaByIDs(r.Context(), s.Database, []int64{run.SiteID})[run.SiteID]
		platform.WriteJSON(w, http.StatusOK, projectPatrolRunDetail(run, meta.Key, meta.Name, true))
		return nil
	}
}
