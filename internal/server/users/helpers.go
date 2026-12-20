package users

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	siteQueryTimeout  = 15 * time.Second
	siteMutateTimeout = 20 * time.Second
	microScale        = 1_000_000.0
)

func (h *handler) authorizeSite(r *http.Request, a core.SessionAuth, action string) (int64, error) {
	siteID, err := h.s.ResolveSiteID(r.Context(), r, a.Operator)
	if err != nil {
		return 0, err
	}
	if err := platform.CheckAccess(a.Operator, action, siteID); err != nil {
		return 0, err
	}
	return siteID, nil
}

func (h *handler) auditWrite(r *http.Request, a core.SessionAuth, action string, siteID int64, targetType, targetKey string, err error) {
	if h.s == nil {
		return
	}
	h.s.AuditRequest(r, a.Operator, core.AuditTarget{
		Action:     action,
		SiteID:     siteID,
		TargetType: targetType,
		TargetKey:  targetKey,
	}, err)
}

func stepUpCode(r *http.Request, bodyCode string) string {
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

func siteQueryAs[T any](ctx context.Context, s *core.Server, siteID int64, endpointID string, pathParams map[string]string, query url.Values) (T, error) {
	var zero T
	if s == nil {
		return zero, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	val, err := s.SiteQuery(ctx, siteID, endpointID, pathParams, query, siteQueryTimeout)
	if err != nil {
		return zero, err
	}
	typed, ok := val.(T)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return typed, nil
}

func siteMutateAs[T any](ctx context.Context, s *core.Server, siteID int64, endpointID string, pathParams map[string]string, query url.Values, body any, opID string) (T, error) {
	var zero T
	if s == nil {
		return zero, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	val, err := s.SiteMutate(ctx, siteID, endpointID, pathParams, query, body, opID, siteMutateTimeout)
	if err != nil {
		return zero, err
	}
	typed, ok := val.(T)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return typed, nil
}

func siteQueryPage[T any, V any](ctx context.Context, s *core.Server, siteID int64, endpointID string, page int, query url.Values, project func(T) (V, error)) (platform.PageResult[V], error) {
	return siteQueryPageWithPath(ctx, s, siteID, endpointID, nil, page, query, project)
}

func siteQueryPageWithPath[T any, V any](ctx context.Context, s *core.Server, siteID int64, endpointID string, pathParams map[string]string, page int, query url.Values, project func(T) (V, error)) (platform.PageResult[V], error) {
	if query == nil {
		query = url.Values{}
	} else {
		query = cloneValues(query)
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	rawPage, err := siteQueryAs[sitecall.PageView[T]](ctx, s, siteID, endpointID, pathParams, query)
	if err != nil {
		return platform.PageResult[V]{}, err
	}
	if rawPage.Total != nil && *rawPage.Total < 0 {
		return platform.PageResult[V]{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	pages := -1
	if rawPage.Pages != nil {
		pages = *rawPage.Pages
	} else if rawPage.Total != nil {
		pages = int((*rawPage.Total + int64(platform.PageSize) - 1) / int64(platform.PageSize))
	}
	if pages < 0 || len(rawPage.Items) > platform.PageSize {
		return platform.PageResult[V]{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	items, err := platform.ProjectList(rawPage.Items, project)
	if err != nil {
		return platform.PageResult[V]{}, err
	}
	return platform.PageResult[V]{
		Items: items,
		More:  page < pages,
		Pages: pages,
		Total: rawPage.Total,
	}, nil
}

func cloneValues(v url.Values) url.Values {
	out := make(url.Values, len(v))
	for k, vals := range v {
		cp := make([]string, len(vals))
		copy(cp, vals)
		out[k] = cp
	}
	return out
}

func idParam(id int64) map[string]string {
	return map[string]string{"id": strconv.FormatInt(id, 10)}
}

func microsToFloat(m int64) float64 {
	return float64(m) / microScale
}

func formatUnixRFC3339(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func errTargetID(id int64) string {
	return fmt.Sprintf("%d", id)
}
