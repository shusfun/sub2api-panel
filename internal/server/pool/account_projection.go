package pool

import (
	"encoding/json"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func projectAccountExtra(e AccountExtraWire) *AccountExtraView {
	if e.WindowCostLimitMicros == nil && e.WindowCostStickyReserveMicros == nil &&
		e.DailyQuotaMicros == nil && e.TotalQuotaMicros == nil &&
		e.MaxSessions == nil && e.RPMLimit == nil &&
		!e.CodexCLIOnly && !e.TLSFingerprint && e.TLSProfileID == nil && !e.InterceptWarmup &&
		len(e.ModelAllowlist) == 0 && e.UpstreamBillingGroupSync == nil {
		return nil
	}
	return &AccountExtraView{
		WindowCostLimitMicros:         e.WindowCostLimitMicros,
		WindowCostStickyReserveMicros: e.WindowCostStickyReserveMicros,
		DailyQuotaMicros:              e.DailyQuotaMicros,
		TotalQuotaMicros:              e.TotalQuotaMicros,
		MaxSessions:                   e.MaxSessions,
		RPMLimit:                      e.RPMLimit,
		CodexCLIOnly:                  e.CodexCLIOnly,
		TLSFingerprint:                e.TLSFingerprint,
		TLSProfileID:                  e.TLSProfileID,
		InterceptWarmup:               e.InterceptWarmup,
		ModelAllowlist:                e.ModelAllowlist,
		UpstreamBillingGroupSync:      e.UpstreamBillingGroupSync,
	}
}

func projectExtraBalance(plat string, extra AccountExtraWire) *core.AccountBalanceView {
	project := func(bal *int64, cur string, avail *bool, items []core.AccountBalanceItem) *core.AccountBalanceView {
		if bal == nil && len(items) == 0 {
			return nil
		}
		out := &core.AccountBalanceView{Currency: strings.ToUpper(strings.TrimSpace(cur)), Available: avail}
		if out.Currency == "" {
			out.Currency = "CNY"
		}
		if bal != nil {
			out.BalanceMicros = *bal
		} else if len(items) > 0 {
			out.BalanceMicros = items[0].BalanceMicros
			if items[0].Currency != "" {
				out.Currency = strings.ToUpper(strings.TrimSpace(items[0].Currency))
			}
		}
		if len(items) > 0 {
			clean := make([]core.AccountBalanceItem, 0, len(items))
			for _, item := range items {
				c := strings.ToUpper(strings.TrimSpace(item.Currency))
				if c == "" {
					c = out.Currency
				}
				clean = append(clean, core.AccountBalanceItem{Currency: c, BalanceMicros: item.BalanceMicros})
			}
			out.Balances = clean
		}
		return out
	}
	switch plat {
	case "deepseek":
		return project(extra.DeepseekBalanceMicros, extra.DeepseekCurrency, extra.DeepseekAvailable, extra.DeepseekBalances)
	case "kimi":
		return project(extra.KimiBalanceMicros, extra.KimiCurrency, extra.KimiAvailable, extra.KimiBalances)
	default:
		return nil
	}
}

func redactAccountError(a AccountDetailWire) (code, kind string) {
	code = strings.TrimSpace(a.LastErrorCode)
	kind = strings.TrimSpace(a.LastErrorKind)
	if code == "" && kind == "" && a.ErrorMessage != nil && strings.TrimSpace(*a.ErrorMessage) != "" {
		msg := strings.ToLower(*a.ErrorMessage)
		switch {
		case strings.Contains(msg, "429") || strings.Contains(msg, "rate limit"):
			code, kind = "429", "rate_limit"
		case strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized") || strings.Contains(msg, "invalid_api_key"):
			code, kind = "401", "auth_failed"
		case strings.Contains(msg, "403") || strings.Contains(msg, "forbidden"):
			code, kind = "403", "forbidden"
		case strings.Contains(msg, "529") || strings.Contains(msg, "overload"):
			code, kind = "529", "overloaded"
		case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline"):
			code, kind = "504", "timeout"
		default:
			code, kind = "upstream_error", "error"
		}
	}
	return code, kind
}

func ProjectAdminAccount(a AccountDetailWire) (AccountAdminView, error) {
	var baseURL, org, proj, region, accessKeyID, projectID, location string
	var modelMapping map[string]string
	var rawHeaders map[string]string
	_ = json.Unmarshal(a.Credentials["base_url"], &baseURL)
	_ = json.Unmarshal(a.Credentials["model_mapping"], &modelMapping)
	_ = json.Unmarshal(a.Credentials["custom_headers"], &rawHeaders)
	_ = json.Unmarshal(a.Credentials["organization"], &org)
	_ = json.Unmarshal(a.Credentials["project"], &proj)
	_ = json.Unmarshal(a.Credentials["region"], &region)
	_ = json.Unmarshal(a.Credentials["access_key_id"], &accessKeyID)
	_ = json.Unmarshal(a.Credentials["project_id"], &projectID)
	_ = json.Unmarshal(a.Credentials["location"], &location)
	if u, ok := platform.ExternalLink(baseURL); !ok || u.RawQuery != "" || u.Fragment != "" {
		baseURL = ""
	}
	var customHeaders map[string]bool
	if len(rawHeaders) > 0 {
		customHeaders = make(map[string]bool, len(rawHeaders))
		for k := range rawHeaders {
			if strings.TrimSpace(k) != "" {
				customHeaders[k] = true
			}
		}
	}
	if a.ID < 1 || a.Name == "" || a.Schedulable == nil {
		return AccountAdminView{}, platform.Fail(502, "invalid_upstream")
	}
	notes := ""
	if a.Notes != nil {
		notes = *a.Notes
	}
	credStatus := a.CredentialsStatus
	if credStatus == nil {
		credStatus = map[string]bool{}
	}
	groupIDs := a.GroupIDs
	if groupIDs == nil {
		groupIDs = []int64{}
	}
	groups := a.Groups
	if groups == nil {
		groups = []platform.NamedItem{}
	}
	if len(groupIDs) == 0 && len(groups) > 0 {
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}
	}
	proxyName := ""
	if a.Proxy != nil {
		proxyName = a.Proxy.Name
	}
	accType := a.Type
	if accType == "" {
		accType = "apikey"
	}
	five := platform.FirstNonNil(a.Extra.Codex5h, a.Extra.Kimi5h, a.Extra.Zhipu5h, a.Extra.MiniMax5h)
	fiveReset := platform.FirstNonNil(a.Extra.Codex5hReset, a.Extra.Kimi5hReset, a.Extra.Zhipu5hReset, a.Extra.MiniMax5hReset)
	week := platform.FirstNonNil(a.Extra.Codex7d, a.Extra.KimiWeek, a.Extra.ZhipuWeek, a.Extra.MiniMaxWeek)
	weekReset := platform.FirstNonNil(a.Extra.Codex7dReset, a.Extra.KimiWeekReset, a.Extra.ZhipuWeekReset, a.Extra.MiniMaxWeekReset)
	errCode, errKind := redactAccountError(a)
	return AccountAdminView{
		ID: a.ID, Name: a.Name, Notes: notes, Platform: a.Platform, Type: accType,
		BaseURL: baseURL, ModelMapping: modelMapping, CustomHeaders: customHeaders,
		Organization: org, Project: proj, Region: region, AccessKeyID: accessKeyID,
		ProjectID: projectID, Location: location,
		CredentialsStatus: credStatus, ProxyFallbackID: a.ProxyFallbackID, ProxyID: a.ProxyID, ProxyName: proxyName,
		GroupIDs: groupIDs, Groups: groups,
		Concurrency: a.Concurrency, CurrentConcurrency: a.CurrentConcurrency,
		Priority: a.Priority, RateMultiplier: a.RateMultiplier,
		Status: a.Status, Schedulable: *a.Schedulable,
		Five: five, FiveResetAt: fiveReset, Week: week, WeekResetAt: weekReset,
		RateLimitedAt: a.RateLimitedAt, RateLimitResetAt: a.RateLimitResetAt,
		OverloadUntil: a.OverloadUntil, TempUnschedulableUntil: a.TempUnschedulableUntil,
		LastErrorCode: errCode, LastErrorKind: errKind,
		LastUsedAt: a.LastUsedAt, ExpiresAt: a.ExpiresAt,
		AutoPauseOnExpired: a.AutoPauseOnExpired,
		Extra:              projectAccountExtra(a.Extra),
		CreatedAt:          a.CreatedAt, UpdatedAt: a.UpdatedAt,
		Balance: projectExtraBalance(a.Platform, a.Extra),
	}, nil
}

func projectPoolAccount(a sitecall.PoolAccountView) (AccountAdminView, error) {
	if a.ID < 1 || a.Name == "" || a.Schedulable == nil {
		return AccountAdminView{}, platform.Fail(502, "invalid_upstream")
	}
	credStatus := a.CredentialsStatus
	if credStatus == nil {
		credStatus = map[string]bool{}
	}
	groupIDs := a.GroupIDs
	if groupIDs == nil {
		groupIDs = []int64{}
	}
	groups := make([]platform.NamedItem, 0, len(a.Groups))
	for _, g := range a.Groups {
		groups = append(groups, platform.NamedItem{ID: g.ID, Name: g.Name})
	}
	if len(groupIDs) == 0 && len(groups) > 0 {
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}
	}
	accType := a.Type
	if accType == "" {
		accType = "apikey"
	}
	extraWire := AccountExtraWire{
		Codex5h:                       a.Extra.Codex5h,
		Codex5hReset:                  a.Extra.Codex5hReset,
		Codex7d:                       a.Extra.Codex7d,
		Codex7dReset:                  a.Extra.Codex7dReset,
		Kimi5h:                        a.Extra.Kimi5h,
		Kimi5hReset:                   a.Extra.Kimi5hReset,
		KimiWeek:                      a.Extra.KimiWeek,
		KimiWeekReset:                 a.Extra.KimiWeekReset,
		Zhipu5h:                       a.Extra.Zhipu5h,
		Zhipu5hReset:                  a.Extra.Zhipu5hReset,
		ZhipuWeek:                     a.Extra.ZhipuWeek,
		ZhipuWeekReset:                a.Extra.ZhipuWeekReset,
		MiniMax5h:                     a.Extra.MiniMax5h,
		MiniMax5hReset:                a.Extra.MiniMax5hReset,
		MiniMaxWeek:                   a.Extra.MiniMaxWeek,
		MiniMaxWeekReset:              a.Extra.MiniMaxWeekReset,
		DeepseekBalanceMicros:         a.Extra.DeepseekBalanceMicros,
		DeepseekCurrency:              a.Extra.DeepseekCurrency,
		DeepseekAvailable:             a.Extra.DeepseekAvailable,
		DeepseekBalances:              toCoreBalanceItems(a.Extra.DeepseekBalances),
		KimiBalanceMicros:             a.Extra.KimiBalanceMicros,
		KimiCurrency:                  a.Extra.KimiCurrency,
		KimiAvailable:                 a.Extra.KimiAvailable,
		KimiBalances:                  toCoreBalanceItems(a.Extra.KimiBalances),
		WindowCostLimitMicros:         a.Extra.WindowCostLimitMicros,
		WindowCostStickyReserveMicros: a.Extra.WindowCostStickyReserveMicros,
		DailyQuotaMicros:              a.Extra.DailyQuotaMicros,
		TotalQuotaMicros:              a.Extra.TotalQuotaMicros,
		MaxSessions:                   a.Extra.MaxSessions,
		RPMLimit:                      a.Extra.RPMLimit,
		CodexCLIOnly:                  a.Extra.CodexCLIOnly,
		TLSFingerprint:                a.Extra.TLSFingerprint,
		TLSProfileID:                  a.Extra.TLSProfileID,
		InterceptWarmup:               a.Extra.InterceptWarmup,
		ModelAllowlist:                a.Extra.ModelAllowlist,
		UpstreamBillingGroupSync:      a.Extra.UpstreamBillingGroupSync,
	}
	five := platform.FirstNonNil(extraWire.Codex5h, extraWire.Kimi5h, extraWire.Zhipu5h, extraWire.MiniMax5h)
	fiveReset := platform.FirstNonNil(extraWire.Codex5hReset, extraWire.Kimi5hReset, extraWire.Zhipu5hReset, extraWire.MiniMax5hReset)
	week := platform.FirstNonNil(extraWire.Codex7d, extraWire.KimiWeek, extraWire.ZhipuWeek, extraWire.MiniMaxWeek)
	weekReset := platform.FirstNonNil(extraWire.Codex7dReset, extraWire.KimiWeekReset, extraWire.ZhipuWeekReset, extraWire.MiniMaxWeekReset)
	return AccountAdminView{
		ID: a.ID, Name: a.Name, Notes: a.Notes, Platform: a.Platform, Type: accType,
		BaseURL: a.BaseURL, ModelMapping: a.ModelMapping, CustomHeaders: a.CustomHeaders,
		Organization: a.Organization, Project: a.Project, Region: a.Region, AccessKeyID: a.AccessKeyID,
		ProjectID: a.ProjectID, Location: a.Location,
		CredentialsStatus: credStatus, ProxyFallbackID: a.ProxyFallbackID, ProxyID: a.ProxyID, ProxyName: a.ProxyName,
		GroupIDs: groupIDs, Groups: groups,
		Concurrency: a.Concurrency, CurrentConcurrency: a.CurrentConcurrency,
		Priority: a.Priority, RateMultiplier: a.RateMultiplier,
		Status: a.Status, Schedulable: *a.Schedulable,
		Five: five, FiveResetAt: fiveReset, Week: week, WeekResetAt: weekReset,
		RateLimitedAt: a.RateLimitedAt, RateLimitResetAt: a.RateLimitResetAt,
		OverloadUntil: a.OverloadUntil, TempUnschedulableUntil: a.TempUnschedulableUntil,
		LastErrorCode: a.LastErrorCode, LastErrorKind: a.LastErrorKind,
		LastUsedAt: a.LastUsedAt, ExpiresAt: a.ExpiresAt,
		AutoPauseOnExpired: a.AutoPauseOnExpired,
		Extra:              projectAccountExtra(extraWire),
		CreatedAt:          a.CreatedAt, UpdatedAt: a.UpdatedAt,
		Balance: projectExtraBalance(a.Platform, extraWire),
	}, nil
}

func toCoreBalanceItems(src []sitecall.PoolBalanceItem) []core.AccountBalanceItem {
	if len(src) == 0 {
		return nil
	}
	out := make([]core.AccountBalanceItem, len(src))
	for i, item := range src {
		out[i] = core.AccountBalanceItem{Currency: item.Currency, BalanceMicros: item.BalanceMicros}
	}
	return out
}
