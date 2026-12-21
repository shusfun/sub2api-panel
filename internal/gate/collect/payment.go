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
	// paymentHourMaxAffected caps how many distinct UTC hours are recomputed per
	// collection cycle to keep per-cycle DB work strictly bounded.
	paymentHourMaxAffected = 168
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

// collectPaymentHours incrementally scans official payment_orders using a
// monotonic (updated_at, id) cursor so older orders that later transition to
// paid/completed/recharging or receive refunds are always captured.
//
// For each affected UTC hour, it performs a bounded paginated scan over orders
// attributed to that hour to emit an idempotent hourly aggregate without ever
// sending raw order rows off the site host. The center rolls UTC hours into
// local calendar days using its configured timezone. Idle cycles return nil and
// perform zero recomputation or cursor writes.
func collectPaymentHours(
	ctx context.Context,
	db *officialent.Client,
	cursorTime time.Time,
	cursorID int64,
	batchSize int,
	maxBatches int,
) ([]fleetproto.PaymentHourSnapshot, time.Time, int64, error) {
	curT, curID := cursorTime.UTC(), cursorID
	affectedHours := make(map[int64]struct{})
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
		stoppedForHourCap := false
		for _, r := range rows {
			hourUnix := paymentOrderAttrTime(r).Truncate(time.Hour).Unix()
			if _, exists := affectedHours[hourUnix]; !exists && len(affectedHours) >= paymentHourMaxAffected {
				stoppedForHourCap = true
				break
			}
			affectedHours[hourUnix] = struct{}{}
			rt := r.UpdatedAt.UTC()
			if advancesCursor(curT, curID, rt, r.ID) {
				curT, curID = rt, r.ID
			}
		}
		if stoppedForHourCap || !advancesCursor(prevT, prevID, curT, curID) || len(rows) < batchSize {
			break
		}
	}

	if len(affectedHours) == 0 {
		return nil, lastT, lastID, nil
	}

	hours := make([]int64, 0, len(affectedHours))
	for h := range affectedHours {
		hours = append(hours, h)
	}
	sort.Slice(hours, func(i, j int) bool { return hours[i] < hours[j] })

	out := make([]fleetproto.PaymentHourSnapshot, 0, len(hours))
	for _, hourUnix := range hours {
		snap, err := aggregatePaymentHour(ctx, db, hourUnix, batchSize)
		if err != nil {
			return nil, cursorTime, cursorID, err
		}
		out = append(out, snap)
	}
	return out, curT, curID, nil
}

func aggregatePaymentHour(
	ctx context.Context,
	db *officialent.Client,
	hourUnix int64,
	batchSize int,
) (fleetproto.PaymentHourSnapshot, error) {
	hourStart := time.Unix(hourUnix, 0).UTC()
	hourEnd := hourStart.Add(time.Hour)

	snap := fleetproto.PaymentHourSnapshot{HourStart: hourStart}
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
					paymentorder.And(paymentorder.PaidAtGTE(hourStart), paymentorder.PaidAtLT(hourEnd)),
					paymentorder.And(paymentorder.PaidAtIsNil(), paymentorder.CompletedAtGTE(hourStart), paymentorder.CompletedAtLT(hourEnd)),
					paymentorder.And(paymentorder.PaidAtIsNil(), paymentorder.CompletedAtIsNil(), paymentorder.CreatedAtGTE(hourStart), paymentorder.CreatedAtLT(hourEnd)),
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
			return fleetproto.PaymentHourSnapshot{}, fmt.Errorf("collect: aggregate payment_orders hour %s: %w", hourStart.Format(time.RFC3339), err)
		}
		if len(rows) == 0 {
			break
		}
		prevID := afterID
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
		if afterID <= prevID || len(rows) < batchSize {
			break
		}
	}

	if len(methods) > 0 {
		mList := make([]fleetproto.PaymentMethodHourSnapshot, 0, len(methods))
		for t, ma := range methods {
			mList = append(mList, fleetproto.PaymentMethodHourSnapshot{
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
		uList := make([]fleetproto.PaymentUserHourSnapshot, 0, len(users))
		for uid, ua := range users {
			uList = append(uList, fleetproto.PaymentUserHourSnapshot{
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
		if len(uList) > fleetproto.PaymentHourUsersLimit {
			uList = uList[:fleetproto.PaymentHourUsersLimit]
		}
		snap.Users = uList
	}
	return snap, nil
}
