package fleetapi

import (
	"context"
	"errors"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatecommand"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/keypurpose"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteaccountgroup"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/siteuser"
	"sub2api-panel/ent/usageday"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/ent/usagekeyhour"
	"sub2api-panel/internal/center/fleetstore"
)

// EntRepo implements Repository strictly via Ent queries against center tables.
type EntRepo struct {
	db    *ent.Client
	fleet *fleetstore.EntStore
}

// NewEntRepo constructs an Ent-backed fleetapi Repository.
func NewEntRepo(db *ent.Client) *EntRepo {
	if db == nil {
		return nil
	}
	return &EntRepo{
		db:    db,
		fleet: fleetstore.NewEntStore(db),
	}
}

func (r *EntRepo) ListSites(ctx context.Context) ([]SiteRow, error) {
	rows, err := r.db.Site.Query().Order(ent.Asc(site.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SiteRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, toSiteRow(row))
	}
	return out, nil
}

func (r *EntRepo) GetSite(ctx context.Context, siteID int64) (*SiteRow, error) {
	row, err := r.db.Site.Get(ctx, int(siteID))
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s := toSiteRow(row)
	return &s, nil
}

func (r *EntRepo) GetSiteByKey(ctx context.Context, siteKey string) (*SiteRow, error) {
	row, err := r.db.Site.Query().Where(site.SiteKeyEQ(siteKey)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s := toSiteRow(row)
	return &s, nil
}

func (r *EntRepo) UpdateSiteMeta(ctx context.Context, siteID int64, patch SiteMetaPatch, nowUnix int64) (*SiteRow, error) {
	upd := r.db.Site.UpdateOneID(int(siteID)).SetUpdatedAt(nowUnix)
	if patch.Name != nil {
		upd.SetName(*patch.Name)
	}
	if patch.Region != nil {
		upd.SetRegion(*patch.Region)
	}
	if patch.Tags != nil {
		upd.SetTags(*patch.Tags)
	}
	row, err := upd.Save(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s := toSiteRow(row)
	return &s, nil
}

func (r *EntRepo) ListGateDevices(ctx context.Context, siteKeys []string) ([]GateDeviceRow, error) {
	if siteKeys != nil && len(siteKeys) == 0 {
		return nil, nil
	}
	q := r.db.GateDevice.Query()
	if siteKeys != nil {
		q = q.Where(gatedevice.SiteKeyIn(siteKeys...))
	}
	rows, err := q.Order(ent.Desc(gatedevice.FieldLastSeenAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GateDeviceRow, 0, len(rows))
	for _, d := range rows {
		out = append(out, GateDeviceRow{
			DeviceID:            d.DeviceID,
			SiteKey:             d.SiteKey,
			Status:              string(d.Status),
			Version:             d.Version,
			MissingCapabilities: append([]string(nil), d.MissingCapabilities...),
			LastSeenAt:          d.LastSeenAt,
		})
	}
	return out, nil
}

func (r *EntRepo) GetCommand(ctx context.Context, commandID string) (*CommandRow, error) {
	row, err := r.db.GateCommand.Query().Where(gatecommand.CommandIDEQ(commandID)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &CommandRow{
		CommandID:    row.CommandID,
		DeviceID:     row.DeviceID,
		SiteKey:      row.SiteKey,
		Kind:         row.Kind,
		Status:       string(row.Status),
		Result:       row.Result,
		ErrorCode:    row.ErrorCode,
		ErrorMessage: row.ErrorMessage,
		UpdatedAt:    row.UpdatedAt,
	}, nil
}

func (r *EntRepo) ListAccounts(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAccountRecord, error) {
	return r.listAccounts(ctx, siteIDs, false)
}

func (r *EntRepo) ListAccountsIncludingDeleted(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAccountRecord, error) {
	return r.listAccounts(ctx, siteIDs, true)
}

func (r *EntRepo) listAccounts(ctx context.Context, siteIDs []int64, includeDeleted bool) ([]fleetstore.SiteAccountRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.SiteAccount.Query()
	if !includeDeleted {
		q = q.Where(siteaccount.StatusNEQ("deleted"))
	}
	if siteIDs != nil {
		q = q.Where(siteaccount.SiteIDIn(siteIDs...))
	}
	rows, err := q.Order(ent.Asc(siteaccount.FieldSiteID), ent.Asc(siteaccount.FieldAccountID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SiteAccountRecord, 0, len(rows))
	for _, a := range rows {
		out = append(out, fleetstore.SiteAccountRecord{
			SiteID:             a.SiteID,
			AccountID:          a.AccountID,
			Name:               a.Name,
			Platform:           a.Platform,
			AccountType:        a.AccountType,
			Official:           a.Official,
			Status:             a.Status,
			Schedulable:        a.Schedulable,
			Priority:           a.Priority,
			Concurrency:        a.Concurrency,
			RateMicros:         a.RateMicros,
			UpstreamRateMicros: cloneInt64Ptr(a.UpstreamRateMicros),
			RateSyncEnabled:    a.RateSyncEnabled,
			UpstreamHost:       cloneStringPtr(a.UpstreamHost),
			SiteUpdatedAt:      a.SiteUpdatedAt,
			UpdatedAt:          a.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) GetAccount(ctx context.Context, siteID, accountID int64) (*fleetstore.SiteAccountRecord, error) {
	a, err := r.db.SiteAccount.Query().
		Where(siteaccount.SiteIDEQ(siteID), siteaccount.AccountIDEQ(accountID), siteaccount.StatusNEQ("deleted")).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rec := fleetstore.SiteAccountRecord{
		SiteID:             a.SiteID,
		AccountID:          a.AccountID,
		Name:               a.Name,
		Platform:           a.Platform,
		AccountType:        a.AccountType,
		Official:           a.Official,
		Status:             a.Status,
		Schedulable:        a.Schedulable,
		Priority:           a.Priority,
		Concurrency:        a.Concurrency,
		RateMicros:         a.RateMicros,
		UpstreamRateMicros: cloneInt64Ptr(a.UpstreamRateMicros),
		RateSyncEnabled:    a.RateSyncEnabled,
		UpstreamHost:       cloneStringPtr(a.UpstreamHost),
		SiteUpdatedAt:      a.SiteUpdatedAt,
		UpdatedAt:          a.UpdatedAt,
	}
	return &rec, nil
}

func (r *EntRepo) ListGroups(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteGroupRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.SiteGroup.Query().Where(sitegroup.StatusNEQ("deleted"))
	if siteIDs != nil {
		q = q.Where(sitegroup.SiteIDIn(siteIDs...))
	}
	rows, err := q.Order(ent.Asc(sitegroup.FieldSiteID), ent.Asc(sitegroup.FieldGroupID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SiteGroupRecord, 0, len(rows))
	for _, g := range rows {
		out = append(out, fleetstore.SiteGroupRecord{
			SiteID:     g.SiteID,
			GroupID:    g.GroupID,
			Name:       g.Name,
			Platform:   g.Platform,
			RateMicros: g.RateMicros,
			Status:     g.Status,
			IsPrivate:  g.IsPrivate,
			UpdatedAt:  g.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListAccountGroups(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAccountGroupRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.SiteAccountGroup.Query()
	if siteIDs != nil {
		q = q.Where(siteaccountgroup.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SiteAccountGroupRecord, 0, len(rows))
	for _, ag := range rows {
		out = append(out, fleetstore.SiteAccountGroupRecord{
			SiteID:    ag.SiteID,
			AccountID: ag.AccountID,
			GroupID:   ag.GroupID,
			Priority:  ag.Priority,
			UpdatedAt: ag.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListUsers(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteUserRecord, error) {
	return r.listUsers(ctx, siteIDs, false)
}

func (r *EntRepo) ListUsersIncludingDeleted(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteUserRecord, error) {
	return r.listUsers(ctx, siteIDs, true)
}

func (r *EntRepo) listUsers(ctx context.Context, siteIDs []int64, includeDeleted bool) ([]fleetstore.SiteUserRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.SiteUser.Query()
	if !includeDeleted {
		q = q.Where(siteuser.DeletedEQ(false))
	}
	if siteIDs != nil {
		q = q.Where(siteuser.SiteIDIn(siteIDs...))
	}
	rows, err := q.Order(ent.Asc(siteuser.FieldSiteID), ent.Asc(siteuser.FieldUserID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SiteUserRecord, 0, len(rows))
	for _, u := range rows {
		out = append(out, fleetstore.SiteUserRecord{
			SiteID:        u.SiteID,
			UserID:        u.UserID,
			Email:         u.Email,
			Username:      u.Username,
			Role:          u.Role,
			BalanceMicros: u.BalanceMicros,
			Status:        u.Status,
			Concurrency:   u.Concurrency,
			SiteUpdatedAt: u.SiteUpdatedAt,
			Deleted:       u.Deleted,
			UpdatedAt:     u.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListAPIKeys(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	return r.listAPIKeys(ctx, siteIDs, false)
}

func (r *EntRepo) ListAPIKeysIncludingDeleted(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	return r.listAPIKeys(ctx, siteIDs, true)
}

func (r *EntRepo) listAPIKeys(ctx context.Context, siteIDs []int64, includeDeleted bool) ([]fleetstore.SiteAPIKeyRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.SiteAPIKey.Query()
	if !includeDeleted {
		q = q.Where(siteapikey.StatusNEQ("deleted"))
	}
	if siteIDs != nil {
		q = q.Where(siteapikey.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SiteAPIKeyRecord, 0, len(rows))
	for _, k := range rows {
		out = append(out, fleetstore.SiteAPIKeyRecord{
			SiteID:          k.SiteID,
			KeyID:           k.KeyID,
			UserID:          k.UserID,
			Name:            k.Name,
			Prefix:          k.Prefix,
			Mask:            k.Mask,
			GroupID:         cloneInt64Ptr(k.GroupID),
			Status:          k.Status,
			QuotaMicros:     k.QuotaMicros,
			QuotaUsedMicros: k.QuotaUsedMicros,
			ExpiresAt:       cloneInt64Ptr(k.ExpiresAt),
			UpdatedAt:       k.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListUserAPIKeys(ctx context.Context, siteID, userID int64) ([]fleetstore.SiteAPIKeyRecord, error) {
	rows, err := r.db.SiteAPIKey.Query().
		Where(siteapikey.SiteIDEQ(siteID), siteapikey.UserIDEQ(userID), siteapikey.StatusNEQ("deleted")).
		Order(ent.Asc(siteapikey.FieldKeyID)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SiteAPIKeyRecord, 0, len(rows))
	for _, k := range rows {
		out = append(out, fleetstore.SiteAPIKeyRecord{
			SiteID:          k.SiteID,
			KeyID:           k.KeyID,
			UserID:          k.UserID,
			Name:            k.Name,
			Prefix:          k.Prefix,
			Mask:            k.Mask,
			GroupID:         cloneInt64Ptr(k.GroupID),
			Status:          k.Status,
			QuotaMicros:     k.QuotaMicros,
			QuotaUsedMicros: k.QuotaUsedMicros,
			ExpiresAt:       cloneInt64Ptr(k.ExpiresAt),
			UpdatedAt:       k.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListKeyPurposeRecords(ctx context.Context, siteIDs []int64) ([]fleetstore.KeyPurposeRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.KeyPurpose.Query()
	if siteIDs != nil {
		q = q.Where(keypurpose.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.KeyPurposeRecord, 0, len(rows))
	for _, p := range rows {
		out = append(out, fleetstore.KeyPurposeRecord{
			SiteID:         p.SiteID,
			KeyID:          p.KeyID,
			Purpose:        string(p.Purpose),
			DownstreamName: p.DownstreamName,
			UpdatedAt:      p.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) UpsertKeyPurpose(ctx context.Context, rec fleetstore.KeyPurposeRecord, nowUnix int64) error {
	if r.fleet == nil {
		return errors.New("fleetapi: store unavailable")
	}
	_, err := r.fleet.UpsertKeyPurpose(ctx, rec, nowUnix)
	return err
}

func (r *EntRepo) ListSuppliers(ctx context.Context) ([]fleetstore.SupplierRecord, error) {
	rows, err := r.db.Supplier.Query().All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.SupplierRecord, 0, len(rows))
	for _, s := range rows {
		out = append(out, fleetstore.SupplierRecord{
			Host:             strings.ToLower(strings.TrimSpace(s.Host)),
			DisplayName:      s.DisplayName,
			Kind:             string(s.Kind),
			MonthlyFeeMicros: cloneInt64Ptr(s.MonthlyFeeMicros),
			BillingDay:       cloneIntPtr(s.BillingDay),
			Note:             s.Note,
			UpdatedAt:        s.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListUsageDays(ctx context.Context, siteIDs []int64, startDay, endDay, dimension string) ([]fleetstore.UsageDayRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.UsageDay.Query().
		Where(
			usageday.DimensionEQ(usageday.Dimension(dimension)),
			usageday.DayGTE(startDay),
			usageday.DayLTE(endDay),
		)
	if siteIDs != nil {
		q = q.Where(usageday.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.UsageDayRecord, 0, len(rows))
	for _, d := range rows {
		out = append(out, fleetstore.UsageDayRecord{
			SiteID:            d.SiteID,
			Day:               d.Day,
			Dimension:         string(d.Dimension),
			RefID:             d.RefID,
			Model:             d.Model,
			Requests:          d.Requests,
			InputTokens:       d.InputTokens,
			OutputTokens:      d.OutputTokens,
			CacheReadTokens:   d.CacheReadTokens,
			CacheWriteTokens:  d.CacheWriteTokens,
			StdMicros:         d.StdMicros,
			ActualMicros:      d.ActualMicros,
			AccountCostMicros: d.AccountCostMicros,
			UpdatedAt:         d.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListUsageHours(ctx context.Context, siteIDs []int64, startHour, endHour int64) ([]fleetstore.UsageHourRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.UsageHour.Query().Where(usagehour.HourGTE(startHour), usagehour.HourLT(endHour))
	if siteIDs != nil {
		q = q.Where(usagehour.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.UsageHourRecord, 0, len(rows))
	for _, h := range rows {
		out = append(out, fleetstore.UsageHourRecord{
			SiteID:            h.SiteID,
			Hour:              h.Hour,
			GroupID:           h.GroupID,
			AccountID:         h.AccountID,
			Model:             h.Model,
			Requests:          h.Requests,
			InputTokens:       h.InputTokens,
			OutputTokens:      h.OutputTokens,
			CacheReadTokens:   h.CacheReadTokens,
			CacheWriteTokens:  h.CacheWriteTokens,
			StdMicros:         h.StdMicros,
			ActualMicros:      h.ActualMicros,
			AccountCostMicros: h.AccountCostMicros,
			Sealed:            h.Sealed,
			UpdatedAt:         h.UpdatedAt,
		})
	}
	return out, nil
}

func (r *EntRepo) ListUsageKeyHours(ctx context.Context, siteIDs []int64, startHour, endHour int64) ([]fleetstore.UsageKeyHourRecord, error) {
	if siteIDs != nil && len(siteIDs) == 0 {
		return nil, nil
	}
	q := r.db.UsageKeyHour.Query().Where(usagekeyhour.HourGTE(startHour), usagekeyhour.HourLT(endHour))
	if siteIDs != nil {
		q = q.Where(usagekeyhour.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fleetstore.UsageKeyHourRecord, 0, len(rows))
	for _, h := range rows {
		out = append(out, fleetstore.UsageKeyHourRecord{
			SiteID:            h.SiteID,
			Hour:              h.Hour,
			KeyID:             h.KeyID,
			Model:             h.Model,
			Requests:          h.Requests,
			InputTokens:       h.InputTokens,
			OutputTokens:      h.OutputTokens,
			CacheReadTokens:   h.CacheReadTokens,
			CacheWriteTokens:  h.CacheWriteTokens,
			StdMicros:         h.StdMicros,
			ActualMicros:      h.ActualMicros,
			AccountCostMicros: h.AccountCostMicros,
			Sealed:            h.Sealed,
			UpdatedAt:         h.UpdatedAt,
		})
	}
	return out, nil
}

func toSiteRow(row *ent.Site) SiteRow {
	return SiteRow{
		ID:                   int64(row.ID),
		SiteKey:              row.SiteKey,
		Name:                 row.Name,
		Domain:               row.Domain,
		Region:               row.Region,
		Tags:                 append([]string(nil), row.Tags...),
		DeployMode:           row.DeployMode,
		Sub2APIVersion:       row.Sub2apiVersion,
		Sub2APIVersionSource: row.Sub2apiVersionSource,
		HealthStatus:         row.HealthStatus,
		HealthError:          row.HealthError,
		CollectorState:       row.CollectorState,
		CollectorReason:      row.CollectorReason,
		UsageCursor:          row.UsageCursor,
		DBCursorAt:           row.DbCursorAt,
		LastHealthAt:         row.LastHealthAt,
		GatewayErrorRatePPM:  row.GatewayErrorRatePpm,
		GatewayLatencyMS:     row.GatewayLatencyMs,
		ConfigDriftCount:     row.ConfigDriftCount,
		UpdatedAt:            row.UpdatedAt,
	}
}
