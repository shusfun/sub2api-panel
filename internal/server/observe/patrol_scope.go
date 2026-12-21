package observe

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type patrolSiteMeta struct {
	Key  string
	Name string
}

func lookupSiteMetaByIDs(ctx context.Context, db *ent.Client, siteIDs []int64) map[int64]patrolSiteMeta {
	out := make(map[int64]patrolSiteMeta, len(siteIDs))
	if db == nil || len(siteIDs) == 0 {
		return out
	}
	intIDs := make([]int, 0, len(siteIDs))
	seen := make(map[int64]struct{}, len(siteIDs))
	for _, id := range siteIDs {
		if id <= 0 || int64(int(id)) != id {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		intIDs = append(intIDs, int(id))
	}
	if len(intIDs) == 0 {
		return out
	}
	rows, err := db.Site.Query().
		Where(site.IDIn(intIDs...)).
		Select(site.FieldID, site.FieldSiteKey, site.FieldName).
		All(ctx)
	if err != nil {
		return out
	}
	for _, row := range rows {
		out[int64(row.ID)] = patrolSiteMeta{
			Key:  strings.TrimSpace(row.SiteKey),
			Name: strings.TrimSpace(row.Name),
		}
	}
	return out
}

func encryptPatrolAPIKey(s *core.Server, siteID int64, raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 512 {
		return "", platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	sealed := s.EnsureSecretBox().Seal(platform.PatrolAPIKeyAAD(siteID), []byte(trimmed))
	return platform.PatrolAPIKeyPrefix + sealed, nil
}

func maskPatrolAPIKey(s *core.Server, siteID int64, enc string) (hasKey bool, mask string) {
	if enc == "" || !strings.HasPrefix(enc, platform.PatrolAPIKeyPrefix) {
		return false, ""
	}
	if s == nil || (s.SecretBox == nil && s.Secret == "") {
		return true, "****"
	}
	plain, err := s.EnsureSecretBox().Open(platform.PatrolAPIKeyAAD(siteID), strings.TrimPrefix(enc, platform.PatrolAPIKeyPrefix))
	if err != nil {
		return true, "****"
	}
	defer clear(plain)
	_, m := fleetproto.MaskAPIKey(string(plain))
	return true, m
}

func resolvePatrolReadScope(ctx context.Context, s *core.Server, r *http.Request, op platform.OperatorPrincipal) (allSites bool, siteIDs []int64, err error) {
	q := r.URL.Query()
	if q.Has("site") || q.Has("site_id") {
		return false, nil, platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
	}
	if q.Has("site_key") || (s != nil && s.IsStandalone()) {
		sid, sErr := s.ResolveSiteID(ctx, r, op)
		if sErr != nil {
			return false, nil, sErr
		}
		if err := platform.CheckAccess(op, platform.ActionPoolRead, sid); err != nil {
			return false, nil, err
		}
		return false, []int64{sid}, nil
	}
	allAllowed, allowedIDs := platform.AllowedSiteIDs(op, platform.ActionPoolRead)
	if !allAllowed && len(allowedIDs) == 0 {
		return false, nil, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	tag := strings.TrimSpace(q.Get("tag"))
	if len(tag) > 64 {
		return false, nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	if tag == "" {
		return allAllowed, allowedIDs, nil
	}
	if s == nil || s.Database == nil {
		return false, []int64{}, nil
	}
	sq := s.Database.Site.Query()
	if !allAllowed {
		intIDs := make([]int, 0, len(allowedIDs))
		for _, id := range allowedIDs {
			intIDs = append(intIDs, int(id))
		}
		sq = sq.Where(site.IDIn(intIDs...))
	}
	rows, qErr := sq.Select(site.FieldID, site.FieldTags).All(ctx)
	if qErr != nil {
		return false, nil, qErr
	}
	matched := make([]int64, 0, len(rows))
	for _, row := range rows {
		if slices.Contains(row.Tags, tag) {
			matched = append(matched, int64(row.ID))
		}
	}
	return false, matched, nil
}

func resolvePatrolSiteKeyAuth(ctx context.Context, s *core.Server, op platform.OperatorPrincipal, rawSiteKey, action string) (int64, string, error) {
	siteKey := strings.TrimSpace(rawSiteKey)
	if !platform.IsFleetSegmentID(siteKey) {
		return 0, "", platform.FailField("site_key", "site_key 参数不合法")
	}
	if s == nil || s.Database == nil {
		return 0, "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	siteID, err := platform.LookupSiteIDByKey(ctx, s.Database, siteKey)
	if err != nil {
		return 0, "", err
	}
	if err := platform.CheckAccess(op, platform.ActionSiteRead, siteID); err != nil {
		return 0, "", err
	}
	if err := platform.CheckAccess(op, action, siteID); err != nil {
		return 0, "", err
	}
	return siteID, siteKey, nil
}

func resolvePatrolTemplateAuth(ctx context.Context, s *core.Server, r *http.Request, op platform.OperatorPrincipal, action string) error {
	q := r.URL.Query()
	if q.Has("site") || q.Has("site_id") {
		return platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
	}
	if q.Has("site_key") || (s != nil && s.IsStandalone()) {
		sid, err := s.ResolveSiteID(ctx, r, op)
		if err != nil {
			return err
		}
		return platform.CheckAccess(op, action, sid)
	}
	if !platform.CanAny(op, action) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	return nil
}

func resolveExistingPolicyForWrite(ctx context.Context, s *core.Server, r *http.Request, op platform.OperatorPrincipal) (*ent.PatrolPolicy, string, error) {
	if !platform.CanAny(op, platform.ActionPoolWrite) {
		return nil, "", platform.Fail(http.StatusForbidden, "not_allowed")
	}
	q := r.URL.Query()
	if q.Has("site") || q.Has("site_id") {
		return nil, "", platform.FailField("site_key", "请使用 site_key 参数，不支持数字 site 或 site_id")
	}
	var filterSiteID int64
	var filterSiteKey string
	if q.Has("site_key") || s.IsStandalone() {
		sid, err := s.ResolveSiteID(ctx, r, op)
		if err != nil {
			return nil, "", err
		}
		if err := platform.CheckAccess(op, platform.ActionPoolWrite, sid); err != nil {
			return nil, "", err
		}
		filterSiteID = sid
		if q.Has("site_key") {
			filterSiteKey = strings.TrimSpace(q.Get("site_key"))
		} else {
			meta := lookupSiteMetaByIDs(ctx, s.Database, []int64{sid})[sid]
			filterSiteKey = meta.Key
		}
	}
	if s.Database == nil {
		return nil, "", platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return nil, "", err
	}
	existing, qErr := s.Database.PatrolPolicy.Get(ctx, int(id))
	if ent.IsNotFound(qErr) {
		return nil, "", platform.Fail(http.StatusNotFound, "not_found")
	}
	if qErr != nil {
		return nil, "", qErr
	}
	if filterSiteID > 0 {
		if existing.SiteID != filterSiteID {
			return nil, "", platform.Fail(http.StatusNotFound, "not_found")
		}
		return existing, filterSiteKey, nil
	}
	if err := platform.CheckAccess(op, platform.ActionPoolWrite, existing.SiteID); err != nil {
		return nil, "", err
	}
	meta := lookupSiteMetaByIDs(ctx, s.Database, []int64{existing.SiteID})[existing.SiteID]
	return existing, meta.Key, nil
}
