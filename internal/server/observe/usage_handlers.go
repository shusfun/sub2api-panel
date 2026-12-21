package observe

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

// BuildAdminUsageSummary aggregates usage trend, totals, model ranking, and optional
// user ranking strictly from center PostgreSQL rollup tables (UsageDay/UsageHour/UsageKeyHour).
func BuildAdminUsageSummary(s *core.Server, ctx context.Context, op platform.OperatorPrincipal, query url.Values, page int) (UsageSummary, error) {
	allSites, siteIDs, err := resolveObserveSiteScope(ctx, s, op, query)
	if err != nil {
		return UsageSummary{}, err
	}
	filter, err := ParseUsageFilter(query, time.Now().In(s.UsageZone()), !query.Has("model") || !query.Has("start_date") && !query.Has("period"))
	if err != nil {
		return UsageSummary{}, err
	}
	var userID int64
	if rawUser := query.Get("user_id"); rawUser != "" && rawUser != "all" {
		userID, err = strconv.ParseInt(rawUser, 10, 64)
		if err != nil || userID < 1 || len(query["user_id"]) != 1 {
			return UsageSummary{}, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	summary := UsageSummary{
		Timezone:    filter.Timezone,
		Start:       filter.Start.Format(UsageDateLayout),
		End:         filter.End.Format(UsageDateLayout),
		Granularity: filter.Granularity,
		Buckets:     UsageWindows(filter),
		Days:        []UsageDay{},
		Models:      platform.PageResult[UsageModel]{Items: []UsageModel{}},
		Ranking:     []UsageModel{},
		ModelSeries: UsageModelSeries{Buckets: []UsageModelBucket{}},
		expected:    make(map[string]UsageTotals),
	}
	if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
		return summary, nil
	}

	layout := UsageDateLayout
	if filter.Granularity == "hour" {
		layout = UsageHourLayout
	}
	loc := filter.Start.Location()
	byBucket := make(map[string]UsageTotals)
	type modelAgg struct {
		reqs, tokens, actualMicros int64
	}
	byModel := make(map[string]*modelAgg)
	byBucketModels := make(map[string]map[string]*modelAgg)

	addEntry := func(bucketLabel, dayLabel, model string, reqs, inTok, outTok, cacheRead, cacheWrite, actualMicros int64) {
		pt := UsageTotals{
			UsageTokens: UsageTokens{Input: inTok, Output: outTok, CacheRead: cacheRead, CacheWrite: cacheWrite},
			Requests:    reqs,
			CostMicros:  actualMicros,
		}
		cur := byBucket[bucketLabel]
		cur.add(pt)
		byBucket[bucketLabel] = cur

		daily := summary.expected[dayLabel]
		daily.add(pt)
		summary.expected[dayLabel] = daily

		summary.Totals.add(pt)
		if model != "" {
			tok := inTok + outTok + cacheRead + cacheWrite
			ma := byModel[model]
			if ma == nil {
				ma = &modelAgg{}
				byModel[model] = ma
			}
			ma.reqs += reqs
			ma.tokens += tok
			ma.actualMicros += actualMicros

			if byBucketModels[bucketLabel] == nil {
				byBucketModels[bucketLabel] = make(map[string]*modelAgg)
			}
			bma := byBucketModels[bucketLabel][model]
			if bma == nil {
				bma = &modelAgg{}
				byBucketModels[bucketLabel][model] = bma
			}
			bma.reqs += reqs
			bma.tokens += tok
			bma.actualMicros += actualMicros
		}
	}

	useKeyTable := filter.Key > 0 || userID > 0
	if filter.Granularity == "hour" || useKeyTable || filter.Group > 0 {
		startUnix := filter.Start.UTC().Truncate(time.Hour).Unix()
		endUnix := filter.End.AddDate(0, 0, 1).UTC().Truncate(time.Hour).Unix()
		if useKeyTable {
			var kids []int64
			if filter.Key > 0 {
				kids = []int64{filter.Key}
				// catalog:history
				fkq := s.Database.SiteAPIKey.Query().Where(siteapikey.KeyIDEQ(filter.Key))
				if !allSites {
					fkq = fkq.Where(siteapikey.SiteIDIn(siteIDs...))
				}
				if userID > 0 {
					fkq = fkq.Where(siteapikey.UserIDEQ(userID))
				}
				if k, kErr := fkq.
					Select(siteapikey.FieldKeyID, siteapikey.FieldName, siteapikey.FieldMask, siteapikey.FieldStatus).
					Order(siteapikey.BySiteID()).
					First(ctx); kErr == nil {
					summary.FilteredKeyName = formatUsageKeyLabel(k.KeyID, k.Name, k.Mask, k.Status)
				}
			} else if userID > 0 {
				// catalog:history
				kq := s.Database.SiteAPIKey.Query().Where(siteapikey.UserIDEQ(userID))
				if !allSites {
					kq = kq.Where(siteapikey.SiteIDIn(siteIDs...))
				}
				keys, kErr := kq.Select(siteapikey.FieldKeyID).Limit(500).All(ctx)
				if kErr == nil {
					for _, k := range keys {
						kids = append(kids, k.KeyID)
					}
				}
			}
			if len(kids) > 0 {
				q := s.Database.UsageKeyHour.Query().Where(
					usagekeyhour.KeyIDIn(kids...),
					usagekeyhour.HourGTE(startUnix),
					usagekeyhour.HourLT(endUnix),
				)
				if !allSites {
					q = q.Where(usagekeyhour.SiteIDIn(siteIDs...))
				}
				if filter.Model != "" {
					q = q.Where(usagekeyhour.ModelEQ(filter.Model))
				}
				rows, rErr := q.Limit(50000).All(ctx)
				if rErr != nil {
					return summary, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
				}
				for _, r := range rows {
					t := time.Unix(r.Hour, 0).In(loc)
					addEntry(t.Format(layout), t.Format(UsageDateLayout), r.Model, r.Requests, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, r.ActualMicros)
				}
			}
		} else {
			q := s.Database.UsageHour.Query().Where(
				usagehour.HourGTE(startUnix),
				usagehour.HourLT(endUnix),
			)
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
			rows, rErr := q.Limit(50000).All(ctx)
			if rErr != nil {
				return summary, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
			}
			for _, r := range rows {
				t := time.Unix(r.Hour, 0).In(loc)
				addEntry(t.Format(layout), t.Format(UsageDateLayout), r.Model, r.Requests, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, r.ActualMicros)
			}
		}
	} else {
		q := s.Database.UsageDay.Query().Where(
			usageday.DimensionEQ(usageday.DimensionAccount),
			usageday.DayGTE(summary.Start),
			usageday.DayLTE(summary.End),
		)
		if !allSites {
			q = q.Where(usageday.SiteIDIn(siteIDs...))
		}
		if filter.Account > 0 {
			q = q.Where(usageday.RefIDEQ(filter.Account))
		}
		if filter.Model != "" {
			q = q.Where(usageday.ModelEQ(filter.Model))
		}
		rows, rErr := q.Limit(50000).All(ctx)
		if rErr != nil {
			return summary, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		for _, r := range rows {
			addEntry(r.Day, r.Day, r.Model, r.Requests, r.InputTokens, r.OutputTokens, r.CacheReadTokens, r.CacheWriteTokens, r.ActualMicros)
		}
	}

	for i, bucket := range summary.Buckets {
		label := bucket.Start.Format(layout)
		entry := byBucket[label]
		if filter.Granularity != "hour" {
			summary.Days = append(summary.Days, UsageDay{Date: label, UsageTokens: entry.UsageTokens, Requests: entry.Requests, CostMicros: entry.CostMicros})
		}
		summary.Buckets[i].UsageTotals = entry
	}

	models := make([]UsageModel, 0, len(byModel))
	for name, ma := range byModel {
		models = append(models, UsageModel{Model: name, Requests: ma.reqs, Tokens: ma.tokens, CostMicros: ma.actualMicros})
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Tokens == models[j].Tokens {
			return models[i].Model < models[j].Model
		}
		return models[i].Tokens > models[j].Tokens
	})
	start := min((page-1)*platform.PageSize, len(models))
	end := min(start+platform.PageSize, len(models))
	totalPages := (len(models) + platform.PageSize - 1) / platform.PageSize
	summary.Models = platform.PageResult[UsageModel]{Items: models[start:end], More: end < len(models), Pages: totalPages}
	summary.Ranking = models

	if query.Get("analysis") == "models" {
		dayCount := 0
		for d := filter.Start; !d.After(filter.End); d = d.AddDate(0, 0, 1) {
			dayCount++
		}
		summary.ModelSeries.TotalDays = dayCount
		summary.ModelSeries.ReadyDays = dayCount
		for _, bucket := range summary.Buckets {
			label := bucket.Start.Format(layout)
			bm := byBucketModels[label]
			list := make([]UsageModel, 0, len(bm))
			for name, ma := range bm {
				list = append(list, UsageModel{Model: name, Requests: ma.reqs, Tokens: ma.tokens, CostMicros: ma.actualMicros})
			}
			sort.Slice(list, func(i, j int) bool { return list[i].Model < list[j].Model })
			summary.ModelSeries.Buckets = append(summary.ModelSeries.Buckets, UsageModelBucket{Start: bucket.Start, Models: list})
		}
	}

	if userID == 0 {
		if topUsers, userTotals, uErr := computeUserRankingAndTotals(ctx, s, allSites, siteIDs, summary.Start, summary.End, 12); uErr == nil {
			users := make([]UsageUserRank, 0, len(topUsers))
			for _, u := range topUsers {
				users = append(users, UsageUserRank{
					UserID:     u.UserID,
					Email:      u.Email,
					Requests:   u.Requests,
					Tokens:     u.Tokens,
					CostMicros: u.CostMicros,
				})
			}
			summary.UserRanking = users
			summary.UserRankingTotal = &userTotals
		}
	}
	return summary, nil
}

func adminUsageSummaryHandler(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		page, err := platform.RequestedPage(r)
		if err != nil {
			return err
		}
		query, err := AdminUsageQuery(s, r.Context(), a, r.URL.Query())
		if err != nil {
			return err
		}
		result, err := BuildAdminUsageSummary(s, r.Context(), a.Operator, query, page)
		return platform.Send(w, http.StatusOK, result, err)
	}
}

func adminUsage(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, r.URL.Query())
		if err != nil {
			return err
		}
		page, err := platform.RequestedPage(r)
		if err != nil {
			return err
		}
		id, err := platform.PathID(r, "user")
		if err != nil {
			return err
		}
		filter, err := ParseUsageFilter(r.URL.Query(), time.Now().In(s.UsageZone()), false)
		if err != nil {
			return err
		}
		rows, err := queryRollupRecords(r.Context(), s, allSites, siteIDs, id, filter, page)
		return platform.Send(w, http.StatusOK, rows, err)
	}
}

type usageUserOption struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}

func adminUsageUsers(s *core.Server) core.Task {
	return func(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
		allSites, siteIDs, err := resolveObserveSiteScope(r.Context(), s, a.Operator, r.URL.Query())
		if err != nil {
			return err
		}
		page, params, err := platform.ListQuery(r, "search")
		if err != nil {
			return err
		}
		out := platform.PageResult[usageUserOption]{Items: []usageUserOption{}}
		if s == nil || s.Database == nil || (!allSites && len(siteIDs) == 0) {
			platform.WriteJSON(w, http.StatusOK, out)
			return nil
		}
		q := s.Database.SiteUser.Query().Where(siteuser.DeletedEQ(false))
		if !allSites {
			q = q.Where(siteuser.SiteIDIn(siteIDs...))
		}
		if search := strings.TrimSpace(params.Get("search")); search != "" {
			q = q.Where(siteuser.Or(siteuser.EmailContainsFold(search), siteuser.UsernameContainsFold(search)))
		}
		total, err := q.Clone().Count(r.Context())
		if err != nil {
			return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		offset := (page - 1) * platform.PageSize
		rows, err := q.Order(siteuser.ByUserID()).Offset(offset).Limit(platform.PageSize + 1).All(r.Context())
		if err != nil {
			return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
		}
		out.More = len(rows) > platform.PageSize
		if out.More {
			rows = rows[:platform.PageSize]
		}
		for _, u := range rows {
			label := strings.TrimSpace(u.Email)
			if label == "" {
				label = strings.TrimSpace(u.Username)
			}
			if label == "" {
				continue
			}
			out.Items = append(out.Items, usageUserOption{ID: u.UserID, Email: label})
		}
		t := int64(total)
		out.Total = &t
		out.Pages = (total + platform.PageSize - 1) / platform.PageSize
		platform.WriteJSON(w, http.StatusOK, out)
		return nil
	}
}
