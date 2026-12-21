package observe

import (
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const maxOpsLogPageSize = 50

func opsUserConcurrencyHandler(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		view, err := siteQueryAs[sitecall.OpsUserConcurrencyView](s, r.Context(), siteID, "observe.ops.user_concurrency", nil, nil)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func opsAccountAvailability(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		params, err := parseOpsSiteFilterQuery(r.URL.Query())
		if err != nil {
			return err
		}
		view, err := siteQueryAs[sitecall.OpsAccountAvailabilityView](s, r.Context(), siteID, "observe.ops.account_availability", nil, params)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func opsRealtimeTraffic(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		params, err := parseOpsSiteFilterQuery(r.URL.Query())
		if err != nil {
			return err
		}
		win := strings.TrimSpace(r.URL.Query().Get("window"))
		switch win {
		case "", "1min", "5min", "30min", "1h":
			if win != "" {
				params.Set("window", win)
			}
		default:
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		view, err := siteQueryAs[sitecall.OpsRealtimeTrafficView](s, r.Context(), siteID, "observe.ops.realtime_traffic", nil, params)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func opsDashboardProxy[T any](s *core.Server, endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		params, err := parseOpsSiteFilterQuery(r.URL.Query())
		if err != nil {
			return err
		}
		timeRange := strings.TrimSpace(r.URL.Query().Get("time_range"))
		if !validOpsTimeRange(timeRange) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if timeRange != "" {
			params.Set("time_range", timeRange)
		}
		if mode := strings.TrimSpace(r.URL.Query().Get("mode")); mode != "" {
			if mode != "auto" && mode != "raw" && mode != "preagg" {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			params.Set("mode", mode)
		}
		view, err := siteQueryAs[T](s, r.Context(), siteID, endpointID, nil, params)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func opsOpenAITokenStats(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		params, err := parseOpsSiteFilterQuery(r.URL.Query())
		if err != nil {
			return err
		}
		timeRange := strings.TrimSpace(r.URL.Query().Get("time_range"))
		switch timeRange {
		case "", "30m", "1h", "1d", "15d", "30d":
			if timeRange != "" {
				params.Set("time_range", timeRange)
			}
		default:
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		topN := strings.TrimSpace(r.URL.Query().Get("top_n"))
		pageRaw := strings.TrimSpace(r.URL.Query().Get("page"))
		sizeRaw := strings.TrimSpace(r.URL.Query().Get("page_size"))
		if topN != "" && (pageRaw != "" || sizeRaw != "") {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if topN != "" {
			n, pErr := strconv.Atoi(topN)
			if pErr != nil || n < 1 || n > 100 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			params.Set("top_n", strconv.Itoa(n))
		} else {
			if pageRaw != "" {
				p, pErr := strconv.Atoi(pageRaw)
				if pErr != nil || p < 1 {
					return platform.Fail(http.StatusBadRequest, "invalid_input")
				}
				params.Set("page", strconv.Itoa(p))
			}
			if sizeRaw != "" {
				sz, pErr := strconv.Atoi(sizeRaw)
				if pErr != nil || sz < 1 || sz > 50 {
					return platform.Fail(http.StatusBadRequest, "invalid_input")
				}
				params.Set("page_size", strconv.Itoa(sz))
			}
		}
		view, err := siteQueryAs[sitecall.OpsTokenStatsView](s, r.Context(), siteID, "observe.ops.dashboard.openai_token_stats", nil, params)
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func getOpsAlertEvent(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		ev, err := siteQueryAs[sitecall.OpsAlertEventView](s, r.Context(), siteID, "observe.ops.alert_events.get", map[string]string{"id": strconv.FormatInt(id, 10)}, nil)
		return platform.Send(w, http.StatusOK, ev, err)
	}
}

func validOpsAlertRuntime(cfg opsAlertRuntimeSettings) bool {
	if cfg.EvaluationIntervalSeconds < 5 || cfg.EvaluationIntervalSeconds > 3600 {
		return false
	}
	if cfg.DistributedLock.TTLSeconds < 0 || cfg.DistributedLock.TTLSeconds > 3600 {
		return false
	}
	if len(cfg.DistributedLock.Key) > 120 || len(cfg.Silencing.GlobalReason) > 200 {
		return false
	}
	if cfg.Silencing.GlobalUntilRFC3339 != "" {
		if _, err := time.Parse(time.RFC3339, cfg.Silencing.GlobalUntilRFC3339); err != nil {
			return false
		}
	}
	if len(cfg.Silencing.Entries) > 64 {
		return false
	}
	for _, entry := range cfg.Silencing.Entries {
		if entry.UntilRFC3339 == "" {
			return false
		}
		if _, err := time.Parse(time.RFC3339, entry.UntilRFC3339); err != nil {
			return false
		}
		if len(entry.Reason) > 200 {
			return false
		}
	}
	return true
}

func getOpsAlertRuntime(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		cfg, err := siteQueryAs[opsAlertRuntimeSettings](s, r.Context(), siteID, "observe.ops.alert_runtime.get", nil, nil)
		return platform.Send(w, http.StatusOK, cfg, err)
	}
}

func updateOpsAlertRuntime(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[opsAlertRuntimeSettings](r)
		if err != nil || !validOpsAlertRuntime(input) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		updated, err := siteMutateAs[opsAlertRuntimeSettings](s, r.Context(), siteID, "observe.ops.alert_runtime.update", nil, nil, input, "")
		return platform.Send(w, http.StatusOK, updated, err)
	}
}

func listOpsSystemLogs(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r, "time_range", "host", "level", "component", "request_id", "client_request_id", "platform", "model", "q", "user_id", "api_key_id", "account_id")
		if err != nil {
			return err
		}
		if tr := params.Get("time_range"); !validOpsTimeRange(tr) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		pageSize := min(platform.PageSize, maxOpsLogPageSize)
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		raw, err := siteQueryAs[sitecall.OfficialPageView[sitecall.OpsSystemLogRowView]](s, r.Context(), siteID, "observe.ops.system_logs.list", nil, params)
		if err != nil {
			return err
		}
		items := make([]sitecall.OpsSystemLogRowView, 0, len(raw.Items))
		for _, row := range raw.Items {
			row.Message = sanitizeDiagnosticText(row.Message, 300)
			row.Host = sanitizeDiagnosticText(row.Host, 120)
			items = append(items, row)
		}
		pages := 0
		if raw.Pages != nil {
			pages = *raw.Pages
		}
		return platform.Send(w, http.StatusOK, platform.PageResult[sitecall.OpsSystemLogRowView]{
			Items: items, More: page < pages, Pages: pages, Total: raw.Total,
		}, nil)
	}
}

func cleanupOpsSystemLogs(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			StartTime       string `json:"start_time,omitempty"`
			EndTime         string `json:"end_time,omitempty"`
			Host            string `json:"host,omitempty"`
			Level           string `json:"level,omitempty"`
			Component       string `json:"component,omitempty"`
			RequestID       string `json:"request_id,omitempty"`
			ClientRequestID string `json:"client_request_id,omitempty"`
			UserID          *int64 `json:"user_id,omitempty"`
			APIKeyID        *int64 `json:"api_key_id,omitempty"`
			AccountID       *int64 `json:"account_id,omitempty"`
			Platform        string `json:"platform,omitempty"`
			Model           string `json:"model,omitempty"`
			Query           string `json:"q,omitempty"`
			TOTP            string `json:"totp,omitempty"`
		}](r)
		if err != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if err := s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
			return err
		}
		if input.StartTime != "" {
			if _, pErr := time.Parse(time.RFC3339, input.StartTime); pErr != nil {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		if input.EndTime != "" {
			if _, pErr := time.Parse(time.RFC3339, input.EndTime); pErr != nil {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		if input.APIKeyID != nil && *input.APIKeyID <= 0 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body := map[string]any{}
		if input.StartTime != "" {
			body["start_time"] = input.StartTime
		}
		if input.EndTime != "" {
			body["end_time"] = input.EndTime
		}
		if input.Host != "" {
			body["host"] = input.Host
		}
		if input.Level != "" {
			body["level"] = input.Level
		}
		if input.Component != "" {
			body["component"] = input.Component
		}
		if input.RequestID != "" {
			body["request_id"] = input.RequestID
		}
		if input.ClientRequestID != "" {
			body["client_request_id"] = input.ClientRequestID
		}
		if input.UserID != nil && *input.UserID > 0 {
			body["user_id"] = *input.UserID
		}
		if input.APIKeyID != nil {
			body["api_key_id"] = *input.APIKeyID
		}
		if input.AccountID != nil && *input.AccountID > 0 {
			body["account_id"] = *input.AccountID
		}
		if input.Platform != "" {
			body["platform"] = input.Platform
		}
		if input.Model != "" {
			body["model"] = input.Model
		}
		if input.Query != "" {
			body["q"] = input.Query
		}
		res, err := siteMutateAs[sitecall.DeletedCountView](s, r.Context(), siteID, "observe.ops.system_logs.cleanup", nil, nil, body, "")
		return platform.Send(w, http.StatusOK, res, err)
	}
}

func getOpsSystemLogHealth(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		view, err := siteQueryAs[sitecall.OpsSystemLogHealthView](s, r.Context(), siteID, "observe.ops.system_logs.health", nil, nil)
		if err == nil {
			view.LastError = sanitizeDiagnosticText(view.LastError, 180)
		}
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func maskClientIPForDisplay(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return sanitizeDiagnosticText(trimmed, 64)
	}
	addr = addr.Unmap()
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().String()
	}
	return addr.String()
}

func listOpsIngressRejections(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r, "time_range", "reason", "route_family", "protocol", "client_ip", "user_id", "api_key_id")
		if err != nil {
			return err
		}
		if tr := params.Get("time_range"); !validOpsTimeRange(tr) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if rawIP := strings.TrimSpace(params.Get("client_ip")); rawIP != "" {
			addr, pErr := netip.ParseAddr(rawIP)
			if pErr != nil {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			addr = addr.Unmap()
			if addr.Is6() {
				addr = netip.PrefixFrom(addr, 64).Masked().Addr()
			}
			params.Set("client_ip", addr.String())
		}
		pageSize := min(platform.PageSize, maxOpsLogPageSize)
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(pageSize))
		raw, err := siteQueryAs[sitecall.OpsIngressRejectListView](s, r.Context(), siteID, "observe.ops.ingress_rejections.list", nil, params)
		if err != nil {
			return err
		}
		items := make([]sitecall.OpsIngressRejectItemView, 0, len(raw.Items))
		for _, item := range raw.Items {
			item.ClientIP = maskClientIPForDisplay(item.ClientIP)
			items = append(items, item)
		}
		pages := 0
		if pageSize > 0 && raw.Total > 0 {
			pages = (raw.Total + pageSize - 1) / pageSize
		}
		total := int64(raw.Total)
		return platform.Send(w, http.StatusOK, platform.PageResult[sitecall.OpsIngressRejectItemView]{
			Items: items, More: page < pages, Pages: pages, Total: &total,
		}, nil)
	}
}

func getOpsIngressRejectHealth(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		view, err := siteQueryAs[sitecall.OpsIngressRejectHealthView](s, r.Context(), siteID, "observe.ops.ingress_rejections.health", nil, nil)
		if err == nil {
			view.LastError = sanitizeDiagnosticText(view.LastError, 180)
		}
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func getOpsAuthCacheHealth(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		view, err := siteQueryAs[sitecall.OpsAuthCacheHealthView](s, r.Context(), siteID, "observe.ops.auth_cache.health", nil, nil)
		if err == nil {
			view.Outbox.LastError = sanitizeDiagnosticText(view.Outbox.LastError, 180)
			view.Outbox.StatsError = sanitizeDiagnosticText(view.Outbox.StatsError, 180)
		}
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func parseOpsSiteFilterQuery(raw url.Values) (url.Values, error) {
	out := url.Values{}
	if plat := strings.TrimSpace(raw.Get("platform")); plat != "" {
		if len(plat) > 50 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		out.Set("platform", plat)
	}
	if groupRaw := strings.TrimSpace(raw.Get("group_id")); groupRaw != "" {
		groupID, err := strconv.ParseInt(groupRaw, 10, 64)
		if err != nil || groupID < 1 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		out.Set("group_id", strconv.FormatInt(groupID, 10))
	}
	return out, nil
}
