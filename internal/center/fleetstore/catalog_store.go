package fleetstore

import (
	"context"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/siteaccount"
	"sub2api-panel/ent/siteaccountgroup"
	"sub2api-panel/ent/siteapikey"
	"sub2api-panel/ent/sitegroup"
	"sub2api-panel/ent/siteuser"
)

func (s *EntStore) UpsertSiteUsers(ctx context.Context, siteID int64, items []SiteUserRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[int64]SiteUserRecord, len(items))
	order := make([]int64, 0, len(items))
	for _, it := range items {
		if err := requirePositiveID("user_id", it.UserID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		if _, ok := dedup[it.UserID]; !ok {
			order = append(order, it.UserID)
		}
		dedup[it.UserID] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		ids := order[start:end]
		rows, err := s.db.SiteUser.Query().
			Where(siteuser.SiteIDEQ(siteID), siteuser.UserIDIn(ids...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[int64]*ent.SiteUser, len(rows))
		for _, r := range rows {
			existing[r.UserID] = r
		}
		for _, id := range ids {
			it := dedup[id]
			cur, ok := existing[id]
			if !ok {
				if _, err := s.db.SiteUser.Create().
					SetSiteID(it.SiteID).
					SetUserID(it.UserID).
					SetEmail(it.Email).
					SetUsername(it.Username).
					SetRole(it.Role).
					SetBalanceMicros(it.BalanceMicros).
					SetStatus(it.Status).
					SetConcurrency(it.Concurrency).
					SetSiteUpdatedAt(it.SiteUpdatedAt).
					SetDeleted(it.Deleted).
					SetUpdatedAt(now).
					Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			if siteUserEqual(toSiteUserRecord(cur), it) {
				res.Unchanged++
				continue
			}
			if _, err := s.db.SiteUser.UpdateOneID(cur.ID).
				SetEmail(it.Email).
				SetUsername(it.Username).
				SetRole(it.Role).
				SetBalanceMicros(it.BalanceMicros).
				SetStatus(it.Status).
				SetConcurrency(it.Concurrency).
				SetSiteUpdatedAt(it.SiteUpdatedAt).
				SetDeleted(it.Deleted).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}

func (s *EntStore) UpsertSiteAPIKeys(ctx context.Context, siteID int64, items []SiteAPIKeyRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[int64]SiteAPIKeyRecord, len(items))
	order := make([]int64, 0, len(items))
	for _, it := range items {
		if err := requirePositiveID("key_id", it.KeyID); err != nil {
			return UpsertResult{}, err
		}
		if err := requirePositiveID("user_id", it.UserID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		if _, ok := dedup[it.KeyID]; !ok {
			order = append(order, it.KeyID)
		}
		dedup[it.KeyID] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		ids := order[start:end]
		rows, err := s.db.SiteAPIKey.Query().
			Where(siteapikey.SiteIDEQ(siteID), siteapikey.KeyIDIn(ids...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[int64]*ent.SiteAPIKey, len(rows))
		for _, r := range rows {
			existing[r.KeyID] = r
		}
		for _, id := range ids {
			it := dedup[id]
			cur, ok := existing[id]
			if !ok {
				cr := s.db.SiteAPIKey.Create().
					SetSiteID(it.SiteID).
					SetKeyID(it.KeyID).
					SetUserID(it.UserID).
					SetName(it.Name).
					SetPrefix(it.Prefix).
					SetMask(it.Mask).
					SetStatus(it.Status).
					SetQuotaMicros(it.QuotaMicros).
					SetQuotaUsedMicros(it.QuotaUsedMicros).
					SetUpdatedAt(now)
				if it.GroupID != nil {
					cr.SetGroupID(*it.GroupID)
				}
				if it.ExpiresAt != nil {
					cr.SetExpiresAt(*it.ExpiresAt)
				}
				if _, err := cr.Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			if siteAPIKeyEqual(toSiteAPIKeyRecord(cur), it) {
				res.Unchanged++
				continue
			}
			upd := s.db.SiteAPIKey.UpdateOneID(cur.ID).
				SetUserID(it.UserID).
				SetName(it.Name).
				SetPrefix(it.Prefix).
				SetMask(it.Mask).
				SetStatus(it.Status).
				SetQuotaMicros(it.QuotaMicros).
				SetQuotaUsedMicros(it.QuotaUsedMicros).
				SetUpdatedAt(now)
			if it.GroupID != nil {
				upd.SetGroupID(*it.GroupID)
			} else {
				upd.ClearGroupID()
			}
			if it.ExpiresAt != nil {
				upd.SetExpiresAt(*it.ExpiresAt)
			} else {
				upd.ClearExpiresAt()
			}
			if _, err := upd.Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}

func (s *EntStore) UpsertSiteAccounts(ctx context.Context, siteID int64, items []SiteAccountRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[int64]SiteAccountRecord, len(items))
	order := make([]int64, 0, len(items))
	for _, it := range items {
		if err := requirePositiveID("account_id", it.AccountID); err != nil {
			return UpsertResult{}, err
		}
		if it.UpstreamHost != nil {
			trimmed := strings.TrimSpace(*it.UpstreamHost)
			if trimmed == "" {
				it.UpstreamHost = nil
			} else {
				h, err := NormalizeHost(trimmed)
				if err != nil {
					return UpsertResult{}, err
				}
				it.UpstreamHost = &h
			}
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		if _, ok := dedup[it.AccountID]; !ok {
			order = append(order, it.AccountID)
		}
		dedup[it.AccountID] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		ids := order[start:end]
		rows, err := s.db.SiteAccount.Query().
			Where(siteaccount.SiteIDEQ(siteID), siteaccount.AccountIDIn(ids...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[int64]*ent.SiteAccount, len(rows))
		for _, r := range rows {
			existing[r.AccountID] = r
		}
		for _, id := range ids {
			it := dedup[id]
			cur, ok := existing[id]
			if !ok {
				cr := s.db.SiteAccount.Create().
					SetSiteID(it.SiteID).
					SetAccountID(it.AccountID).
					SetName(it.Name).
					SetPlatform(it.Platform).
					SetAccountType(it.AccountType).
					SetOfficial(it.Official).
					SetStatus(it.Status).
					SetSchedulable(it.Schedulable).
					SetPriority(it.Priority).
					SetConcurrency(it.Concurrency).
					SetRateMicros(it.RateMicros).
					SetRateSyncEnabled(it.RateSyncEnabled).
					SetSiteUpdatedAt(it.SiteUpdatedAt).
					SetUpdatedAt(now)
				if it.UpstreamRateMicros != nil {
					cr.SetUpstreamRateMicros(*it.UpstreamRateMicros)
				}
				if it.UpstreamHost != nil {
					cr.SetUpstreamHost(*it.UpstreamHost)
				}
				if _, err := cr.Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			if siteAccountEqual(toSiteAccountRecord(cur), it) {
				res.Unchanged++
				continue
			}
			upd := s.db.SiteAccount.UpdateOneID(cur.ID).
				SetName(it.Name).
				SetPlatform(it.Platform).
				SetAccountType(it.AccountType).
				SetOfficial(it.Official).
				SetStatus(it.Status).
				SetSchedulable(it.Schedulable).
				SetPriority(it.Priority).
				SetConcurrency(it.Concurrency).
				SetRateMicros(it.RateMicros).
				SetRateSyncEnabled(it.RateSyncEnabled).
				SetSiteUpdatedAt(it.SiteUpdatedAt).
				SetUpdatedAt(now)
			if it.UpstreamRateMicros != nil {
				upd.SetUpstreamRateMicros(*it.UpstreamRateMicros)
			} else {
				upd.ClearUpstreamRateMicros()
			}
			if it.UpstreamHost != nil {
				upd.SetUpstreamHost(*it.UpstreamHost)
			} else {
				upd.ClearUpstreamHost()
			}
			if _, err := upd.Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}

func (s *EntStore) UpsertSiteGroups(ctx context.Context, siteID int64, items []SiteGroupRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[int64]SiteGroupRecord, len(items))
	order := make([]int64, 0, len(items))
	for _, it := range items {
		if err := requirePositiveID("group_id", it.GroupID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		if _, ok := dedup[it.GroupID]; !ok {
			order = append(order, it.GroupID)
		}
		dedup[it.GroupID] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		ids := order[start:end]
		rows, err := s.db.SiteGroup.Query().
			Where(sitegroup.SiteIDEQ(siteID), sitegroup.GroupIDIn(ids...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[int64]*ent.SiteGroup, len(rows))
		for _, r := range rows {
			existing[r.GroupID] = r
		}
		for _, id := range ids {
			it := dedup[id]
			cur, ok := existing[id]
			if !ok {
				if _, err := s.db.SiteGroup.Create().
					SetSiteID(it.SiteID).
					SetGroupID(it.GroupID).
					SetName(it.Name).
					SetPlatform(it.Platform).
					SetRateMicros(it.RateMicros).
					SetStatus(it.Status).
					SetIsPrivate(it.IsPrivate).
					SetUpdatedAt(now).
					Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			if siteGroupEqual(toSiteGroupRecord(cur), it) {
				res.Unchanged++
				continue
			}
			if _, err := s.db.SiteGroup.UpdateOneID(cur.ID).
				SetName(it.Name).
				SetPlatform(it.Platform).
				SetRateMicros(it.RateMicros).
				SetStatus(it.Status).
				SetIsPrivate(it.IsPrivate).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}

func (s *EntStore) UpsertSiteAccountGroups(ctx context.Context, siteID int64, items []SiteAccountGroupRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(siteID); err != nil {
		return UpsertResult{}, err
	}
	type agKey struct {
		accountID int64
		groupID   int64
	}
	now := normalizeNow(nowUnix)
	dedup := make(map[agKey]SiteAccountGroupRecord, len(items))
	order := make([]agKey, 0, len(items))
	for _, it := range items {
		if err := requirePositiveID("account_id", it.AccountID); err != nil {
			return UpsertResult{}, err
		}
		if err := requirePositiveID("group_id", it.GroupID); err != nil {
			return UpsertResult{}, err
		}
		it.SiteID = siteID
		it.UpdatedAt = now
		k := agKey{accountID: it.AccountID, groupID: it.GroupID}
		if _, ok := dedup[k]; !ok {
			order = append(order, k)
		}
		dedup[k] = it
	}

	var res UpsertResult
	chunk := s.lookupChunk()
	for start := 0; start < len(order); start += chunk {
		end := min(start+chunk, len(order))
		keys := order[start:end]
		accIDs := make([]int64, len(keys))
		for i, k := range keys {
			accIDs[i] = k.accountID
		}
		rows, err := s.db.SiteAccountGroup.Query().
			Where(siteaccountgroup.SiteIDEQ(siteID), siteaccountgroup.AccountIDIn(uniqueInt64s(accIDs)...)).
			All(ctx)
		if err != nil {
			return res, err
		}
		existing := make(map[agKey]*ent.SiteAccountGroup, len(rows))
		for _, r := range rows {
			existing[agKey{accountID: r.AccountID, groupID: r.GroupID}] = r
		}
		for _, k := range keys {
			it := dedup[k]
			cur, ok := existing[k]
			if !ok {
				if _, err := s.db.SiteAccountGroup.Create().
					SetSiteID(it.SiteID).
					SetAccountID(it.AccountID).
					SetGroupID(it.GroupID).
					SetPriority(it.Priority).
					SetUpdatedAt(now).
					Save(ctx); err != nil {
					return res, err
				}
				res.Inserted++
				continue
			}
			if siteAccountGroupEqual(toSiteAccountGroupRecord(cur), it) {
				res.Unchanged++
				continue
			}
			if _, err := s.db.SiteAccountGroup.UpdateOneID(cur.ID).
				SetPriority(it.Priority).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return res, err
			}
			res.Updated++
		}
	}
	return res, nil
}
