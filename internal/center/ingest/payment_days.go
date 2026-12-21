package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/paymenthour"
	"sub2api-panel/ent/schema"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
)

// PaymentDayStore persists site UTC hourly payment rollups reported by Gate and
// aggregates affected local calendar days into payment_days using the center's
// configured timezone.
type PaymentDayStore interface {
	ApplyPaymentHours(ctx context.Context, siteID int64, items []fleetproto.PaymentHourSnapshot, loc *time.Location, nowUnix int64) error
}

// WithPaymentDays configures the store for site payment order summaries.
func WithPaymentDays(ps PaymentDayStore) Option {
	return func(in *Ingestor) {
		if ps != nil {
			in.paymentDays = ps
		}
	}
}

// EntPaymentDayStore idempotently upserts PaymentHour rows and rolls affected
// local days into PaymentDay rows with no-op suppression so unchanged re-reports
// produce zero database writes.
type EntPaymentDayStore struct {
	db *ent.Client
}

// NewEntPaymentDayStore constructs an Ent-backed PaymentDayStore.
func NewEntPaymentDayStore(db *ent.Client) *EntPaymentDayStore {
	return &EntPaymentDayStore{db: db}
}

func (in *Ingestor) applyPaymentHours(ctx context.Context, siteID int64, report fleetproto.Report, nowUnix int64) error {
	if in.paymentDays == nil || len(report.PaymentHours) == 0 {
		return nil
	}
	return in.paymentDays.ApplyPaymentHours(ctx, siteID, report.PaymentHours, in.loc, nowUnix)
}

func (s *EntPaymentDayStore) ApplyPaymentHours(ctx context.Context, siteID int64, items []fleetproto.PaymentHourSnapshot, loc *time.Location, nowUnix int64) error {
	if s == nil || s.db == nil {
		return errors.New("ingest: payment day db is nil")
	}
	if len(items) == 0 {
		return nil
	}
	if loc == nil {
		var err error
		loc, err = time.LoadLocation(fleetstore.DefaultTimezone)
		if err != nil {
			loc = time.UTC
		}
	}

	changedHours := make([]int64, 0, len(items))
	for _, it := range items {
		if it.HourStart.IsZero() {
			continue
		}
		h := fleetstore.TruncateUTCHour(it.HourStart)
		methods := make([]schema.PaymentMethodDayJSON, 0, len(it.PaymentMethods))
		for _, m := range it.PaymentMethods {
			methods = append(methods, schema.PaymentMethodDayJSON{
				Type:              strings.TrimSpace(strings.ToLower(m.Type)),
				AmountMicros:      m.AmountMicros,
				BonusAmountMicros: m.BonusAmountMicros,
				PayAmountMicros:   m.PayAmountMicros,
				Count:             m.Count,
			})
		}
		users := make([]schema.PaymentTopUserDayJSON, 0, len(it.Users))
		for _, u := range it.Users {
			if u.UserID <= 0 {
				continue
			}
			users = append(users, schema.PaymentTopUserDayJSON{
				UserID:       u.UserID,
				AmountMicros: u.AmountMicros,
				Count:        u.Count,
			})
		}

		existing, err := s.db.PaymentHour.Query().
			Where(paymenthour.SiteIDEQ(siteID), paymenthour.HourEQ(h)).
			Only(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if existing == nil {
			if err := s.db.PaymentHour.Create().
				SetSiteID(siteID).
				SetHour(h).
				SetAmountMicros(it.AmountMicros).
				SetBonusAmountMicros(it.BonusAmountMicros).
				SetPayAmountMicros(it.PayAmountMicros).
				SetRefundAmountMicros(it.RefundAmountMicros).
				SetOrderCount(it.OrderCount).
				SetPaymentMethods(methods).
				SetUsers(users).
				SetUpdatedAt(nowUnix).
				Exec(ctx); err != nil {
				return err
			}
			changedHours = append(changedHours, h)
			continue
		}
		if existing.AmountMicros == it.AmountMicros &&
			existing.BonusAmountMicros == it.BonusAmountMicros &&
			existing.PayAmountMicros == it.PayAmountMicros &&
			existing.RefundAmountMicros == it.RefundAmountMicros &&
			existing.OrderCount == it.OrderCount &&
			equalJSONBytes(existing.PaymentMethods, methods) &&
			equalJSONBytes(existing.Users, users) {
			continue
		}
		if err := s.db.PaymentHour.UpdateOneID(existing.ID).
			SetAmountMicros(it.AmountMicros).
			SetBonusAmountMicros(it.BonusAmountMicros).
			SetPayAmountMicros(it.PayAmountMicros).
			SetRefundAmountMicros(it.RefundAmountMicros).
			SetOrderCount(it.OrderCount).
			SetPaymentMethods(methods).
			SetUsers(users).
			SetUpdatedAt(nowUnix).
			Exec(ctx); err != nil {
			return err
		}
		changedHours = append(changedHours, h)
	}

	if len(changedHours) == 0 {
		return nil
	}
	for _, day := range affectedLocalDays(changedHours, loc) {
		if err := s.rollupPaymentDay(ctx, siteID, day, loc, nowUnix); err != nil {
			return err
		}
	}
	return nil
}

func (s *EntPaymentDayStore) rollupPaymentDay(ctx context.Context, siteID int64, day string, loc *time.Location, nowUnix int64) error {
	startHour, endHour, err := fleetstore.DayUTCHourRange(day, loc)
	if err != nil {
		return err
	}
	hourRows, err := s.db.PaymentHour.Query().
		Where(
			paymenthour.SiteIDEQ(siteID),
			paymenthour.HourGTE(startHour),
			paymenthour.HourLT(endHour),
		).
		All(ctx)
	if err != nil {
		return err
	}
	if len(hourRows) == 0 {
		return nil
	}

	var amountMicros, bonusMicros, payMicros, refundMicros, orderCount int64
	methodMap := make(map[string]*schema.PaymentMethodDayJSON)
	userMap := make(map[int64]*schema.PaymentTopUserDayJSON)
	for _, hr := range hourRows {
		amountMicros += hr.AmountMicros
		bonusMicros += hr.BonusAmountMicros
		payMicros += hr.PayAmountMicros
		refundMicros += hr.RefundAmountMicros
		orderCount += hr.OrderCount

		for _, m := range hr.PaymentMethods {
			mType := strings.TrimSpace(strings.ToLower(m.Type))
			if mType == "" {
				mType = "unknown"
			}
			cur, ok := methodMap[mType]
			if !ok {
				cur = &schema.PaymentMethodDayJSON{Type: mType}
				methodMap[mType] = cur
			}
			cur.AmountMicros += m.AmountMicros
			cur.BonusAmountMicros += m.BonusAmountMicros
			cur.PayAmountMicros += m.PayAmountMicros
			cur.Count += m.Count
		}
		for _, u := range hr.Users {
			if u.UserID <= 0 {
				continue
			}
			cur, ok := userMap[u.UserID]
			if !ok {
				cur = &schema.PaymentTopUserDayJSON{UserID: u.UserID}
				userMap[u.UserID] = cur
			}
			cur.AmountMicros += u.AmountMicros
			cur.Count += u.Count
		}
	}

	methods := make([]schema.PaymentMethodDayJSON, 0, len(methodMap))
	for _, m := range methodMap {
		methods = append(methods, *m)
	}
	sort.Slice(methods, func(i, j int) bool {
		if methods[i].AmountMicros != methods[j].AmountMicros {
			return methods[i].AmountMicros > methods[j].AmountMicros
		}
		return methods[i].Type < methods[j].Type
	})

	topUsers := make([]schema.PaymentTopUserDayJSON, 0, len(userMap))
	for _, u := range userMap {
		topUsers = append(topUsers, *u)
	}
	sort.Slice(topUsers, func(i, j int) bool {
		if topUsers[i].AmountMicros != topUsers[j].AmountMicros {
			return topUsers[i].AmountMicros > topUsers[j].AmountMicros
		}
		return topUsers[i].UserID < topUsers[j].UserID
	})
	if len(topUsers) > fleetproto.PaymentTopUsersLimit {
		topUsers = topUsers[:fleetproto.PaymentTopUsersLimit]
	}

	existing, err := s.db.PaymentDay.Query().
		Where(paymentday.SiteIDEQ(siteID), paymentday.DayEQ(day)).
		Only(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}
	if existing == nil {
		return s.db.PaymentDay.Create().
			SetSiteID(siteID).
			SetDay(day).
			SetAmountMicros(amountMicros).
			SetBonusAmountMicros(bonusMicros).
			SetPayAmountMicros(payMicros).
			SetRefundAmountMicros(refundMicros).
			SetOrderCount(orderCount).
			SetPaymentMethods(methods).
			SetTopUsers(topUsers).
			SetUpdatedAt(nowUnix).
			Exec(ctx)
	}
	if existing.AmountMicros == amountMicros &&
		existing.BonusAmountMicros == bonusMicros &&
		existing.PayAmountMicros == payMicros &&
		existing.RefundAmountMicros == refundMicros &&
		existing.OrderCount == orderCount &&
		equalJSONBytes(existing.PaymentMethods, methods) &&
		equalJSONBytes(existing.TopUsers, topUsers) {
		return nil
	}
	return s.db.PaymentDay.UpdateOneID(existing.ID).
		SetAmountMicros(amountMicros).
		SetBonusAmountMicros(bonusMicros).
		SetPayAmountMicros(payMicros).
		SetRefundAmountMicros(refundMicros).
		SetOrderCount(orderCount).
		SetPaymentMethods(methods).
		SetTopUsers(topUsers).
		SetUpdatedAt(nowUnix).
		Exec(ctx)
}

func equalJSONBytes(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(ab) == string(bb)
}
