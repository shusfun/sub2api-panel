package collect

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/paymentorder"
)

const (
	// paymentDayMaxAffected caps how many distinct local days are recomputed per
	// collection cycle to keep per-cycle DB work strictly bounded.
	paymentDayMaxAffected = 31
)

func isPaidPaymentStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "completed", "paid", "recharging":
		return true
	default:
		return false
	}
}

func paymentOrderAttrTime(o *officialent.PaymentOrder) time.Time {
	if o.PaidAt != nil && !o.PaidAt.IsZero() {
		return o.PaidAt.UTC()
	}
	if o.CompletedAt != nil && !o.CompletedAt.IsZero() {
		return o.CompletedAt.UTC()
	}
	return o.CreatedAt.UTC()
}

// collectPaymentDays incrementally scans official payment_orders using a
// monotonic (updated_at, id) cursor so older orders that later transition to
// paid/completed/recharging or receive refunds are always captured.
//
// For each affected UTC day, it performs a bounded paginated scan over orders
// attributed to that day to emit an idempotent daily aggregate without ever
// sending raw order rows off the site host. Idle cycles return nil and perform
// zero recomputation or cursor writes.
func collectPaymentDays(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	batchSize int,
	maxBatches int,
) ([]fleetproto.PaymentDaySnapshot, time.Time, int64, error) {
	curT, curID := cursorTime.UTC(), cursorID
	affectedDays := make(map[string]struct{})
	lastT, lastID := curT, curID

	for batch := 0; batch < maxBatches; batch++ {
		q := db.PaymentOrder.Query()
		if !curT.IsZero() {
			q = q.Where(paymentorder.Or(
				paymentorder.UpdatedAtGT(curT),
				paymentorder.And(paymentorder.UpdatedAtEQ(curT), paymentorder.IDGT(curID)),
			))
		} else if curID > 0 {
			q = q.Where(paymentorder.IDGT(curID))
		}
		rows, err := q.
			Order(officialent.Asc(paymentorder.FieldUpdatedAt), officialent.Asc(paymentorder.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return nil, cursorTime, cursorID, fmt.Errorf("collect: query payment_orders cursor: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		prevT, prevID := curT, curID
		stoppedForDayCap := false
		for _, r := range rows {
			attrTime := paymentOrderAttrTime(r)
			day := attrTime.Format("2006-01-02")
			if _, exists := affectedDays[day]; !exists && len(affectedDays) >= paymentDayMaxAffected {
				stoppedForDayCap = true
				break
			}
			affectedDays[day] = struct{}{}
			rt := r.UpdatedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
		}
		if stoppedForDayCap || !advancesCursor(prevT, prevID, curT, curID) || len(rows) < batchSize {
			break
		}
	}

	if len(affectedDays) == 0 {
		return nil, lastT, lastID, nil
	}

	days := make([]string, 0, len(affectedDays))
	for d := range affectedDays {
		days = append(days, d)
	}
	sort.Strings(days)

	out := make([]fleetproto.PaymentDaySnapshot, 0, len(days))
	for _, day := range days {
		snap, err := aggregatePaymentDay(ctx, db, day, batchSize)
		if err != nil {
			return nil, cursorTime, cursorID, err
		}
		out = append(out, snap)
	}
	return out, curT, curID, nil
}

func aggregatePaymentDay(
	ctx context.Context,
	db *officialent.Client,
	day string,
	batchSize int,
) (fleetproto.PaymentDaySnapshot, error) {
	dayStart, err := time.Parse("2006-01-02", day)
	if err != nil {
		return fleetproto.PaymentDaySnapshot{}, fmt.Errorf("collect: invalid payment day %q: %w", day, err)
	}
	dayStart = dayStart.UTC()
	dayEnd := dayStart.Add(24 * time.Hour)

	snap := fleetproto.PaymentDaySnapshot{Day: day}
	type methodAgg struct {
		amount int64
		bonus  int64
		pay    int64
		count  int64
	}
	type userAgg struct {
		amount int64
		count  int64
	}
	methods := make(map[string]*methodAgg)
	users := make(map[int64]*userAgg)

	var afterID int64
	for {
		q := db.PaymentOrder.Query().
			Where(
				paymentorder.Or(
					paymentorder.And(paymentorder.PaidAtGTE(dayStart), paymentorder.PaidAtLT(dayEnd)),
					paymentorder.And(paymentorder.PaidAtIsNil(), paymentorder.CompletedAtGTE(dayStart), paymentorder.CompletedAtLT(dayEnd)),
					paymentorder.And(paymentorder.PaidAtIsNil(), paymentorder.CompletedAtIsNil(), paymentorder.CreatedAtGTE(dayStart), paymentorder.CreatedAtLT(dayEnd)),
				),
			)
		if afterID > 0 {
			q = q.Where(paymentorder.IDGT(afterID))
		}
		rows, err := q.
			Order(officialent.Asc(paymentorder.FieldID)).
			Limit(batchSize).
			All(ctx)
		if err != nil {
			return fleetproto.PaymentDaySnapshot{}, fmt.Errorf("collect: aggregate payment_orders day %s: %w", day, err)
		}
		if len(rows) == 0 {
			break
		}
		for _, r := range rows {
			if r.ID > afterID {
				afterID = r.ID
			}
			// Refunds are accumulated independently of the paid-order status whitelist.
			if refund := fleetproto.FloatToMicrosOrZero(r.RefundAmount); refund > 0 {
				snap.RefundAmountMicros += refund
			}
			if !isPaidPaymentStatus(r.Status) {
				continue
			}
			amt := fleetproto.FloatToMicrosOrZero(r.Amount)
			bonus := fleetproto.FloatToMicrosOrZero(r.BonusAmount)
			pay := fleetproto.FloatToMicrosOrZero(r.PayAmount)
			if amt < 0 {
				amt = 0
			}
			if bonus < 0 {
				bonus = 0
			}
			if pay < 0 {
				pay = 0
			}
			snap.AmountMicros += amt
			snap.BonusAmountMicros += bonus
			snap.PayAmountMicros += pay
			snap.OrderCount++

			pType := strings.TrimSpace(strings.ToLower(r.PaymentType))
			if pType == "" {
				pType = "unknown"
			}
			ma, ok := methods[pType]
			if !ok {
				ma = &methodAgg{}
				methods[pType] = ma
			}
			ma.amount += amt
			ma.bonus += bonus
			ma.pay += pay
			ma.count++

			if r.UserID > 0 {
				ua, ok := users[r.UserID]
				if !ok {
					ua = &userAgg{}
					users[r.UserID] = ua
				}
				ua.amount += amt
				ua.count++
			}
		}
		if len(rows) < batchSize {
			break
		}
	}

	if len(methods) > 0 {
		mList := make([]fleetproto.PaymentMethodDaySnapshot, 0, len(methods))
		for t, ma := range methods {
			mList = append(mList, fleetproto.PaymentMethodDaySnapshot{
				Type:              t,
				AmountMicros:      ma.amount,
				BonusAmountMicros: ma.bonus,
				PayAmountMicros:   ma.pay,
				Count:             ma.count,
			})
		}
		sort.Slice(mList, func(i, j int) bool {
			if mList[i].AmountMicros != mList[j].AmountMicros {
				return mList[i].AmountMicros > mList[j].AmountMicros
			}
			return mList[i].Type < mList[j].Type
		})
		snap.PaymentMethods = mList
	}

	if len(users) > 0 {
		uList := make([]fleetproto.PaymentTopUserDaySnapshot, 0, len(users))
		for uid, ua := range users {
			uList = append(uList, fleetproto.PaymentTopUserDaySnapshot{
				UserID:       uid,
				AmountMicros: ua.amount,
				Count:        ua.count,
			})
		}
		sort.Slice(uList, func(i, j int) bool {
			if uList[i].AmountMicros != uList[j].AmountMicros {
				return uList[i].AmountMicros > uList[j].AmountMicros
			}
			return uList[i].UserID < uList[j].UserID
		})
		if len(uList) > fleetproto.PaymentTopUsersLimit {
			uList = uList[:fleetproto.PaymentTopUsersLimit]
		}
		snap.TopUsers = uList
	}
	return snap, nil
}
