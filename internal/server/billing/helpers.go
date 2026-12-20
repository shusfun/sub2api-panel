package billing

import (
	"context"
	"math"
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
	redeemCallTimeout = 30 * time.Second

	microScaleInt int64 = 1_000_000
	microScaleF64       = 1_000_000.0
)

func microsToUSD(micros int64) float64 {
	return float64(micros) / microScaleF64
}

func usdToMicros(usd float64) int64 {
	if math.IsNaN(usd) || math.IsInf(usd, 0) {
		return 0
	}
	return int64(math.Round(usd * microScaleF64))
}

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

func (h *handler) authorizeSiteAny(r *http.Request, a core.SessionAuth, actions ...string) (int64, error) {
	siteID, err := h.s.ResolveSiteID(r.Context(), r, a.Operator)
	if err != nil {
		return 0, err
	}
	for _, action := range actions {
		if platform.Can(a.Operator, action, siteID) {
			return siteID, nil
		}
	}
	return 0, platform.Fail(http.StatusForbidden, "not_allowed")
}

// resolveOptionalSites resolves a single target site when ?site_key is supplied
// (rejecting legacy ?site / ?site_id with 400 via ResolveSiteID), or returns the
// operator's allowed site IDs (allSites=true means unrestricted).
func (h *handler) resolveOptionalSites(r *http.Request, a core.SessionAuth, action string) (allSites bool, siteIDs []int64, err error) {
	if r != nil && r.URL != nil && (r.URL.Query().Has("site_key") || r.URL.Query().Has("site") || r.URL.Query().Has("site_id")) {
		siteID, err := h.authorizeSite(r, a, action)
		if err != nil {
			return false, nil, err
		}
		return false, []int64{siteID}, nil
	}
	allSites, siteIDs = platform.AllowedSiteIDs(a.Operator, action)
	if !allSites && len(siteIDs) == 0 {
		return false, nil, platform.Fail(http.StatusForbidden, "forbidden")
	}
	return allSites, siteIDs, nil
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
	if query == nil {
		query = url.Values{}
	} else {
		cp := make(url.Values, len(query))
		for k, vals := range query {
			dup := make([]string, len(vals))
			copy(dup, vals)
			cp[k] = dup
		}
		query = cp
	}
	query.Set("page", strconv.Itoa(page))
	query.Set("page_size", strconv.Itoa(platform.PageSize))
	rawPage, err := siteQueryAs[sitecall.PageView[T]](ctx, s, siteID, endpointID, nil, query)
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

func idParam(id int64) map[string]string {
	return map[string]string{"id": strconv.FormatInt(id, 10)}
}
