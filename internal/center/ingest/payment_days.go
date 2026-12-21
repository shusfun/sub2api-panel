package ingest

import (
	"context"
	"encoding/json"
	"errors"

	"sub2api-panel/ent"
	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/schema"
	"sub2api-panel/internal/fleetproto"
)

// PaymentDayStore persists site daily payment order rollups reported by Gate.
type PaymentDayStore interface {
	ApplyPaymentDays(ctx context.Context, siteID int64, items []fleetproto.PaymentDaySnapshot, nowUnix int64) error
}

// WithPaymentDays configures the store for site daily payment order summaries.
func WithPaymentDays(ps PaymentDayStore) Option {
	return func(in *Ingestor) {
		if ps != nil {
			in.paymentDays = ps
		}
	}
}

// EntPaymentDayStore idempotently upserts PaymentDay rows with no-op suppression
// so unchanged re-reports produce zero database writes.
type EntPaymentDayStore struct {
	db *ent.Client
}

// NewEntPaymentDayStore constructs an Ent-backed PaymentDayStore.
func NewEntPaymentDayStore(db *ent.Client) *EntPaymentDayStore {
	return &EntPaymentDayStore{db: db}
}

func (in *Ingestor) applyPaymentDays(ctx context.Context, siteID int64, report fleetproto.Report, nowUnix int64) error {
	if in.paymentDays == nil || len(report.PaymentDays) == 0 {
		return nil
	}
	return in.paymentDays.ApplyPaymentDays(ctx, siteID, report.PaymentDays, nowUnix)
}

func (s *EntPaymentDayStore) ApplyPaymentDays(ctx context.Context, siteID int64, items []fleetproto.PaymentDaySnapshot, nowUnix int64) error {
	if s == nil || s.db == nil {
		return errors.New("ingest: payment day db is nil")
	}
	if len(items) == 0 {
		return nil
	}
	for _, it := range items {
		if it.Day == "" {
			continue
		}
		methods := make([]schema.PaymentMethodDayJSON, 0, len(it.PaymentMethods))
		for _, m := range it.PaymentMethods {
			methods = append(methods, schema.PaymentMethodDayJSON{
				Type:              m.Type,
				AmountMicros:      m.AmountMicros,
				BonusAmountMicros: m.BonusAmountMicros,
				PayAmountMicros:   m.PayAmountMicros,
				Count:             m.Count,
			})
		}
		topUsers := make([]schema.PaymentTopUserDayJSON, 0, len(it.TopUsers))
		for _, u := range it.TopUsers {
			topUsers = append(topUsers, schema.PaymentTopUserDayJSON{
				UserID:       u.UserID,
				AmountMicros: u.AmountMicros,
				Count:        u.Count,
			})
		}

		existing, err := s.db.PaymentDay.Query().
			Where(paymentday.SiteIDEQ(siteID), paymentday.DayEQ(it.Day)).
			Only(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return err
		}
		if existing == nil {
			if err := s.db.PaymentDay.Create().
				SetSiteID(siteID).
				SetDay(it.Day).
				SetAmountMicros(it.AmountMicros).
				SetBonusAmountMicros(it.BonusAmountMicros).
				SetPayAmountMicros(it.PayAmountMicros).
				SetRefundAmountMicros(it.RefundAmountMicros).
				SetOrderCount(it.OrderCount).
				SetPaymentMethods(methods).
				SetTopUsers(topUsers).
				SetUpdatedAt(nowUnix).
				Exec(ctx); err != nil {
				return err
			}
			continue
		}
		if existing.AmountMicros == it.AmountMicros &&
			existing.BonusAmountMicros == it.BonusAmountMicros &&
			existing.PayAmountMicros == it.PayAmountMicros &&
			existing.RefundAmountMicros == it.RefundAmountMicros &&
			existing.OrderCount == it.OrderCount &&
			equalJSONBytes(existing.PaymentMethods, methods) &&
			equalJSONBytes(existing.TopUsers, topUsers) {
			continue
		}
		if err := s.db.PaymentDay.UpdateOneID(existing.ID).
			SetAmountMicros(it.AmountMicros).
			SetBonusAmountMicros(it.BonusAmountMicros).
			SetPayAmountMicros(it.PayAmountMicros).
			SetRefundAmountMicros(it.RefundAmountMicros).
			SetOrderCount(it.OrderCount).
			SetPaymentMethods(methods).
			SetTopUsers(topUsers).
			SetUpdatedAt(nowUnix).
			Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

func equalJSONBytes(a, b any) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(ab) == string(bb)
}
