package observe

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type usageCleanupTask = sitecall.UsageCleanupTaskView

type usageCleanupInput struct {
	StartDate   string  `json:"start_date"`
	EndDate     string  `json:"end_date"`
	UserID      *int64  `json:"user_id,omitempty"`
	APIKeyID    *int64  `json:"api_key_id,omitempty"`
	AccountID   *int64  `json:"account_id,omitempty"`
	GroupID     *int64  `json:"group_id,omitempty"`
	Model       *string `json:"model,omitempty"`
	Stream      *bool   `json:"stream,omitempty"`
	BillingType *int8   `json:"billing_type,omitempty"`
	Timezone    string  `json:"timezone,omitempty"`
	OperationID string  `json:"operation_id"`
}

type usageCleanupBody struct {
	StartDate   string  `json:"start_date"`
	EndDate     string  `json:"end_date"`
	UserID      *int64  `json:"user_id,omitempty"`
	APIKeyID    *int64  `json:"api_key_id,omitempty"`
	AccountID   *int64  `json:"account_id,omitempty"`
	GroupID     *int64  `json:"group_id,omitempty"`
	Model       *string `json:"model,omitempty"`
	Stream      *bool   `json:"stream,omitempty"`
	BillingType *int8   `json:"billing_type,omitempty"`
	Timezone    string  `json:"timezone,omitempty"`
}

func positive(v *int64) bool { return v == nil || *v > 0 }

func validUsageCleanup(in usageCleanupInput) bool {
	start, err1 := time.Parse("2006-01-02", strings.TrimSpace(in.StartDate))
	end, err2 := time.Parse("2006-01-02", strings.TrimSpace(in.EndDate))
	if err1 != nil || err2 != nil || end.Before(start) {
		return false
	}
	if in.OperationID == "" || len(in.OperationID) > 100 || len(in.Timezone) > 64 {
		return false
	}
	if in.Model != nil && len(*in.Model) > 200 {
		return false
	}
	return positive(in.UserID) && positive(in.APIKeyID) && positive(in.AccountID) && positive(in.GroupID)
}

func projectCleanupTask(t usageCleanupTask) (usageCleanupTask, error) {
	return t, platform.RequiredID(t.ID)
}

func listUsageCleanupTasks(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := s.ResolveSiteID(r.Context(), r, a.Operator)
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r)
		if err != nil {
			return err
		}
		params.Set("page", strconv.Itoa(page))
		params.Set("page_size", strconv.Itoa(platform.PageSize))
		raw, err := siteQueryAs[sitecall.OfficialPageView[usageCleanupTask]](s, r.Context(), siteID, "observe.usage.cleanup.list", nil, params)
		if err != nil {
			return err
		}
		items := make([]usageCleanupTask, 0, len(raw.Items))
		for _, item := range raw.Items {
			proj, pErr := projectCleanupTask(item)
			if pErr != nil {
				return pErr
			}
			items = append(items, proj)
		}
		pages := 0
		if raw.Pages != nil {
			pages = *raw.Pages
		}
		return platform.Send(w, http.StatusOK, platform.PageResult[usageCleanupTask]{
			Items: items,
			More:  page < pages,
			Pages: pages,
			Total: raw.Total,
		}, nil)
	}
}

func createUsageCleanupTask(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		input, err := platform.DecodeBody[usageCleanupInput](r)
		if err != nil || !validUsageCleanup(input) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		body := usageCleanupBody{
			StartDate: strings.TrimSpace(input.StartDate), EndDate: strings.TrimSpace(input.EndDate), UserID: input.UserID,
			APIKeyID: input.APIKeyID, AccountID: input.AccountID, GroupID: input.GroupID, Model: input.Model,
			Stream: input.Stream, BillingType: input.BillingType, Timezone: input.Timezone,
		}
		row, err := siteMutateAs[usageCleanupTask](s, r.Context(), siteID, "observe.usage.cleanup.create", nil, nil, body, input.OperationID)
		if err == nil {
			row, err = projectCleanupTask(row)
		}
		return platform.Send(w, http.StatusCreated, row, err)
	}
}

func cancelUsageCleanupTask(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		siteID, err := resolveSiteWrite(s, r, a.Operator)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "id")
		if err != nil {
			return err
		}
		row, err := siteMutateAs[sitecall.UsageCleanupCancelView](s, r.Context(), siteID, "observe.usage.cleanup.cancel", map[string]string{"id": strconv.FormatInt(id, 10)}, nil, struct{}{}, "")
		return platform.Send(w, http.StatusOK, row, err)
	}
}
