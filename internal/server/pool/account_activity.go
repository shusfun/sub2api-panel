package pool

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteaccountgroup"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const maxActivitySnapshotRows = 500

func AccountActivityPage(s *core.Server, r *http.Request, _ string) (platform.PageResult[AccountAdminView], error) {
	if r == nil || r.URL == nil {
		return platform.PageResult[AccountAdminView]{}, platform.FailField("site_key", "缺少 site_key 参数")
	}
	if r.URL.Query().Has("site") || r.URL.Query().Has("site_id") {
		return platform.PageResult[AccountAdminView]{}, platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
	}
	siteID, err := platform.LookupSiteIDByKey(r.Context(), s.Database, strings.TrimSpace(r.URL.Query().Get("site_key")))
	if err != nil {
		return platform.PageResult[AccountAdminView]{}, err
	}
	return (&handler{s: s}).accountActivityPage(r, siteID)
}

func (h *handler) accountActivityPage(r *http.Request, siteID int64) (platform.PageResult[AccountAdminView], error) {
	page, query, err := platform.ListQuery(r, "search", "platform", "type", "status", "group", "proxy_id")
	if err != nil {
		return platform.PageResult[AccountAdminView]{}, err
	}
	ctx := r.Context()
	rows, err := h.filteredAccounts(ctx, siteID, query)
	if err != nil {
		return platform.PageResult[AccountAdminView]{}, err
	}
	if len(rows) > 0 {
		activity, actErr := h.accountConcurrency(ctx, siteID)
		if actErr != nil {
			if ctx.Err() != nil {
				return platform.PageResult[AccountAdminView]{}, ctx.Err()
			}
			activity = nil
		}
		for i := range rows {
			count, ok := activity[rows[i].ID]
			known := ok
			rows[i].ActivityKnown = &known
			rows[i].CurrentConcurrency = count
		}
		SortAccountsByActivity(rows)
	}
	start := min((page-1)*platform.PageSize, len(rows))
	end := min(start+platform.PageSize, len(rows))
	items := rows[start:end]
	h.withDayStats(ctx, siteID, items)
	h.applyBalanceSnapshots(items)
	h.applyAccountLinks(ctx, siteID, items)
	return platform.PageResult[AccountAdminView]{
		Items: items,
		More:  end < len(rows),
		Pages: (len(rows) + platform.PageSize - 1) / platform.PageSize,
	}, nil
}

func (h *handler) filteredAccounts(ctx context.Context, siteID int64, query url.Values) ([]AccountAdminView, error) {
	proxyID := int64(0)
	if raw := query.Get("proxy_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 1 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		proxyID = parsed
		query.Del("proxy_id")
	}
	if h.s.GateHub != nil {
		q := url.Values{}
		for k, vals := range query {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
		q.Set("sort_by", "id")
		q.Set("sort_order", "asc")
		const batch = 100
		const maxPages = 100
		q.Set("page_size", strconv.Itoa(batch))
		rows := make([]AccountAdminView, 0)
		seen := make(map[int64]bool)
		for cursor := 1; ; cursor++ {
			q.Set("page", strconv.Itoa(cursor))
			raw, err := siteQueryAs[sitecall.PoolPage[sitecall.PoolAccountView]](h, ctx, siteID, "pool.accounts.list", nil, q, poolReadTimeout)
			if err != nil {
				return nil, err
			}
			pages := -1
			if raw.Pages != nil {
				pages = *raw.Pages
			} else if raw.Total != nil && *raw.Total >= 0 {
				pages = int((*raw.Total + batch - 1) / batch)
			}
			if pages < 0 || pages > maxPages || len(raw.Items) > batch {
				return nil, platform.Fail(http.StatusBadGateway, "invalid_upstream")
			}
			for _, item := range raw.Items {
				if seen[item.ID] || proxyID > 0 && (item.ProxyID == nil || *item.ProxyID != proxyID) {
					continue
				}
				row, err := projectPoolAccount(item)
				if err != nil {
					return nil, err
				}
				seen[row.ID] = true
				rows = append(rows, row)
			}
			if cursor >= pages {
				break
			}
		}
		return rows, nil
	}
	if proxyID > 0 {
		return []AccountAdminView{}, nil
	}
	return h.accountsFromCenterDB(ctx, siteID, query)
}

func (h *handler) accountsFromCenterDB(ctx context.Context, siteID int64, query url.Values) ([]AccountAdminView, error) {
	if h.s.Database == nil || siteID <= 0 {
		return []AccountAdminView{}, nil
	}
	q := h.s.Database.SiteAccount.Query().Where(siteaccount.SiteIDEQ(siteID))
	if plat := strings.TrimSpace(query.Get("platform")); plat != "" {
		q = q.Where(siteaccount.PlatformEQ(plat))
	}
	if typ := strings.TrimSpace(query.Get("type")); typ != "" {
		q = q.Where(siteaccount.AccountTypeEQ(typ))
	}
	if st := strings.TrimSpace(query.Get("status")); st != "" {
		q = q.Where(siteaccount.StatusEQ(st))
	}
	if search := strings.TrimSpace(query.Get("search")); search != "" {
		q = q.Where(siteaccount.NameContainsFold(search))
	}
	if rawGroup := strings.TrimSpace(query.Get("group")); rawGroup != "" {
		gid, err := strconv.ParseInt(rawGroup, 10, 64)
		if err != nil || gid < 1 {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		members, err := h.s.Database.SiteAccountGroup.Query().
			Where(siteaccountgroup.SiteIDEQ(siteID), siteaccountgroup.GroupIDEQ(gid)).
			Limit(maxActivitySnapshotRows).
			All(ctx)
		if err != nil {
			return nil, err
		}
		accIDs := make([]int64, 0, len(members))
		for _, m := range members {
			accIDs = append(accIDs, m.AccountID)
		}
		if len(accIDs) == 0 {
			return []AccountAdminView{}, nil
		}
		q = q.Where(siteaccount.AccountIDIn(accIDs...))
	}
	records, err := q.Order(siteaccount.ByPriority(), siteaccount.ByAccountID()).Limit(maxActivitySnapshotRows).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []AccountAdminView{}, nil
	}
	accIDs := make([]int64, 0, len(records))
	for _, rec := range records {
		accIDs = append(accIDs, rec.AccountID)
	}
	groupByID := map[int64]string{}
	if groups, err := h.s.Database.SiteGroup.Query().
		Where(sitegroup.SiteIDEQ(siteID)).
		Limit(500).
		All(ctx); err == nil {
		for _, g := range groups {
			groupByID[g.GroupID] = g.Name
		}
	}
	accGroups := map[int64][]int64{}
	if memberships, err := h.s.Database.SiteAccountGroup.Query().
		Where(siteaccountgroup.SiteIDEQ(siteID), siteaccountgroup.AccountIDIn(accIDs...)).
		Limit(2000).
		All(ctx); err == nil {
		for _, m := range memberships {
			accGroups[m.AccountID] = append(accGroups[m.AccountID], m.GroupID)
		}
	}
	out := make([]AccountAdminView, 0, len(records))
	for _, rec := range records {
		gIDs := accGroups[rec.AccountID]
		if gIDs == nil {
			gIDs = []int64{}
		}
		gItems := make([]platform.NamedItem, 0, len(gIDs))
		for _, gid := range gIDs {
			gItems = append(gItems, platform.NamedItem{ID: gid, Name: groupByID[gid]})
		}
		updatedAt := ""
		if rec.SiteUpdatedAt > 0 {
			updatedAt = time.Unix(rec.SiteUpdatedAt, 0).UTC().Format(time.RFC3339)
		} else if rec.UpdatedAt > 0 {
			updatedAt = time.Unix(rec.UpdatedAt, 0).UTC().Format(time.RFC3339)
		}
		out = append(out, AccountAdminView{
			ID:                rec.AccountID,
			Name:              rec.Name,
			Platform:          rec.Platform,
			Type:              rec.AccountType,
			CredentialsStatus: map[string]bool{},
			GroupIDs:          gIDs,
			Groups:            gItems,
			Concurrency:       rec.Concurrency,
			Priority:          rec.Priority,
			RateMultiplier:    microsToUSD(rec.RateMicros),
			Status:            rec.Status,
			Schedulable:       rec.Schedulable,
			UpdatedAt:         updatedAt,
		})
	}
	return out, nil
}

func (h *handler) filteredAccountTargets(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	_, query, err := platform.ListQuery(r, "search", "platform", "type", "status", "group", "proxy_id", "sort_by")
	if err != nil {
		return err
	}
	rows, err := h.filteredAccounts(r.Context(), siteID, query)
	if err != nil {
		return err
	}
	targets := make([]platform.NamedItem, 0, len(rows))
	for _, row := range rows {
		targets = append(targets, platform.NamedItem{ID: row.ID, Name: row.Name})
	}
	platform.WriteJSON(w, http.StatusOK, targets)
	return nil
}

func (h *handler) accountConcurrency(ctx context.Context, siteID int64) (map[int64]int, error) {
	if h.s.GateHub == nil || siteID <= 0 {
		return nil, nil
	}
	res, err := siteQueryAs[sitecall.PoolConcurrencyView](h, ctx, siteID, "pool.ops.concurrency", nil, nil, 5*time.Second)
	if err != nil {
		return nil, err
	}
	return res.Counts, nil
}

func SortAccountsByActivity(rows []AccountAdminView) {
	lastUsed := make(map[int64]time.Time, len(rows))
	for _, row := range rows {
		if row.LastUsedAt != nil {
			lastUsed[row.ID], _ = time.Parse(time.RFC3339Nano, *row.LastUsedAt)
		}
	}
	slices.SortFunc(rows, func(a, b AccountAdminView) int {
		if (a.CurrentConcurrency > 0) != (b.CurrentConcurrency > 0) {
			if a.CurrentConcurrency > 0 {
				return -1
			}
			return 1
		}
		return cmp.Or(lastUsed[b.ID].Compare(lastUsed[a.ID]), cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.ID, b.ID))
	})
}

// BuildAccountActivitySnapshot returns a bounded center-DB-backed snapshot
// builder compatible with core.NewOpsStreamHub. In standalone mode the principal
// is replayed from core.PrincipalRef attached to ctx (returning 401 when revoked);
// in center mode the second parameter carries the console operator ID (never an
// upstream access token).
func BuildAccountActivitySnapshot(s *core.Server) func(context.Context, string, string) ([]byte, error) {
	h := &handler{s: s}
	return func(ctx context.Context, actorKey, rawQuery string) ([]byte, error) {
		query, err := url.ParseQuery(rawQuery)
		if err != nil {
			return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		var op platform.OperatorPrincipal
		if ref, ok := core.PrincipalRefFromContext(ctx); ok && ref.Standalone {
			if actorKey != "" && actorKey != ref.ScopeKey() {
				return nil, platform.Fail(http.StatusForbidden, "not_allowed")
			}
			if s == nil {
				return nil, platform.Fail(http.StatusForbidden, "not_allowed")
			}
			op, err = s.ResolvePrincipal(ctx, ref)
			if err != nil {
				return nil, err
			}
		} else {
			operatorID, parseErr := strconv.ParseInt(strings.TrimSpace(actorKey), 10, 64)
			if parseErr != nil || operatorID <= 0 || strconv.FormatInt(operatorID, 10) != query.Get("actor") {
				return nil, platform.Fail(http.StatusForbidden, "not_allowed")
			}
			if ok && ref.OperatorID != operatorID {
				return nil, platform.Fail(http.StatusForbidden, "not_allowed")
			}
			if s == nil || s.Database == nil {
				return nil, platform.Fail(http.StatusForbidden, "not_allowed")
			}
			op, err = s.ResolvePrincipalFromContext(ctx, operatorID)
			if err != nil {
				return nil, platform.Fail(http.StatusForbidden, "not_allowed")
			}
		}
		req := (&http.Request{URL: &url.URL{RawQuery: rawQuery}}).WithContext(ctx)
		siteID, err := s.ResolveSiteID(ctx, req, op)
		if err != nil {
			return nil, err
		}
		if !platform.Can(op, platform.ActionPoolRead, siteID) {
			return nil, platform.Fail(http.StatusForbidden, "not_allowed")
		}
		page, params, err := platform.ListQuery(req, "search", "platform", "type", "status", "group")
		if err != nil {
			return nil, err
		}
		rows, err := h.accountsFromCenterDB(ctx, siteID, params)
		if err != nil {
			return nil, err
		}
		known := false
		for i := range rows {
			k := known
			rows[i].ActivityKnown = &k
		}
		SortAccountsByActivity(rows)
		start := min((page-1)*platform.PageSize, len(rows))
		end := min(start+platform.PageSize, len(rows))
		items := rows[start:end]
		h.withDayStats(ctx, siteID, items)
		h.applyBalanceSnapshots(items)
		h.applyAccountLinks(ctx, siteID, items)
		result := platform.PageResult[AccountAdminView]{
			Items: items,
			More:  end < len(rows),
			Pages: (len(rows) + platform.PageSize - 1) / platform.PageSize,
		}
		return json.Marshal(result)
	}
}

func (h *handler) accountActivityStream(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	if h.s.AccountHub == nil {
		return platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	page, query, err := platform.ListQuery(r, "search", "platform", "type", "status", "group", "proxy_id", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	siteKeys, err := platform.LookupSiteKeysByIDs(r.Context(), h.s.Database, []int64{siteID})
	if err != nil {
		return err
	}
	siteKey := siteKeys[siteID]
	if siteKey == "" {
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	ref := h.s.PrincipalRefFromAuth(a)
	actorKey := strconv.FormatInt(a.Operator.ID, 10)
	if ref.Standalone {
		actorKey = ref.ScopeKey()
	}
	query.Set("site_key", siteKey)
	query.Set("page", strconv.Itoa(page))
	query.Set("actor", actorKey)
	scope := core.PrincipalScope(ref, "accounts|site:"+siteKey+"|"+query.Encode())
	r = r.WithContext(core.WithPrincipalRef(r.Context(), ref))
	return core.ServeSnapshotStream(w, r, h.s.AccountHub, scope, actorKey, query.Encode())
}
