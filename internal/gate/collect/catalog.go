package collect

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/account"
	"sub2api-panel/official/accountgroup"
	"sub2api-panel/official/apikey"
	"sub2api-panel/official/group"
	"sub2api-panel/official/officialuser"
)

func advancesCursor(prevTime time.Time, prevID int64, nextTime time.Time, nextID int64) bool {
	if nextTime.After(prevTime) {
		return true
	}
	return nextTime.Equal(prevTime) && nextID > prevID
}

func collectCatalog(
	ctx context.Context,
	db *officialent.Client,
	cursor fleetproto.ReportCursor,
	batchSize int,
	maxBatches int,
) (fleetproto.CatalogDelta, fleetproto.ReportCursor, error) {
	var delta fleetproto.CatalogDelta
	next := cursor

	users, uTime, uID, uReady, err := collectUsers(ctx, db, next.UsersUpdatedAt, next.UsersID, next.UsersReady, batchSize, maxBatches)
	if err != nil {
		return delta, cursor, err
	}
	delta.Users = users
	next.UsersUpdatedAt, next.UsersID, next.UsersReady = uTime, uID, uReady

	keys, kTime, kID, kReady, err := collectAPIKeys(ctx, db, next.APIKeysUpdatedAt, next.APIKeysID, next.APIKeysReady, batchSize, maxBatches)
	if err != nil {
		return delta, cursor, err
	}
	delta.APIKeys = keys
	next.APIKeysUpdatedAt, next.APIKeysID, next.APIKeysReady = kTime, kID, kReady

	accounts, aTime, aID, aReady, err := collectAccounts(ctx, db, next.AccountsUpdatedAt, next.AccountsID, next.AccountsReady, batchSize, maxBatches)
	if err != nil {
		return delta, cursor, err
	}
	if len(accounts) > 0 {
		accountIDs := make([]int64, 0, len(accounts))
		for _, a := range accounts {
			accountIDs = append(accountIDs, a.ID)
		}
		memberships, err := collectAccountGroups(ctx, db, accountIDs)
		if err != nil {
			return delta, cursor, err
		}
		byAccount := make(map[int64][]fleetproto.AccountGroupSnapshot, len(accounts))
		for _, m := range memberships {
			byAccount[m.AccountID] = append(byAccount[m.AccountID], m)
		}
		for i := range accounts {
			rows := byAccount[accounts[i].ID]
			if len(rows) == 0 {
				continue
			}
			ids := make([]int64, 0, len(rows))
			prios := make([]fleetproto.AccountGroupPriority, 0, len(rows))
			for _, m := range rows {
				ids = append(ids, m.GroupID)
				prios = append(prios, fleetproto.AccountGroupPriority{
					GroupID:  m.GroupID,
					Priority: m.Priority,
				})
			}
			accounts[i].GroupIDs = ids
			accounts[i].GroupPriorities = prios
		}
		delta.AccountGroups = memberships
	}
	delta.Accounts = accounts
	next.AccountsUpdatedAt, next.AccountsID, next.AccountsReady = aTime, aID, aReady

	groups, gTime, gID, gReady, err := collectGroups(ctx, db, next.GroupsUpdatedAt, next.GroupsID, next.GroupsReady, batchSize, maxBatches)
	if err != nil {
		return delta, cursor, err
	}
	delta.Groups = groups
	next.GroupsUpdatedAt, next.GroupsID, next.GroupsReady = gTime, gID, gReady

	return delta, next, nil
}

func collectUsers(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	ready bool,
	batchSize int,
	maxBatches int,
) ([]fleetproto.UserSnapshot, time.Time, int64, bool, error) {
	var out []fleetproto.UserSnapshot
	curT, curID := cursorTime.UTC(), cursorID
	done := ready
	for batch := 0; batch < maxBatches; batch++ {
		q := db.OfficialUser.Query()
		if !curT.IsZero() {
			q = q.Where(officialuser.Or(
				officialuser.UpdatedAtGT(curT),
				officialuser.And(officialuser.UpdatedAtEQ(curT), officialuser.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(officialuser.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(officialuser.FieldUpdatedAt), officialent.Asc(officialuser.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, ready, fmt.Errorf("collect: query users: %w", err)
		}
		if len(rows) == 0 {
			done = true
			break
		}
		prevT, prevID := curT, curID
		for _, r := range rows {
			if ready || r.DeletedAt == nil {
				out = append(out, fleetproto.UserSnapshot{
					ID:                  r.ID,
					Email:               r.Email,
					Username:            r.Username,
					Role:                r.Role,
					Status:              r.Status,
					BalanceMicros:       fleetproto.FloatToMicrosOrZero(r.Balance),
					FrozenBalanceMicros: fleetproto.FloatToMicrosOrZero(r.FrozenBalance),
					TotalRechargedMicro: fleetproto.FloatToMicrosOrZero(r.TotalRecharged),
					Concurrency:         r.Concurrency,
					RPMLimit:            r.RpmLimit,
					UpdatedAt:           r.UpdatedAt.UTC(),
					DeletedAt:           utcTimePtr(r.DeletedAt),
				})
			}
			rt := r.UpdatedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
		}
		if len(rows) < batchSize {
			done = true
			break
		}
		if !advancesCursor(prevT, prevID, curT, curID) {
			break
		}
	}
	return out, curT, curID, done, nil
}

func collectAPIKeys(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	ready bool,
	batchSize int,
	maxBatches int,
) ([]fleetproto.APIKeySnapshot, time.Time, int64, bool, error) {
	var out []fleetproto.APIKeySnapshot
	curT, curID := cursorTime.UTC(), cursorID
	done := ready
	for batch := 0; batch < maxBatches; batch++ {
		q := db.APIKey.Query()
		if !curT.IsZero() {
			q = q.Where(apikey.Or(
				apikey.UpdatedAtGT(curT),
				apikey.And(apikey.UpdatedAtEQ(curT), apikey.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(apikey.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(apikey.FieldUpdatedAt), officialent.Asc(apikey.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, ready, fmt.Errorf("collect: query api_keys: %w", err)
		}
		if len(rows) == 0 {
			done = true
			break
		}
		prevT, prevID := curT, curID
		for _, r := range rows {
			if ready || r.DeletedAt == nil {
				// Never store or emit the raw key; derive only prefix and mask.
				prefix, mask := fleetproto.MaskAPIKey(r.Key)
				out = append(out, fleetproto.APIKeySnapshot{
					ID:              r.ID,
					UserID:          r.UserID,
					GroupID:         r.GroupID,
					Name:            r.Name,
					Prefix:          prefix,
					Mask:            mask,
					Status:          r.Status,
					QuotaMicros:     fleetproto.FloatToMicrosOrZero(r.Quota),
					QuotaUsedMicros: fleetproto.FloatToMicrosOrZero(r.QuotaUsed),
					LastUsedAt:      utcTimePtr(r.LastUsedAt),
					ExpiresAt:       utcTimePtr(r.ExpiresAt),
					UpdatedAt:       r.UpdatedAt.UTC(),
					DeletedAt:       utcTimePtr(r.DeletedAt),
				})
			}
			rt := r.UpdatedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
		}
		if len(rows) < batchSize {
			done = true
			break
		}
		if !advancesCursor(prevT, prevID, curT, curID) {
			break
		}
	}
	return out, curT, curID, done, nil
}

func collectAccounts(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	ready bool,
	batchSize int,
	maxBatches int,
) ([]fleetproto.AccountSnapshot, time.Time, int64, bool, error) {
	var out []fleetproto.AccountSnapshot
	curT, curID := cursorTime.UTC(), cursorID
	done := ready
	for batch := 0; batch < maxBatches; batch++ {
		q := db.Account.Query()
		if !curT.IsZero() {
			q = q.Where(account.Or(
				account.UpdatedAtGT(curT),
				account.And(account.UpdatedAtEQ(curT), account.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(account.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(account.FieldUpdatedAt), officialent.Asc(account.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, ready, fmt.Errorf("collect: query accounts: %w", err)
		}
		if len(rows) == 0 {
			done = true
			break
		}
		prevT, prevID := curT, curID
		for _, r := range rows {
			if ready || r.DeletedAt == nil {
				probe := extractUpstreamBillingProbe(r.Extra)
				out = append(out, fleetproto.AccountSnapshot{
					ID:                                   r.ID,
					Name:                                 r.Name,
					Platform:                             r.Platform,
					Type:                                 r.Type,
					Status:                               r.Status,
					Schedulable:                          r.Schedulable,
					Priority:                             r.Priority,
					Concurrency:                          r.Concurrency,
					RateMultiplierMicros:                 fleetproto.FloatToMicrosOrZero(r.RateMultiplier),
					UpstreamProbeStatus:                  probe.status,
					UpstreamRateMultiplierMicros:         probe.resolvedRateMicros,
					UpstreamEffectiveRateMultiplierMicro: probe.effectiveRateMicros,
					UpstreamSyncedRateMultiplierMicros:   probe.syncedRateMicros,
					UpstreamRateSyncEnabled:              probe.rateSyncEnabled,
					UpstreamProbeReceivedAt:              probe.receivedAt,
					LastUsedAt:                           utcTimePtr(r.LastUsedAt),
					ExpiresAt:                            utcTimePtr(r.ExpiresAt),
					UpdatedAt:                            r.UpdatedAt.UTC(),
					DeletedAt:                            utcTimePtr(r.DeletedAt),
				})
			}
			rt := r.UpdatedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
		}
		if len(rows) < batchSize {
			done = true
			break
		}
		if !advancesCursor(prevT, prevID, curT, curID) {
			break
		}
	}
	return out, curT, curID, done, nil
}

func collectGroups(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	ready bool,
	batchSize int,
	maxBatches int,
) ([]fleetproto.GroupSnapshot, time.Time, int64, bool, error) {
	var out []fleetproto.GroupSnapshot
	curT, curID := cursorTime.UTC(), cursorID
	done := ready
	for batch := 0; batch < maxBatches; batch++ {
		q := db.Group.Query()
		if !curT.IsZero() {
			q = q.Where(group.Or(
				group.UpdatedAtGT(curT),
				group.And(group.UpdatedAtEQ(curT), group.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(group.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(group.FieldUpdatedAt), officialent.Asc(group.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, ready, fmt.Errorf("collect: query groups: %w", err)
		}
		if len(rows) == 0 {
			done = true
			break
		}
		prevT, prevID := curT, curID
		for _, r := range rows {
			if ready || r.DeletedAt == nil {
				out = append(out, fleetproto.GroupSnapshot{
					ID:                       r.ID,
					Name:                     r.Name,
					Platform:                 r.Platform,
					Status:                   r.Status,
					IsExclusive:              r.IsExclusive,
					RateMultiplierMicros:     fleetproto.FloatToMicrosOrZero(r.RateMultiplier),
					PeakRateEnabled:          r.PeakRateEnabled,
					PeakStart:                r.PeakStart,
					PeakEnd:                  r.PeakEnd,
					PeakRateMultiplierMicros: fleetproto.FloatToMicrosOrZero(r.PeakRateMultiplier),
					UpdatedAt:                r.UpdatedAt.UTC(),
					DeletedAt:                utcTimePtr(r.DeletedAt),
				})
			}
			rt := r.UpdatedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
		}
		if len(rows) < batchSize {
			done = true
			break
		}
		if !advancesCursor(prevT, prevID, curT, curID) {
			break
		}
	}
	return out, curT, curID, done, nil
}

func collectAccountGroups(
	ctx context.Context,
	db *officialent.Client,
	accountIDs []int64,
) ([]fleetproto.AccountGroupSnapshot, error) {
	if len(accountIDs) == 0 {
		return nil, nil
	}
	rows, err := db.AccountGroup.Query().
		Where(accountgroup.AccountIDIn(accountIDs...)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("collect: query account_groups: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]fleetproto.AccountGroupSnapshot, 0, len(rows))
	for _, r := range rows {
		out = append(out, fleetproto.AccountGroupSnapshot{
			AccountID: r.AccountID,
			GroupID:   r.GroupID,
			Priority:  r.Priority,
			CreatedAt: r.CreatedAt.UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AccountID != out[j].AccountID {
			return out[i].AccountID < out[j].AccountID
		}
		return out[i].GroupID < out[j].GroupID
	})
	return out, nil
}

type upstreamBillingProbeMeta struct {
	status              string
	rateSyncEnabled     bool
	resolvedRateMicros  *int64
	effectiveRateMicros *int64
	syncedRateMicros    *int64
	receivedAt          *time.Time
}

func extractUpstreamBillingProbe(extra map[string]any) upstreamBillingProbeMeta {
	var meta upstreamBillingProbeMeta
	if len(extra) == 0 {
		return meta
	}
	if enabled, ok := extra["upstream_billing_rate_sync_enabled"].(bool); ok {
		meta.rateSyncEnabled = enabled
	}
	rawProbe, ok := extra["upstream_billing_probe"]
	if !ok || rawProbe == nil {
		return meta
	}
	buf, err := json.Marshal(rawProbe)
	if err != nil {
		return meta
	}
	var snap struct {
		Status               string     `json:"status"`
		ReceivedAt           *time.Time `json:"received_at"`
		SyncedRateMultiplier *float64   `json:"synced_rate_multiplier"`
		Data                 struct {
			ResolvedRateMultiplier  *float64 `json:"resolved_rate_multiplier"`
			EffectiveRateMultiplier *float64 `json:"effective_rate_multiplier"`
		} `json:"data"`
	}
	if err := json.Unmarshal(buf, &snap); err != nil {
		return meta
	}
	switch strings.TrimSpace(snap.Status) {
	case "ok", "unsupported", "failed":
		meta.status = strings.TrimSpace(snap.Status)
	}
	meta.receivedAt = utcTimePtr(snap.ReceivedAt)
	meta.syncedRateMicros = floatPtrToMicrosPtr(snap.SyncedRateMultiplier)
	meta.resolvedRateMicros = floatPtrToMicrosPtr(snap.Data.ResolvedRateMultiplier)
	meta.effectiveRateMicros = floatPtrToMicrosPtr(snap.Data.EffectiveRateMultiplier)
	return meta
}

func floatPtrToMicrosPtr(v *float64) *int64 {
	if v == nil {
		return nil
	}
	m, err := fleetproto.FloatToMicros(*v)
	if err != nil {
		return nil
	}
	return &m
}

func utcTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
