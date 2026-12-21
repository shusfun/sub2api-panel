package observe

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const maxBackfillSpan = 366 * 24 * time.Hour

func observeStepUpCode(r *http.Request, bodyCode string) string {
	if c := strings.TrimSpace(bodyCode); c != "" {
		return c
	}
	if r == nil {
		return ""
	}
	if c := strings.TrimSpace(r.Header.Get("X-TOTP-Code")); c != "" {
		return c
	}
	if r.URL != nil {
		return strings.TrimSpace(r.URL.Query().Get("totp"))
	}
	return ""
}

func dashboardUserBreakdown(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		if err := platform.CheckAccess(a.Operator, platform.ActionSiteRead, siteID); err != nil {
			return err
		}
		q := r.URL.Query()
		params := url.Values{}
		allowed := []string{
			"start_date", "end_date", "timezone", "group_id", "model", "model_source",
			"endpoint", "endpoint_type", "user_id", "api_key_id", "account_id",
			"request_type", "stream", "native_compaction_v2", "billing_type", "sort_by", "limit",
		}
		for _, k := range allowed {
			if v := strings.TrimSpace(q.Get(k)); v != "" {
				params.Set(k, v)
			}
		}
		for _, dKey := range []string{"start_date", "end_date"} {
			if raw := params.Get(dKey); raw != "" {
				if _, pErr := time.Parse("2006-01-02", raw); pErr != nil {
					return platform.Fail(http.StatusBadRequest, "invalid_input")
				}
			}
		}
		if sRaw, eRaw := params.Get("start_date"), params.Get("end_date"); sRaw != "" && eRaw != "" {
			st, _ := time.Parse("2006-01-02", sRaw)
			et, _ := time.Parse("2006-01-02", eRaw)
			if et.Before(st) {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		for _, idKey := range []string{"group_id", "user_id", "api_key_id", "account_id"} {
			if raw := params.Get(idKey); raw != "" {
				n, pErr := strconv.ParseInt(raw, 10, 64)
				if pErr != nil || n < 1 {
					return platform.Fail(http.StatusBadRequest, "invalid_input")
				}
			}
		}
		if ms := params.Get("model_source"); ms != "" && ms != "requested" && ms != "upstream" && ms != "mapping" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if et := params.Get("endpoint_type"); et != "" && et != "inbound" && et != "upstream" {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		if lim := params.Get("limit"); lim != "" {
			n, pErr := strconv.Atoi(lim)
			if pErr != nil || n < 1 || n > 200 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
		}
		view, err := siteQueryAs[sitecall.DashboardUserBreakdownView](s, r.Context(), siteID, "observe.dashboard.user_breakdown", nil, params)
		if err == nil && len(view.Users) > 0 && s.Database != nil {
			var missing []int64
			for _, u := range view.Users {
				if strings.TrimSpace(u.Email) == "" && u.UserID > 0 {
					missing = append(missing, u.UserID)
				}
			}
			if len(missing) > 0 {
				labels := core.ResolveSiteUserLabels(r.Context(), s.Database, siteID, missing)
				for i := range view.Users {
					if strings.TrimSpace(view.Users[i].Email) == "" {
						view.Users[i].Email = labels[view.Users[i].UserID]
					}
				}
			}
		}
		return platform.Send(w, http.StatusOK, view, err)
	}
}

func dashboardAggregationBackfill(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[struct {
			Start string `json:"start"`
			End   string `json:"end"`
			TOTP  string `json:"totp,omitempty"`
		}](r)
		if err != nil {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		startAt, err1 := time.Parse(time.RFC3339, strings.TrimSpace(input.Start))
		endAt, err2 := time.Parse(time.RFC3339, strings.TrimSpace(input.End))
		if err1 != nil || err2 != nil || !endAt.After(startAt) || endAt.Sub(startAt) > maxBackfillSpan {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		targetKey := startAt.UTC().Format(time.RFC3339) + ".." + endAt.UTC().Format(time.RFC3339)
		if err := s.RequireOptionalStepUp(r, a, observeStepUpCode(r, input.TOTP)); err != nil {
			s.AuditRequest(r, a.Operator, core.AuditTarget{
				Action: "observe.dashboard.aggregation.backfill", SiteID: siteID, TargetType: "dashboard_aggregation", TargetKey: targetKey,
			}, err)
			return err
		}
		payload := map[string]string{
			"start": startAt.UTC().Format(time.RFC3339),
			"end":   endAt.UTC().Format(time.RFC3339),
		}
		view, err := siteMutateAs[sitecall.DashboardBackfillResultView](s, r.Context(), siteID, "observe.dashboard.aggregation.backfill", nil, nil, payload, "")
		s.AuditRequest(r, a.Operator, core.AuditTarget{
			Action: "observe.dashboard.aggregation.backfill", SiteID: siteID, TargetType: "dashboard_aggregation", TargetKey: targetKey,
		}, err)
		return platform.Send(w, http.StatusOK, view, err)
	}
}
