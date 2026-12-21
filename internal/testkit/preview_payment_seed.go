package testkit

import (
	"context"
	"fmt"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorrole"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/schema"
	"sub2api-panel/internal/center/fleetstore"
)

// ensurePreviewOperatorSiteGrant converges an operator's site grants to exactly
// one (roleCode, siteID) grant, performing zero DB writes when already converged.
func ensurePreviewOperatorSiteGrant(ctx context.Context, db *ent.Client, email, roleCode string, siteID int64, nowUnix int64) error {
	op, err := db.Operator.Query().Where(operator.EmailEQ(email)).Only(ctx)
	if err != nil {
		return fmt.Errorf("lookup operator %s for grant: %w", email, err)
	}
	grants, err := db.OperatorSiteGrant.Query().
		Where(operatorsitegrant.OperatorIDEQ(int64(op.ID))).
		All(ctx)
	if err != nil {
		return fmt.Errorf("list grants for %s: %w", email, err)
	}
	if len(grants) == 1 && grants[0].SiteID == siteID && string(grants[0].RoleCode) == roleCode {
		return nil
	}
	if _, err := db.OperatorSiteGrant.Delete().
		Where(operatorsitegrant.OperatorIDEQ(int64(op.ID))).
		Exec(ctx); err != nil {
		return fmt.Errorf("clear stale grants for %s: %w", email, err)
	}
	if _, err := db.OperatorSiteGrant.Create().
		SetOperatorID(int64(op.ID)).
		SetRoleCode(operatorsitegrant.RoleCode(operatorrole.Code(roleCode))).
		SetSiteID(siteID).
		SetCreatedAt(nowUnix).
		Save(ctx); err != nil {
		return fmt.Errorf("create grant for %s: %w", email, err)
	}
	return nil
}

// seedPreviewPaymentDays aligns center payment_days for previewSingleSiteKey
// with seeded paid order #101 (Amount 19.9 / Bonus 2.0 / Paid 17.9).
func seedPreviewPaymentDays(ctx context.Context, db *ent.Client, siteIDByKey map[string]int64, now time.Time) error {
	sid := siteIDByKey[previewSingleSiteKey]
	if sid <= 0 {
		return nil
	}
	loc, err := time.LoadLocation(fleetstore.DefaultTimezone)
	if err != nil {
		loc = time.UTC
	}
	day := now.In(loc).Format("2006-01-02")
	exists, err := db.PaymentDay.Query().Where(paymentday.SiteIDEQ(sid), paymentday.DayEQ(day)).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return db.PaymentDay.Create().
		SetSiteID(sid).
		SetDay(day).
		SetAmountMicros(19_900_000).
		SetBonusAmountMicros(2_000_000).
		SetPayAmountMicros(17_900_000).
		SetRefundAmountMicros(0).
		SetOrderCount(1).
		SetPaymentMethods([]schema.PaymentMethodDayJSON{{
			Type:              "alipay",
			AmountMicros:      19_900_000,
			BonusAmountMicros: 2_000_000,
			PayAmountMicros:   17_900_000,
			Count:             1,
		}}).
		SetTopUsers([]schema.PaymentTopUserDayJSON{{
			UserID:       2,
			AmountMicros: 19_900_000,
			Count:        1,
		}}).
		SetUpdatedAt(now.UTC().Unix()).
		Exec(ctx)
}
