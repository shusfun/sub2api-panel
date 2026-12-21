package observe

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func dashboardKeys(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, target int64, page int) (platform.PageResult[platform.NamedItem], error) {
	out := platform.PageResult[platform.NamedItem]{Items: []platform.NamedItem{}}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return out, nil
	}
	q := s.Database.SiteAPIKey.Query()
	if !allSites {
		q = q.Where(siteapikey.SiteIDIn(siteIDs...))
	}
	if target > 0 {
		q = q.Where(siteapikey.UserIDEQ(target))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	offset := (page - 1) * platform.PageSize
	rows, err := q.Order(siteapikey.ByKeyID()).Offset(offset).Limit(platform.PageSize + 1).All(ctx)
	if err != nil {
		return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	more := len(rows) > platform.PageSize
	if more {
		rows = rows[:platform.PageSize]
	}
	for _, r := range rows {
		name := r.Name
		if name == "" {
			name = r.Mask
		}
		out.Items = append(out.Items, platform.NamedItem{ID: r.KeyID, Name: name})
	}
	t := int64(total)
	out.Total = &t
	out.More = more
	out.Pages = (total + platform.PageSize - 1) / platform.PageSize
	return out, nil
}

func adminDashboardKeys(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, r.URL.Query())
		if err != nil {
			return err
		}
		target, err := usageTarget(r.URL.Query(), a.Operator.ID)
		if err != nil {
			return err
		}
		page, err := platform.RequestedPage(r)
		if err != nil {
			return err
		}
		result, err := dashboardKeys(s, r.Context(), allSites, siteIDs, target, page)
		return platform.Send(w, http.StatusOK, result, err)
	}
}

func verifyDashboardKey(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, target int64, key int64) error {
	if key == 0 {
		return nil
	}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	q := s.Database.SiteAPIKey.Query().Where(siteapikey.KeyIDEQ(key))
	if !allSites {
		q = q.Where(siteapikey.SiteIDIn(siteIDs...))
	}
	if target > 0 {
		q = q.Where(siteapikey.UserIDEQ(target))
	}
	exists, err := q.Exist(ctx)
	if err != nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if !exists {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	return nil
}

// AdminUsageQuery validates and normalizes usage query parameters against the
// operator's authorized sites in center PostgreSQL.
func AdminUsageQuery(s *core.Server, ctx context.Context, a core.SessionAuth, raw url.Values) (url.Values, error) {
	query := make(url.Values, len(raw)+1)
	for k, v := range raw {
		query[k] = append([]string(nil), v...)
	}
	allSites, siteIDs, err := resolveObserveSiteScope(ctx, s, a.Operator, query)
	if err != nil {
		return nil, err
	}
	target, err := usageTarget(query, 0)
	if err != nil {
		return nil, err
	}
	filter, err := ParseUsageFilter(query, time.Now().In(s.UsageZone()), false)
	if err != nil {
		return nil, err
	}
	if err := verifyDashboardKey(s, ctx, allSites, siteIDs, target, filter.Key); err != nil {
		return nil, err
	}
	if target == 0 {
		query.Set("user_id", "all")
	} else {
		query.Set("user_id", strconv.FormatInt(target, 10))
	}
	return query, nil
}

func adminDashboardUsage(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, r.URL.Query())
		if err != nil {
			return err
		}
		target, err := usageTarget(r.URL.Query(), 0)
		if err != nil {
			return err
		}
		page, err := platform.RequestedPage(r)
		if err != nil {
			return err
		}
		filter, err := ParseUsageFilter(r.URL.Query(), time.Now().In(s.UsageZone()), false)
		if err != nil {
			return err
		}
		if err := verifyDashboardKey(s, r.Context(), allSites, siteIDs, target, filter.Key); err != nil {
			return err
		}
		result, err := queryRollupRecords(r.Context(), s, allSites, siteIDs, target, filter, page)
		return platform.Send(w, http.StatusOK, result, err)
	}
}

// queryRollupRecords serves paginated usage records derived strictly from center
// rollup tables (UsageHour / UsageKeyHour), never storing or exposing raw request logs.
func queryRollupRecords(ctx context.Context, s *core.Server, allSites bool, siteIDs []int64, target int64, filter UsageFilter, page int) (platform.PageResult[UsageRecord], error) {
	out := platform.PageResult[UsageRecord]{Items: []UsageRecord{}}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return out, nil
	}
	loc := timezoneLocation(filter.Timezone)
	var startUnix, endUnix int64
	if !filter.Start.IsZero() {
		startUnix = filter.Start.UTC().Truncate(time.Hour).Unix()
		endUnix = filter.End.AddDate(0, 0, 1).UTC().Truncate(time.Hour).Unix()
	}

	offset := (page - 1) * platform.PageSize
	if filter.Key > 0 || target > 0 {
		q := s.Database.UsageKeyHour.Query()
		if !allSites {
			q = q.Where(usagekeyhour.SiteIDIn(siteIDs...))
		}
		if filter.Key > 0 {
			q = q.Where(usagekeyhour.KeyIDEQ(filter.Key))
		} else if target > 0 {
			keyRows, err := s.Database.SiteAPIKey.Query().
				Where(siteapikey.UserIDEQ(target)).
				Select(siteapikey.FieldKeyID).
				Limit(500).
				All(ctx)
			if err != nil || len(keyRows) == 0 {
				return out, err
			}
			kids := make([]int64, 0, len(keyRows))
			for _, k := range keyRows {
				kids = append(kids, k.KeyID)
			}
			q = q.Where(usagekeyhour.KeyIDIn(kids...))
		}
		if filter.Model != "" {
			q = q.Where(usagekeyhour.ModelEQ(filter.Model))
		}
		if startUnix > 0 {
			q = q.Where(usagekeyhour.HourGTE(startUnix), usagekeyhour.HourLT(endUnix))
		}
		total, err := q.Clone().Count(ctx)
		if err != nil {
			return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		rows, err := q.Order(usagekeyhour.ByHour()).Offset(offset).Limit(platform.PageSize + 1).All(ctx)
		if err != nil {
			return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		out.More = len(rows) > platform.PageSize
		if out.More {
			rows = rows[:platform.PageSize]
		}
		for _, r := range rows {
			costMicros := r.ActualMicros
			read, write := r.CacheReadTokens, r.CacheWriteTokens
			out.Items = append(out.Items, UsageRecord{
				UsageView: UsageView{
					ID:         int64(r.ID),
					Model:      r.Model,
					Created:    time.Unix(r.Hour, 0).In(loc),
					Input:      r.InputTokens,
					Output:     r.OutputTokens,
					CostMicros: &costMicros,
				},
				CacheRead:  &read,
				CacheWrite: &write,
				KeyID:      r.KeyID,
				KeyName:    "Key #" + strconv.FormatInt(r.KeyID, 10),
			})
		}
		t := int64(total)
		out.Total = &t
		out.Pages = (total + platform.PageSize - 1) / platform.PageSize
		return out, nil
	}

	q := s.Database.UsageHour.Query()
	if !allSites {
		q = q.Where(usagehour.SiteIDIn(siteIDs...))
	}
	if filter.Group > 0 {
		q = q.Where(usagehour.GroupIDEQ(filter.Group))
	}
	if filter.Account > 0 {
		q = q.Where(usagehour.AccountIDEQ(filter.Account))
	}
	if filter.Model != "" {
		q = q.Where(usagehour.ModelEQ(filter.Model))
	}
	if startUnix > 0 {
		q = q.Where(usagehour.HourGTE(startUnix), usagehour.HourLT(endUnix))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	rows, err := q.Order(usagehour.ByHour()).Offset(offset).Limit(platform.PageSize + 1).All(ctx)
	if err != nil {
		return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	out.More = len(rows) > platform.PageSize
	if out.More {
		rows = rows[:platform.PageSize]
	}
	for _, r := range rows {
		costMicros := r.ActualMicros
		read, write := r.CacheReadTokens, r.CacheWriteTokens
		gid, aid := r.GroupID, r.AccountID
		out.Items = append(out.Items, UsageRecord{
			UsageView: UsageView{
				ID:         int64(r.ID),
				Model:      r.Model,
				Created:    time.Unix(r.Hour, 0).In(loc),
				Input:      r.InputTokens,
				Output:     r.OutputTokens,
				CostMicros: &costMicros,
			},
			CacheRead:  &read,
			CacheWrite: &write,
			GroupID:    &gid,
			AccountID:  &aid,
		})
	}
	t := int64(total)
	out.Total = &t
	out.Pages = (total + platform.PageSize - 1) / platform.PageSize
	return out, nil
}
