package observe

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type opsRequestRow = sitecall.OpsRequestRowView
type opsErrorView = sitecall.OpsErrorRowView

type opsErrorDetailView struct {
	opsErrorView
	UpstreamErrorSummary string   `json:"upstream_error_summary,omitempty"`
	SuggestedKeywords    []string `json:"suggested_keywords"`
}

func projectOpsError(row opsErrorView) (opsErrorView, error) {
	if row.ID < 1 || row.CreatedAt == "" {
		return opsErrorView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return row, nil
}

func enrichOpsErrorLabels(ctx context.Context, s *core.Server, siteID int64, items []opsErrorView) {
	if s == nil || s.Database == nil || siteID <= 0 || len(items) == 0 {
		return
	}
	var userIDs, keyIDs, groupIDs, accountIDs []int64
	for _, it := range items {
		if strings.TrimSpace(it.UserEmail) == "" && it.UserID != nil && *it.UserID > 0 {
			userIDs = append(userIDs, *it.UserID)
		}
		if strings.TrimSpace(it.APIKeyName) == "" && it.APIKeyID != nil && *it.APIKeyID > 0 {
			keyIDs = append(keyIDs, *it.APIKeyID)
		}
		if strings.TrimSpace(it.GroupName) == "" && it.GroupID != nil && *it.GroupID > 0 {
			groupIDs = append(groupIDs, *it.GroupID)
		}
		if strings.TrimSpace(it.AccountName) == "" && it.AccountID != nil && *it.AccountID > 0 {
			accountIDs = append(accountIDs, *it.AccountID)
		}
	}
	userLabels := core.ResolveSiteUserLabels(ctx, s.Database, siteID, userIDs)
	keyLabels := core.ResolveSiteAPIKeyLabels(ctx, s.Database, siteID, keyIDs)
	groupLabels := core.ResolveSiteGroupLabels(ctx, s.Database, siteID, groupIDs)
	accountLabels := core.ResolveSiteAccountLabels(ctx, s.Database, siteID, accountIDs)
	for i := range items {
		if strings.TrimSpace(items[i].UserEmail) == "" && items[i].UserID != nil {
			items[i].UserEmail = userLabels[*items[i].UserID]
		}
		if strings.TrimSpace(items[i].APIKeyName) == "" && items[i].APIKeyID != nil {
			items[i].APIKeyName = keyLabels[*items[i].APIKeyID]
		}
		if strings.TrimSpace(items[i].GroupName) == "" && items[i].GroupID != nil {
			items[i].GroupName = groupLabels[*items[i].GroupID]
		}
		if strings.TrimSpace(items[i].AccountName) == "" && items[i].AccountID != nil {
			items[i].AccountName = accountLabels[*items[i].AccountID]
		}
	}
}

func opsRequests(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r, "time_range", "kind", "platform", "group_id", "user_id", "api_key_id", "account_id", "model", "request_id", "q", "sort")
		if err != nil {
			return err
		}
		if !validOpsTimeRange(params.Get("time_range")) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(platform.PageSize))
		raw, err := siteQueryAs[sitecall.OfficialPageView[opsRequestRow]](s, r.Context(), siteID, "observe.ops.requests.list", nil, params)
		if err != nil {
			return err
		}
		items := make([]opsRequestRow, 0, len(raw.Items))
		for _, item := range raw.Items {
			if item.CreatedAt == "" {
				return platform.Fail(http.StatusBadGateway, "invalid_upstream")
			}
			items = append(items, item)
		}
		pages := 0
		if raw.Pages != nil {
			pages = *raw.Pages
		}
		return platform.Send(w, http.StatusOK, platform.PageResult[opsRequestRow]{
			Items: items, More: page < pages, Pages: pages, Total: raw.Total,
		}, nil)
	}
}

func opsErrorList(s *core.Server, endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r, "time_range", "platform", "group_id", "account_id", "user_id", "api_key_id", "model", "phase", "category", "error_owner", "resolved", "view", "q", "status_codes", "sort_by", "sort_order")
		if err != nil {
			return err
		}
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(platform.PageSize))
		raw, err := siteQueryAs[sitecall.OfficialPageView[opsErrorView]](s, r.Context(), siteID, endpointID, nil, params)
		if err != nil {
			return err
		}
		items := make([]opsErrorView, 0, len(raw.Items))
		for _, row := range raw.Items {
			proj, pErr := projectOpsError(row)
			if pErr != nil {
				return pErr
			}
			items = append(items, proj)
		}
		enrichOpsErrorLabels(r.Context(), s, siteID, items)
		pages := 0
		if raw.Pages != nil {
			pages = *raw.Pages
		}
		return platform.Send(w, http.StatusOK, platform.PageResult[opsErrorView]{
			Items: items, More: page < pages, Pages: pages, Total: raw.Total,
		}, nil)
	}
}

var secretTokenPattern = regexp.MustCompile(`(?i)(bearer\s+[a-z0-9._\-]+|sk-[a-z0-9_\-]{8,}|https?://\S+|(api[_-]?key|token|secret|password)\s*[=:]\s*\S+)`)

func sanitizeDiagnosticText(raw string, maxLen int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	s = secretTokenPattern.ReplaceAllString(s, "[redacted]")
	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "…"
	}
	return s
}

func extractSuggestedKeywords(detail, upstreamMsg, msg string) []string {
	out := make([]string, 0, 5)
	seen := make(map[string]struct{})
	add := func(raw string) {
		clean := sanitizeDiagnosticText(raw, 80)
		if clean == "" || strings.Contains(clean, "[redacted]") || len(out) >= 5 {
			return
		}
		key := strings.ToLower(clean)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}
	if strings.TrimSpace(detail) != "" {
		var parsed map[string]any
		if json.Unmarshal([]byte(detail), &parsed) == nil {
			for _, k := range []string{"code", "type", "error_code"} {
				if v, ok := parsed[k].(string); ok {
					add(v)
				}
			}
			if inner, ok := parsed["error"].(map[string]any); ok {
				for _, k := range []string{"code", "type", "message"} {
					if v, ok := inner[k].(string); ok {
						add(v)
					}
				}
			}
			if v, ok := parsed["message"].(string); ok {
				add(v)
			}
		}
	}
	add(upstreamMsg)
	if len(out) == 0 {
		add(msg)
	}
	return out
}

func opsErrorDetail(s *core.Server, endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		row, err := siteQueryAs[sitecall.OpsErrorDetailRawView](s, r.Context(), siteID, endpointID, map[string]string{"id": strconv.FormatInt(id, 10)}, nil)
		if err != nil {
			return err
		}
		base, err := projectOpsError(row.OpsErrorRowView)
		if err != nil {
			return err
		}
		one := []opsErrorView{base}
		enrichOpsErrorLabels(r.Context(), s, siteID, one)
		base = one[0]
		summary := sanitizeDiagnosticText(row.UpstreamErrorMessage, 180)
		if summary == "" {
			summary = sanitizeDiagnosticText(row.Message, 180)
		}
		view := opsErrorDetailView{
			opsErrorView:         base,
			UpstreamErrorSummary: summary,
			SuggestedKeywords:    extractSuggestedKeywords(row.UpstreamErrorDetail, row.UpstreamErrorMessage, row.Message),
		}
		return platform.Send(w, http.StatusOK, view, nil)
	}
}

func opsRequestUpstreamErrors(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		page, err := platform.RequestedPage(r)
		if err != nil {
			return err
		}
		params := map[string][]string{
			"page":      {strconv.Itoa(page)},
			"page_size": {strconv.Itoa(platform.PageSize)},
		}
		raw, err := siteQueryAs[sitecall.OfficialPageView[opsErrorView]](s, r.Context(), siteID, "observe.ops.request_errors.upstream", map[string]string{"id": strconv.FormatInt(id, 10)}, params)
		if err != nil {
			return err
		}
		items := make([]opsErrorView, 0, len(raw.Items))
		for _, row := range raw.Items {
			proj, pErr := projectOpsError(row)
			if pErr != nil {
				return pErr
			}
			items = append(items, proj)
		}
		enrichOpsErrorLabels(r.Context(), s, siteID, items)
		pages := 0
		if raw.Pages != nil {
			pages = *raw.Pages
		}
		return platform.Send(w, http.StatusOK, platform.PageResult[opsErrorView]{
			Items: items, More: page < pages, Pages: pages, Total: raw.Total,
		}, nil)
	}
}

func opsErrorResolve(s *core.Server, endpointID string) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			Resolved *bool `json:"resolved"`
		}](r)
		if err != nil || input.Resolved == nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		_, err = siteMutateAs[sitecall.AckView](s, r.Context(), siteID, endpointID, map[string]string{"id": strconv.FormatInt(id, 10)}, nil, input, "")
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
}
