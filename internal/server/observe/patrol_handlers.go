package observe

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/probetemplate"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const builtinCandyTemplateName = "内置 · 糖果推理快检"

func ensureGroupPatrolKey(ctx context.Context, s *core.Server, adminToken string, pol *ent.PatrolPolicy) *ent.PatrolPolicy {
	if pol == nil || pol.PatrolAPIKey != "" || pol.TargetType == "account" || pol.GroupID < 1 || adminToken == "" {
		return pol
	}
	dailyUSD := float64(pol.DailyBudgetCents) / 100.0
	if dailyUSD <= 0 {
		dailyUSD = 2.0
	}
	created, err := platform.Upstream[mintedKeyWire](ctx, s.Upstream, "POST", "/keys", adminToken, "", "", map[string]any{
		"name":          fmt.Sprintf("panel-patrol-plan-%d-group-%d", pol.ID, pol.GroupID),
		"group_id":      pol.GroupID,
		"rate_limit_1d": dailyUSD,
	})
	if err != nil || strings.TrimSpace(created.Key) == "" {
		return pol
	}
	if updated, uErr := pol.Update().SetPatrolAPIKey(created.Key).SetUpdatedAt(time.Now().Unix()).Save(ctx); uErr == nil {
		return updated
	}
	return pol
}

func ensureBuiltinProbeTemplates(ctx context.Context, s *core.Server) {
	if s.Database == nil {
		return
	}
	n, err := s.Database.ProbeTemplate.Query().Count(ctx)
	if err != nil || n > 0 {
		return
	}
	now := time.Now().Unix()
	builtins := []struct {
		Name       string
		Protocol   string
		System     string
		Prompt     string
		MatchKind  string
		Expected   string
		MaxTokens  int
		Effort     string
	}{
		{
			Name:      builtinCandyTemplateName,
			Protocol:  "chat_completions",
			System:    "",
			Prompt:    defaultCandyPrompt,
			MatchKind: "exact_number",
			Expected:  "14",
			MaxTokens: 1024,
			Effort:    "",
		},
		{
			Name:      "内置 · 严格 JSON 格式遵从",
			Protocol:  "chat_completions",
			System:    "你是一个严格的格式校验器，只输出合法 JSON，不要包含 Markdown 代码块或任何解释。",
			Prompt:    `请输出一个 JSON 对象，仅包含两个字段：{"ok":true,"sum":42}，不要输出任何多余字符。`,
			MatchKind: "contains",
			Expected:  `"sum":42`,
			MaxTokens: 256,
			Effort:    "",
		},
		{
			Name:      "内置 · 逻辑推理与指令约束",
			Protocol:  "chat_completions",
			System:    "只输出最终结果，不要展示推理过程。",
			Prompt:    "有 3 个盒子分别贴着错误标签：苹果、橘子、混合。你只能从其中一个盒子拿出一个水果来确定三个盒子的真实内容，应该从贴着什么标签的盒子拿？只回答两个汉字。",
			MatchKind: "contains",
			Expected:  "混合",
			MaxTokens: 512,
			Effort:    "",
		},
	}
	for _, b := range builtins {
		_, _ = s.Database.ProbeTemplate.Create().
			SetName(b.Name).
			SetProtocol(b.Protocol).
			SetSystemPrompt(b.System).
			SetUserPrompt(b.Prompt).
			SetEffort(b.Effort).
			SetStream(true).
			SetMaxTokens(b.MaxTokens).
			SetMatchKind(b.MatchKind).
			SetExpected(b.Expected).
			SetMinReasoningTokens(0).
			SetMaxTtftMs(0).
			SetUpdatedAt(now).
			Save(ctx)
	}
}

type patrolPolicyInput struct {
	Name                string  `json:"name"`
	TargetType          string  `json:"target_type"` // group | account
	GroupID             int64   `json:"group_id"`
	GroupName           string  `json:"group_name"`
	AccountID           int64   `json:"account_id"`
	AccountName         string  `json:"account_name"`
	Platform            string  `json:"platform"`
	RateMultiplier      float64 `json:"rate_multiplier"`
	Enabled             bool    `json:"enabled"`
	PublicVisible       bool    `json:"public_visible"`
	ActiveOnly          *bool   `json:"active_only,omitempty"`
	Engine              string  `json:"engine"`
	TemplateID          *int64  `json:"template_id,omitempty"`
	Model               string  `json:"model"`
	Protocol            string  `json:"protocol"`
	Effort              string  `json:"effort,omitempty"`
	InspectorPreset     string  `json:"inspector_preset,omitempty"`
	PatrolAPIKey        *string `json:"patrol_api_key,omitempty"`
	WindowMinutes       int     `json:"window_minutes"`
	MinActiveUsers      int     `json:"min_active_users"`
	MinWindowRequests   int     `json:"min_window_requests"`
	PeakActiveUsers     int     `json:"peak_active_users"`
	IntervalMinutes     int     `json:"interval_minutes"`
	PeakIntervalMinutes int     `json:"peak_interval_minutes"`
	RecheckMinutes      int     `json:"recheck_minutes"`
	DailyTokenLimit     int64   `json:"daily_token_limit"`
	DailyBudgetCents    int64   `json:"daily_budget_cents"`
}

func validatePatrolPolicyInput(in *patrolPolicyInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) > 100 {
		return platform.Fail(400, "invalid_input")
	}
	if in.TargetType == "" {
		in.TargetType = "group"
	}
	if in.TargetType != "group" && in.TargetType != "account" {
		return platform.Fail(400, "invalid_input")
	}
	if in.TargetType == "group" && in.GroupID < 1 {
		return platform.Fail(400, "invalid_input")
	}
	if in.TargetType == "account" && in.AccountID < 1 {
		return platform.Fail(400, "invalid_input")
	}
	if in.WindowMinutes < 1 || in.WindowMinutes > 1440 ||
		in.IntervalMinutes < 1 || in.IntervalMinutes > 1440 ||
		in.PeakIntervalMinutes < 1 || in.RecheckMinutes < 1 ||
		in.MinActiveUsers < 0 || in.MinWindowRequests < 0 ||
		in.DailyTokenLimit < 0 || in.DailyBudgetCents < 0 {
		return platform.Fail(400, "invalid_input")
	}
	if in.Engine != "lmfpd" && in.Engine != "gpt-relay-inspector" && in.Engine != "template" && in.Engine != "custom" {
		return platform.Fail(400, "invalid_input")
	}
	if in.TargetType == "account" {
		// 账号级内部计划永不暴露到公开首页
		in.PublicVisible = false
	}
	return nil
}

func adminListPatrolPolicies(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
		if s.Database == nil {
			platform.WriteJSON(w, 200, []patrolPolicyView{})
			return nil
		}
		q := s.Database.PatrolPolicy.Query()
		if rawAcc := strings.TrimSpace(r.URL.Query().Get("account_id")); rawAcc != "" {
			aid, err := strconv.ParseInt(rawAcc, 10, 64)
			if err != nil || aid < 1 {
				return platform.Fail(400, "invalid_input")
			}
			q = q.Where(patrolpolicy.TargetTypeEQ("account"), patrolpolicy.AccountIDEQ(aid))
		}
		if rawGrp := strings.TrimSpace(r.URL.Query().Get("group_id")); rawGrp != "" {
			gid, err := strconv.ParseInt(rawGrp, 10, 64)
			if err != nil || gid < 1 {
				return platform.Fail(400, "invalid_input")
			}
			q = q.Where(patrolpolicy.TargetTypeEQ("group"), patrolpolicy.GroupIDEQ(gid))
		}
		rows, err := q.Order(ent.Asc(patrolpolicy.FieldID)).All(r.Context())
		if err != nil {
			return err
		}
		out := make([]patrolPolicyView, 0, len(rows))
		for _, row := range rows {
			out = append(out, projectPatrolPolicy(row))
		}
		platform.WriteJSON(w, 200, out)
		return nil
	}
}

func adminCreatePatrolPolicy(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		input, err := platform.DecodeBody[patrolPolicyInput](r)
		if err != nil {
			return platform.Fail(400, "invalid_input")
		}
		if err := validatePatrolPolicyInput(&input); err != nil {
			return err
		}
		activeOnly := true
		if input.ActiveOnly != nil {
			activeOnly = *input.ActiveOnly
		}
		now := time.Now().Unix()
		nextAt := now + 60
		if !input.Enabled {
			nextAt = now + int64(input.IntervalMinutes)*60
		}
		create := s.Database.PatrolPolicy.Create().
			SetName(input.Name).
			SetTargetType(input.TargetType).
			SetGroupID(input.GroupID).
			SetGroupName(input.GroupName).
			SetAccountID(input.AccountID).
			SetAccountName(input.AccountName).
			SetPlatform(input.Platform).
			SetRateMultiplier(max(0, input.RateMultiplier)).
			SetEnabled(input.Enabled).
			SetPublicVisible(input.PublicVisible).
			SetActiveOnly(activeOnly).
			SetEngine(input.Engine).
			SetNillableTemplateID(input.TemplateID).
			SetModel(input.Model).
			SetProtocol(platform.FirstNonEmpty(input.Protocol, "responses")).
			SetEffort(input.Effort).
			SetInspectorPreset(platform.FirstNonEmpty(input.InspectorPreset, "fast")).
			SetWindowMinutes(input.WindowMinutes).
			SetMinActiveUsers(input.MinActiveUsers).
			SetMinWindowRequests(input.MinWindowRequests).
			SetPeakActiveUsers(max(input.MinActiveUsers, input.PeakActiveUsers)).
			SetIntervalMinutes(input.IntervalMinutes).
			SetPeakIntervalMinutes(input.PeakIntervalMinutes).
			SetRecheckMinutes(input.RecheckMinutes).
			SetDailyTokenLimit(input.DailyTokenLimit).
			SetDailyBudgetCents(input.DailyBudgetCents).
			SetNextCheckAt(nextAt).
			SetUpdatedAt(now)
		if input.PatrolAPIKey != nil {
			create.SetPatrolAPIKey(*input.PatrolAPIKey)
		}
		saved, sErr := create.Save(r.Context())
		if sErr != nil {
			return sErr
		}
		saved = ensureGroupPatrolKey(r.Context(), s, a.Tokens.Access, saved)
		platform.WriteJSON(w, 201, projectPatrolPolicy(saved))
		return nil
	}
}

func adminUpdatePatrolPolicy(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[patrolPolicyInput](r)
		if err != nil {
			return platform.Fail(400, "invalid_input")
		}
		if err := validatePatrolPolicyInput(&input); err != nil {
			return err
		}
		existing, qErr := s.Database.PatrolPolicy.Get(r.Context(), int(id))
		if ent.IsNotFound(qErr) {
			return platform.Fail(404, "not_found")
		}
		if qErr != nil {
			return qErr
		}
		activeOnly := existing.ActiveOnly
		if input.ActiveOnly != nil {
			activeOnly = *input.ActiveOnly
		}
		now := time.Now().Unix()
		upd := existing.Update().
			SetName(input.Name).
			SetTargetType(input.TargetType).
			SetGroupID(input.GroupID).
			SetGroupName(input.GroupName).
			SetAccountID(input.AccountID).
			SetAccountName(input.AccountName).
			SetPlatform(input.Platform).
			SetRateMultiplier(max(0, input.RateMultiplier)).
			SetEnabled(input.Enabled).
			SetPublicVisible(input.PublicVisible).
			SetActiveOnly(activeOnly).
			SetEngine(input.Engine).
			ClearTemplateID().
			SetNillableTemplateID(input.TemplateID).
			SetModel(input.Model).
			SetProtocol(platform.FirstNonEmpty(input.Protocol, "responses")).
			SetEffort(input.Effort).
			SetInspectorPreset(platform.FirstNonEmpty(input.InspectorPreset, "fast")).
			SetWindowMinutes(input.WindowMinutes).
			SetMinActiveUsers(input.MinActiveUsers).
			SetMinWindowRequests(input.MinWindowRequests).
			SetPeakActiveUsers(max(input.MinActiveUsers, input.PeakActiveUsers)).
			SetIntervalMinutes(input.IntervalMinutes).
			SetPeakIntervalMinutes(input.PeakIntervalMinutes).
			SetRecheckMinutes(input.RecheckMinutes).
			SetDailyTokenLimit(input.DailyTokenLimit).
			SetDailyBudgetCents(input.DailyBudgetCents).
			SetUpdatedAt(now)
		if input.PatrolAPIKey != nil {
			upd.SetPatrolAPIKey(*input.PatrolAPIKey)
		}
		saved, sErr := upd.Save(r.Context())
		if sErr != nil {
			return sErr
		}
		saved = ensureGroupPatrolKey(r.Context(), s, a.Tokens.Access, saved)
		platform.WriteJSON(w, 200, projectPatrolPolicy(saved))
		return nil
	}
}

func adminDeletePatrolPolicy(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		err = s.Database.PatrolPolicy.DeleteOneID(int(id)).Exec(r.Context())
		if ent.IsNotFound(err) {
			return platform.Fail(404, "not_found")
		}
		return platform.Send(w, 200, struct{}{}, err)
	}
}

func adminMintPatrolPolicyKey(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		pol, err := s.Database.PatrolPolicy.Get(r.Context(), int(id))
		if err != nil {
			return platform.Fail(404, "not_found")
		}
		if pol.TargetType == "account" || pol.GroupID < 1 {
			return platform.Fail(400, "operation_rejected")
		}
		dailyUSD := float64(pol.DailyBudgetCents) / 100.0
		if dailyUSD <= 0 {
			dailyUSD = 2.0
		}
		created, err := platform.Upstream[mintedKeyWire](r.Context(), s.Upstream, "POST", "/keys", a.Tokens.Access, "", "", map[string]any{
			"name":          fmt.Sprintf("panel-patrol-plan-%d-group-%d", pol.ID, pol.GroupID),
			"group_id":      pol.GroupID,
			"rate_limit_1d": dailyUSD,
		})
		if err != nil || created.Key == "" {
			if err == nil {
				err = platform.Fail(502, "invalid_upstream")
			}
			return err
		}
		saved, err := pol.Update().SetPatrolAPIKey(created.Key).SetUpdatedAt(time.Now().Unix()).Save(r.Context())
		if err != nil {
			return err
		}
		platform.WriteJSON(w, 200, projectPatrolPolicy(saved))
		return nil
	}
}

func adminTriggerPatrolNow(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		pol, err := s.Database.PatrolPolicy.Get(r.Context(), int(id))
		if err != nil {
			return platform.Fail(404, "not_found")
		}
		pol = ensureGroupPatrolKey(r.Context(), s, a.Tokens.Access, pol)
		run, err := executePatrolCycle(r.Context(), s, pol, true, a.Tokens.Access)
		if err != nil {
			return err
		}
		platform.WriteJSON(w, 200, projectPatrolRunDetail(run, true))
		return nil
	}
}

func adminListProbeTemplates(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
		if s.Database == nil {
			platform.WriteJSON(w, 200, []probeTemplateView{})
			return nil
		}
		ensureBuiltinProbeTemplates(r.Context(), s)
		rows, err := s.Database.ProbeTemplate.Query().Order(ent.Desc(probetemplate.FieldUpdatedAt)).All(r.Context())
		if err != nil {
			return err
		}
		out := make([]probeTemplateView, 0, len(rows))
		for _, row := range rows {
			out = append(out, projectProbeTemplate(row))
		}
		platform.WriteJSON(w, 200, out)
		return nil
	}
}

func adminCreateProbeTemplate(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		in, err := platform.DecodeBody[probeTemplateView](r)
		if err != nil || in.Name == "" || in.UserPrompt == "" || len(in.Name) > 100 || len(in.UserPrompt) > 12000 {
			return platform.Fail(400, "invalid_input")
		}
		maxTok := in.MaxTokens
		if maxTok < 32 || maxTok > 16384 {
			maxTok = 2048
		}
		saved, err := s.Database.ProbeTemplate.Create().
			SetName(in.Name).
			SetProtocol(platform.FirstNonEmpty(in.Protocol, "chat_completions")).
			SetSystemPrompt(in.SystemPrompt).
			SetUserPrompt(in.UserPrompt).
			SetEffort(in.Effort).
			SetStream(in.Stream).
			SetMaxTokens(maxTok).
			SetMatchKind(platform.FirstNonEmpty(in.MatchKind, "contains")).
			SetExpected(in.Expected).
			SetMinReasoningTokens(max(0, in.MinReasoningTokens)).
			SetMaxTtftMs(max(0, in.MaxTTFTMs)).
			SetUpdatedAt(time.Now().Unix()).
			Save(r.Context())
		if err != nil {
			return err
		}
		platform.WriteJSON(w, 201, projectProbeTemplate(saved))
		return nil
	}
}

func adminUpdateProbeTemplate(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		in, err := platform.DecodeBody[probeTemplateView](r)
		if err != nil || in.Name == "" || in.UserPrompt == "" {
			return platform.Fail(400, "invalid_input")
		}
		maxTok := in.MaxTokens
		if maxTok < 32 || maxTok > 16384 {
			maxTok = 2048
		}
		saved, err := s.Database.ProbeTemplate.UpdateOneID(int(id)).
			SetName(in.Name).
			SetProtocol(platform.FirstNonEmpty(in.Protocol, "chat_completions")).
			SetSystemPrompt(in.SystemPrompt).
			SetUserPrompt(in.UserPrompt).
			SetEffort(in.Effort).
			SetStream(in.Stream).
			SetMaxTokens(maxTok).
			SetMatchKind(platform.FirstNonEmpty(in.MatchKind, "contains")).
			SetExpected(in.Expected).
			SetMinReasoningTokens(max(0, in.MinReasoningTokens)).
			SetMaxTtftMs(max(0, in.MaxTTFTMs)).
			SetUpdatedAt(time.Now().Unix()).
			Save(r.Context())
		if err != nil {
			return platform.Fail(404, "not_found")
		}
		platform.WriteJSON(w, 200, projectProbeTemplate(saved))
		return nil
	}
}

func adminDeleteProbeTemplate(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, _ core.SessionAuth) error {
		if s.Database == nil {
			return platform.Fail(503, "service_unavailable")
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		err = s.Database.ProbeTemplate.DeleteOneID(int(id)).Exec(r.Context())
		if err != nil {
			return platform.Fail(404, "not_found")
		}
		platform.WriteJSON(w, 200, struct{}{})
		return nil
	}
}
