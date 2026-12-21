package observe

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

func dashboardKeys(s *core.Server, ctx context.Context, allSites bool, siteIDs []int64, target int64, page int) (platform.PageResult[platform.NamedItem], error) {
	out := platform.PageResult[platform.NamedItem]{Items: []platform.NamedItem{}}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return out, nil
	}
	q := s.Database.SiteAPIKey.Query().Where(siteapikey.StatusNEQ("deleted"))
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
	// Historical usage lookup intentionally retains deleted API key tombstones
	// so operators can inspect past usage; display labels annotate deleted keys.
	// catalog:history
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
			// Retain deleted keys owned by the user for historical usage attribution.
			// catalog:history
			kq := s.Database.SiteAPIKey.Query().Where(siteapikey.UserIDEQ(target))
			if !allSites {
				kq = kq.Where(siteapikey.SiteIDIn(siteIDs...))
			}
			keyRows, err := kq.
				Select(siteapikey.FieldKeyID).
				Limit(500).
				All(ctx)
			if err != nil {
				return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			if len(keyRows) == 0 {
				return out, nil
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
		keyLabels, err := loadUsageKeyLabels(ctx, s, allSites, siteIDs, rows)
		if err != nil {
			return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		for _, r := range rows {
			costMicros := r.ActualMicros
			read, write := r.CacheReadTokens, r.CacheWriteTokens
			keyName := keyLabels[fleetstore.KeyRef{SiteID: r.SiteID, KeyID: r.KeyID}]
			if keyName == "" {
				keyName = "未知"
			}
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
				KeyName:    keyName,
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
	groupLabels, accountLabels, err := loadUsageEntityLabels(ctx, s, allSites, siteIDs, rows)
	if err != nil {
		return out, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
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
			CacheRead:   &read,
			CacheWrite:  &write,
			GroupID:     &gid,
			GroupName:   groupLabels[fleetstore.KeyRef{SiteID: r.SiteID, KeyID: gid}],
			AccountID:   &aid,
			AccountName: accountLabels[fleetstore.KeyRef{SiteID: r.SiteID, KeyID: aid}],
		})
	}
	t := int64(total)
	out.Total = &t
	out.Pages = (total + platform.PageSize - 1) / platform.PageSize
	return out, nil
}

// loadUsageKeyLabels resolves display labels for a page of historical UsageKeyHour rows,
// retaining deleted SiteAPIKey tombstones and annotating them with "（已删除）".
func loadUsageKeyLabels(ctx context.Context, s *core.Server, allSites bool, siteIDs []int64, rows []*ent.UsageKeyHour) (map[fleetstore.KeyRef]string, error) {
	labels := make(map[fleetstore.KeyRef]string, len(rows))
	if len(rows) == 0 || s == nil || s.Database == nil {
		return labels, nil
	}
	seen := make(map[int64]struct{}, len(rows))
	keyIDs := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.KeyID <= 0 {
			continue
		}
		if _, ok := seen[r.KeyID]; ok {
			continue
		}
		seen[r.KeyID] = struct{}{}
		keyIDs = append(keyIDs, r.KeyID)
	}
	if len(keyIDs) == 0 {
		return labels, nil
	}
	// catalog:history
	q := s.Database.SiteAPIKey.Query().Where(siteapikey.KeyIDIn(keyIDs...))
	if !allSites {
		q = q.Where(siteapikey.SiteIDIn(siteIDs...))
	}
	keys, err := q.Select(
		siteapikey.FieldSiteID,
		siteapikey.FieldKeyID,
		siteapikey.FieldName,
		siteapikey.FieldMask,
		siteapikey.FieldStatus,
	).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		ref := fleetstore.KeyRef{SiteID: k.SiteID, KeyID: k.KeyID}
		labels[ref] = formatUsageKeyLabel(k.KeyID, k.Name, k.Mask, k.Status)
	}
	return labels, nil
}

// loadUsageEntityLabels resolves display labels for a page of historical UsageHour rows,
// retaining deleted SiteGroup/SiteAccount tombstones and annotating them with "（已删除）".
func loadUsageEntityLabels(ctx context.Context, s *core.Server, allSites bool, siteIDs []int64, rows []*ent.UsageHour) (map[fleetstore.KeyRef]string, map[fleetstore.KeyRef]string, error) {
	groupLabels := make(map[fleetstore.KeyRef]string, len(rows))
	accountLabels := make(map[fleetstore.KeyRef]string, len(rows))
	if len(rows) == 0 || s == nil || s.Database == nil {
		return groupLabels, accountLabels, nil
	}
	seenG := make(map[int64]struct{}, len(rows))
	seenA := make(map[int64]struct{}, len(rows))
	groupIDs := make([]int64, 0, len(rows))
	accountIDs := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.GroupID > 0 {
			if _, ok := seenG[r.GroupID]; !ok {
				seenG[r.GroupID] = struct{}{}
				groupIDs = append(groupIDs, r.GroupID)
			}
		}
		if r.AccountID > 0 {
			if _, ok := seenA[r.AccountID]; !ok {
				seenA[r.AccountID] = struct{}{}
				accountIDs = append(accountIDs, r.AccountID)
			}
		}
	}
	if len(groupIDs) > 0 {
		// catalog:history
		gq := s.Database.SiteGroup.Query().Where(sitegroup.GroupIDIn(groupIDs...))
		if !allSites {
			gq = gq.Where(sitegroup.SiteIDIn(siteIDs...))
		}
		groups, err := gq.Select(sitegroup.FieldSiteID, sitegroup.FieldGroupID, sitegroup.FieldName, sitegroup.FieldStatus).All(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, g := range groups {
			ref := fleetstore.KeyRef{SiteID: g.SiteID, KeyID: g.GroupID}
			label := strings.TrimSpace(g.Name)
			if label == "" {
				label = "未知"
			}
			if g.Status == "deleted" {
				label += "（已删除）"
			}
			groupLabels[ref] = label
		}
	}
	if len(accountIDs) > 0 {
		// catalog:history
		aq := s.Database.SiteAccount.Query().Where(siteaccount.AccountIDIn(accountIDs...))
		if !allSites {
			aq = aq.Where(siteaccount.SiteIDIn(siteIDs...))
		}
		accounts, err := aq.Select(siteaccount.FieldSiteID, siteaccount.FieldAccountID, siteaccount.FieldName, siteaccount.FieldStatus).All(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, a := range accounts {
			ref := fleetstore.KeyRef{SiteID: a.SiteID, KeyID: a.AccountID}
			label := strings.TrimSpace(a.Name)
			if label == "" {
				label = "未知"
			}
			if a.Status == "deleted" {
				label += "（已删除）"
			}
			accountLabels[ref] = label
		}
	}
	return groupLabels, accountLabels, nil
}

func formatUsageKeyLabel(keyID int64, name, mask, status string) string {
	_ = keyID
	label := strings.TrimSpace(name)
	if label == "" {
		label = strings.TrimSpace(mask)
	}
	if label == "" {
		label = "未知"
	}
	if status == "deleted" {
		return label + "（已删除）"
	}
	return label
}
