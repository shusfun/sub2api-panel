package core

import (
	"context"
	"math"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/siteuser"
)

func uniquePositiveIDs(ids []int64) []int64 {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func formatCatalogLabel(primary, secondary string, deleted bool) string {
	label := strings.TrimSpace(primary)
	if label == "" {
		label = strings.TrimSpace(secondary)
	}
	if deleted {
		if label == "" {
			return "未知（已删除）"
		}
		return label + "（已删除）"
	}
	return label
}

// ResolveSiteUserLabels enriches missing user display labels from center SiteUser snapshots
// scoped by (site_id, user_id), keeping deleted tombstones annotated with "（已删除）".
// catalog:history
func ResolveSiteUserLabels(ctx context.Context, db *ent.Client, siteID int64, userIDs []int64) map[int64]string {
	out := make(map[int64]string)
	unique := uniquePositiveIDs(userIDs)
	if db == nil || siteID <= 0 || len(unique) == 0 {
		return out
	}
	rows, err := db.SiteUser.Query().
		Where(siteuser.SiteIDEQ(siteID), siteuser.UserIDIn(unique...)).
		Select(siteuser.FieldUserID, siteuser.FieldEmail, siteuser.FieldUsername, siteuser.FieldDeleted).
		All(ctx)
	if err != nil {
		return out
	}
	for _, u := range rows {
		if label := formatCatalogLabel(u.Email, u.Username, u.Deleted); label != "" {
			out[u.UserID] = label
		}
	}
	return out
}

// ResolveSiteGroupLabels enriches missing group names from center SiteGroup snapshots
// scoped by (site_id, group_id), keeping deleted tombstones annotated with "（已删除）".
// catalog:history
func ResolveSiteGroupLabels(ctx context.Context, db *ent.Client, siteID int64, groupIDs []int64) map[int64]string {
	out := make(map[int64]string)
	unique := uniquePositiveIDs(groupIDs)
	if db == nil || siteID <= 0 || len(unique) == 0 {
		return out
	}
	rows, err := db.SiteGroup.Query().
		Where(sitegroup.SiteIDEQ(siteID), sitegroup.GroupIDIn(unique...)).
		Select(sitegroup.FieldGroupID, sitegroup.FieldName, sitegroup.FieldStatus).
		All(ctx)
	if err != nil {
		return out
	}
	for _, g := range rows {
		if label := formatCatalogLabel(g.Name, "", g.Status == "deleted"); label != "" {
			out[g.GroupID] = label
		}
	}
	return out
}

// ResolveSiteAccountLabels enriches missing account names from center SiteAccount snapshots
// scoped by (site_id, account_id), keeping deleted tombstones annotated with "（已删除）".
// catalog:history
func ResolveSiteAccountLabels(ctx context.Context, db *ent.Client, siteID int64, accountIDs []int64) map[int64]string {
	out := make(map[int64]string)
	unique := uniquePositiveIDs(accountIDs)
	if db == nil || siteID <= 0 || len(unique) == 0 {
		return out
	}
	rows, err := db.SiteAccount.Query().
		Where(siteaccount.SiteIDEQ(siteID), siteaccount.AccountIDIn(unique...)).
		Select(siteaccount.FieldAccountID, siteaccount.FieldName, siteaccount.FieldStatus).
		All(ctx)
	if err != nil {
		return out
	}
	for _, a := range rows {
		if label := formatCatalogLabel(a.Name, "", a.Status == "deleted"); label != "" {
			out[a.AccountID] = label
		}
	}
	return out
}

// ResolveSiteAPIKeyLabels enriches missing API key labels from center SiteAPIKey snapshots
// scoped by (site_id, key_id), keeping deleted tombstones annotated with "（已删除）".
// catalog:history
func ResolveSiteAPIKeyLabels(ctx context.Context, db *ent.Client, siteID int64, keyIDs []int64) map[int64]string {
	out := make(map[int64]string)
	unique := uniquePositiveIDs(keyIDs)
	if db == nil || siteID <= 0 || len(unique) == 0 {
		return out
	}
	rows, err := db.SiteAPIKey.Query().
		Where(siteapikey.SiteIDEQ(siteID), siteapikey.KeyIDIn(unique...)).
		Select(siteapikey.FieldKeyID, siteapikey.FieldName, siteapikey.FieldMask, siteapikey.FieldStatus).
		All(ctx)
	if err != nil {
		return out
	}
	for _, k := range rows {
		if label := formatCatalogLabel(k.Name, k.Mask, k.Status == "deleted"); label != "" {
			out[k.KeyID] = label
		}
	}
	return out
}

// ResolveOperatorLabels resolves console operator display labels (display_name, falling back to email).
func ResolveOperatorLabels(ctx context.Context, db *ent.Client, operatorIDs []int64) map[int64]string {
	out := make(map[int64]string)
	unique := uniquePositiveIDs(operatorIDs)
	if db == nil || len(unique) == 0 {
		return out
	}
	ids := make([]int, 0, len(unique))
	for _, id := range unique {
		if id <= math.MaxInt {
			ids = append(ids, int(id))
		}
	}
	if len(ids) == 0 {
		return out
	}
	rows, err := db.Operator.Query().
		Where(operator.IDIn(ids...)).
		Select(operator.FieldID, operator.FieldDisplayName, operator.FieldEmail).
		All(ctx)
	if err != nil {
		return out
	}
	for _, op := range rows {
		if label := formatCatalogLabel(op.DisplayName, op.Email, false); label != "" {
			out[int64(op.ID)] = label
		}
	}
	return out
}
