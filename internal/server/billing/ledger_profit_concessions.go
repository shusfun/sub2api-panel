package billing

import (
	"context"

	"sub2api-panel/ent"
	"sub2api-panel/ent/balancesourceledger"
	"sub2api-panel/internal/center/fleetstore"
)

// ledgerProfitConcessions aggregates balance_source_ledger entries within
// [startUnix, endUnix) into exact int64 micro-unit concession buckets and
// keeps unregistered entries isolated.
func (h *handler) ledgerProfitConcessions(
	ctx context.Context,
	db *ent.Client,
	allSites bool,
	siteIDs []int64,
	startUnix, endUnix int64,
	view *LedgerProfitSummary,
) error {
	if db == nil {
		return nil
	}
	q := db.BalanceSourceLedger.Query().Where(
		balancesourceledger.OccurredAtGTE(startUnix),
		balancesourceledger.OccurredAtLT(endUnix),
	)
	if !allSites {
		if len(siteIDs) == 0 {
			return nil
		}
		q = q.Where(balancesourceledger.SiteIDIn(siteIDs...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return err
	}
	var c LedgerProfitConcessions
	var totalConcession, receivedTotal, refundTotal int64
	var unregMicros, unregCount int64
	for _, r := range rows {
		if r.Unregistered || r.EntryType == fleetstore.EntryTypeUnregistered {
			unregMicros += r.FaceValueMicros
			unregCount++
			continue
		}
		switch r.EntryType {
		case fleetstore.BatchTypeShopSale, fleetstore.BatchTypeDiscount, fleetstore.AdjustSourceOfflinePayment:
			c.DiscountMicros += r.ConcessionMicros
			receivedTotal += r.ReceivedMicros
		case fleetstore.BatchTypeGift:
			c.GiftMicros += r.ConcessionMicros
		case fleetstore.BatchTypeCompensation:
			c.CompensationMicros += r.ConcessionMicros
		case fleetstore.EntryTypePromo:
			c.PromoMicros += r.ConcessionMicros
		case fleetstore.EntryTypeInvite:
			c.InviteMicros += r.ConcessionMicros
		case fleetstore.AdjustSourceCorrectionClawback:
			c.ClawbackMicros += r.ConcessionMicros
		case fleetstore.AdjustSourceOfflineRefund:
			refundTotal += r.ReceivedMicros
			receivedTotal += r.ReceivedMicros
		}
		totalConcession += r.ConcessionMicros
	}
	view.Concessions = c
	view.ConcessionTotalMicros = totalConcession
	view.ActivatedReceivedMicros = receivedTotal
	view.OfflineRefundMicros = refundTotal
	view.UnregisteredMicros = unregMicros
	view.UnregisteredCount = unregCount
	view.NetProfitMicros = view.GrossProfitMicros - totalConcession
	return nil
}
