package pool

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
)

const (
	poolReadTimeout  = 15 * time.Second
	poolWriteTimeout = 30 * time.Second
	poolSyncTimeout  = 55 * time.Second
)

func (h *handler) resolvePoolSite(r *http.Request, op platform.OperatorPrincipal, action string) (int64, error) {
	siteID, err := h.s.ResolveSiteID(r.Context(), r, op)
	if err != nil {
		return 0, err
	}
	if err := platform.CheckAccess(op, action, siteID); err != nil {
		return 0, err
	}
	return siteID, nil
}

func siteQueryAs[T any](h *handler, ctx context.Context, siteID int64, endpointID string, pathParams map[string]string, query map[string][]string, timeout time.Duration) (T, error) {
	var zero T
	if h.s == nil {
		return zero, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if timeout <= 0 {
		timeout = poolReadTimeout
	}
	val, err := h.s.SiteQuery(ctx, siteID, endpointID, pathParams, query, timeout)
	if err != nil {
		return zero, err
	}
	typed, ok := val.(T)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return typed, nil
}

func siteMutateAs[T any](h *handler, ctx context.Context, siteID int64, endpointID string, pathParams map[string]string, query map[string][]string, body any, opID string, timeout time.Duration) (T, error) {
	var zero T
	if h.s == nil {
		return zero, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if timeout <= 0 {
		timeout = poolWriteTimeout
	}
	val, err := h.s.SiteMutate(ctx, siteID, endpointID, pathParams, query, body, opID, timeout)
	if err != nil {
		return zero, err
	}
	typed, ok := val.(T)
	if !ok {
		return zero, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return typed, nil
}

func siteQueryPage[T any, V any](h *handler, ctx context.Context, siteID int64, endpointID string, page int, query url.Values, project func(T) (V, error)) (platform.PageResult[V], error) {
	q := url.Values{}
	for k, vals := range query {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	q.Set("page", strconv.Itoa(page))
	q.Set("page_size", strconv.Itoa(platform.PageSize))
	input, err := siteQueryAs[sitecall.PoolPage[T]](h, ctx, siteID, endpointID, nil, q, poolReadTimeout)
	if err != nil {
		return platform.PageResult[V]{}, err
	}
	if input.Total != nil && *input.Total < 0 {
		return platform.PageResult[V]{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	pages := -1
	if input.Pages != nil {
		pages = *input.Pages
	} else if input.Total != nil {
		pages = int((*input.Total + int64(platform.PageSize) - 1) / int64(platform.PageSize))
	}
	if pages < 0 || len(input.Items) > platform.PageSize {
		return platform.PageResult[V]{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	items, err := platform.ProjectList(input.Items, project)
	if err != nil {
		return platform.PageResult[V]{}, err
	}
	return platform.PageResult[V]{Items: items, More: page < pages, Pages: pages, Total: input.Total}, nil
}

func idPathParams(id int64) map[string]string {
	return map[string]string{"id": strconv.FormatInt(id, 10)}
}

func (h *handler) todayLocalDay() string {
	loc := h.s.UsageZone()
	if loc == nil {
		loc = time.Local
	}
	return time.Now().In(loc).Format("2006-01-02")
}

func microsToUSD(m int64) float64 {
	return float64(m) / 1_000_000.0
}

func parseSiteIDFromQuery(query url.Values) (int64, error) {
	raw := query.Get("site")
	if raw == "" {
		raw = query.Get("site_id")
	}
	if raw == "" {
		return 0, platform.FailField("site", "缺少 site 参数")
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, platform.FailField("site", "site 参数必须为正整数")
	}
	return id, nil
}
