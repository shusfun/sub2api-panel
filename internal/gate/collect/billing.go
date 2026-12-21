package collect

import (
	"context"
	"fmt"
	"time"

	"sub2api-panel/internal/fleetproto"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/promocodeusage"
	"sub2api-panel/official/redeemcode"
)

const maxActivationNotesLen = 255

var trackedRedeemTypes = []string{"balance", "invitation", "admin_balance"}

// collectRedeemActivations incrementally reads activated official redeem_codes
// rows of types balance, invitation, and admin_balance using a monotonic
// (used_at, id) cursor so older codes activated later are always captured.
//
// Cost note (Sub2API v0.2.30): redeem_codes.used_at has NO index; existing
// indexes are on (expires_at, group_id, status, used_by). Filtering by
// status = 'used' first uses idx_redeem_codes_status to narrow the candidate
// set before evaluating type IN (...) and the (used_at, id) cursor predicate.
// Memory and work per cycle are strictly bounded by batchSize * maxBatches.
// Idle cycles with no newly activated codes advance no cursor and perform zero writes.
func collectRedeemActivations(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	batchSize int,
	maxBatches int,
) ([]fleetproto.RedeemActivationSnapshot, time.Time, int64, error) {
	var out []fleetproto.RedeemActivationSnapshot
	curT, curID := cursorTime.UTC(), cursorID
	for batch := 0; batch < maxBatches; batch++ {
		q := db.RedeemCode.Query().Where(
			redeemcode.StatusEQ("used"),
			redeemcode.TypeIn(trackedRedeemTypes...),
			redeemcode.UsedAtNotNil(),
		)
		if !curT.IsZero() {
			q = q.Where(redeemcode.Or(
				redeemcode.UsedAtGT(curT),
				redeemcode.And(redeemcode.UsedAtEQ(curT), redeemcode.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(redeemcode.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(redeemcode.FieldUsedAt), officialent.Asc(redeemcode.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, fmt.Errorf("collect: query redeem_codes: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		prevT, prevID := curT, curID
		for _, r := range rows {
			if r.UsedAt == nil {
				continue
			}
			rt := r.UsedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
			notes := ""
			if r.Notes != nil {
				notes = truncateRunes(*r.Notes, maxActivationNotesLen)
			}
			out = append(out, fleetproto.RedeemActivationSnapshot{
				ID:          r.ID,
				Type:        r.Type,
				ValueMicros: fleetproto.FloatToMicrosOrZero(r.Value),
				Status:      r.Status,
				UsedBy:      r.UsedBy,
				UsedAt:      rt,
				CreatedAt:   r.CreatedAt.UTC(),
				Notes:       notes,
			})
		}
		if !advancesCursor(prevT, prevID, curT, curID) || len(rows) < batchSize {
			break
		}
	}
	return out, curT, curID, nil
}

// collectPromoUsages incrementally reads official promo_code_usages rows using
// a monotonic (used_at, id) cursor.
//
// Cost note (Sub2API v0.2.30): promo_code_usages has indexes on user_id and
// promo_code_id only (no index on used_at). Reads remain bounded per cycle by
// batchSize * maxBatches; idle cycles advance no cursor and perform zero writes.
func collectPromoUsages(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	batchSize int,
	maxBatches int,
) ([]fleetproto.PromoUsageSnapshot, time.Time, int64, error) {
	var out []fleetproto.PromoUsageSnapshot
	curT, curID := cursorTime.UTC(), cursorID
	for batch := 0; batch < maxBatches; batch++ {
		q := db.PromoCodeUsage.Query()
		if !curT.IsZero() {
			q = q.Where(promocodeusage.Or(
				promocodeusage.UsedAtGT(curT),
				promocodeusage.And(promocodeusage.UsedAtEQ(curT), promocodeusage.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(promocodeusage.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(promocodeusage.FieldUsedAt), officialent.Asc(promocodeusage.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, fmt.Errorf("collect: query promo_code_usages: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		prevT, prevID := curT, curID
		for _, r := range rows {
			rt := r.UsedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
			bonusMicros := fleetproto.FloatToMicrosOrZero(r.BonusAmount)
			if bonusMicros < 0 {
				bonusMicros = 0
			}
			out = append(out, fleetproto.PromoUsageSnapshot{
				ID:                r.ID,
				PromoCodeID:       r.PromoCodeID,
				UserID:            r.UserID,
				BonusAmountMicros: bonusMicros,
				UsedAt:            rt,
			})
		}
		if !advancesCursor(prevT, prevID, curT, curID) || len(rows) < batchSize {
			break
		}
	}
	return out, curT, curID, nil
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}
