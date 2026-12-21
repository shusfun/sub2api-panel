package fleetstore

import "errors"

// Balance source ledger constants shared across ingest, users, and billing.
const (
	BatchTypeShopSale     = "shop_sale"
	BatchTypeDiscount     = "discount"
	BatchTypeGift         = "gift"
	BatchTypeCompensation = "compensation"

	AdjustSourceOfflinePayment     = "offline_payment"
	AdjustSourceGift               = "gift"
	AdjustSourceCompensation       = "compensation"
	AdjustSourceOfflineRefund      = "offline_refund"
	AdjustSourceCorrectionClawback = "correction_clawback"

	SourceKindRedeemCode  = "redeem_code"
	SourceKindAdminAdjust = "admin_adjust"
	SourceKindPromoUsage  = "promo_usage"
	SourceKindInviteBonus = "invite_bonus"

	EntryTypePromo        = "promo"
	EntryTypeInvite       = "invite"
	EntryTypeUnregistered = "unregistered"

	BonusStatusInactive = "inactive"
	BonusStatusPending  = "pending"
	BonusStatusCredited = "credited"
	BonusStatusFailed   = "failed"

	RefTableRedeemCodes     = "redeem_codes"
	RefTableRedeemDirect    = "redeem_direct"
	RefTablePromoCodeUsages = "promo_code_usages"
	RefTableAdminAdjust     = "admin_adjust"

	// MaxBalanceMicros matches the upstream single-adjustment limit ($1,000,000).
	MaxBalanceMicros int64 = 1_000_000 * MicroScale
)

// ErrInvalidReceivedAmount indicates received micros violate 0 <= received <= face value.
var ErrInvalidReceivedAmount = errors.New("fleetstore: invalid received amount")

// ValidBatchType reports whether t is an accepted balance code batch type.
func ValidBatchType(t string) bool {
	switch t {
	case BatchTypeShopSale, BatchTypeDiscount, BatchTypeGift, BatchTypeCompensation:
		return true
	default:
		return false
	}
}

// ValidateBatchReceived checks batch_type and unit_received_micros against faceMicros.
// Gift and compensation batches must have unit_received_micros == 0.
func ValidateBatchReceived(batchType string, unitReceived *int64, faceMicros int64) (int64, bool) {
	if !ValidBatchType(batchType) || faceMicros <= 0 || unitReceived == nil {
		return 0, false
	}
	rec := *unitReceived
	if rec < 0 || rec > faceMicros {
		return 0, false
	}
	if (batchType == BatchTypeGift || batchType == BatchTypeCompensation) && rec != 0 {
		return 0, false
	}
	return rec, true
}

// ValidAdjustSourceForAdd reports whether source is valid when adding balance.
func ValidAdjustSourceForAdd(source string) bool {
	switch source {
	case AdjustSourceOfflinePayment, AdjustSourceGift, AdjustSourceCompensation:
		return true
	default:
		return false
	}
}

// ValidAdjustSourceForSubtract reports whether source is valid when subtracting balance.
func ValidAdjustSourceForSubtract(source string) bool {
	switch source {
	case AdjustSourceOfflineRefund, AdjustSourceCorrectionClawback:
		return true
	default:
		return false
	}
}

// ValidAdjustSource reports whether source is a known balance adjustment source.
func ValidAdjustSource(source string) bool {
	return ValidAdjustSourceForAdd(source) || ValidAdjustSourceForSubtract(source)
}

// ComputeAdjustLedgerAmounts computes signed (received, concession) micro amounts
// for an admin balance adjustment given its signed delta.
//
// Add sources (delta > 0):
//   - offline_payment: received = [0..delta], concession = delta - received
//   - gift / compensation: received = 0, concession = delta
//
// Subtract sources (delta < 0):
//   - offline_refund: received = -refund (default delta, reduces revenue), concession = 0
//   - correction_clawback: received = 0, concession = delta (negative, reduces concession)
func ComputeAdjustLedgerAmounts(source string, signedDelta int64, receivedOpt *int64) (received, concession int64, ok bool) {
	if signedDelta > 0 {
		switch source {
		case AdjustSourceOfflinePayment:
			if receivedOpt == nil {
				return 0, 0, false
			}
			r := *receivedOpt
			if r < 0 || r > signedDelta {
				return 0, 0, false
			}
			return r, signedDelta - r, true
		case AdjustSourceGift, AdjustSourceCompensation:
			if receivedOpt != nil && *receivedOpt != 0 {
				return 0, 0, false
			}
			return 0, signedDelta, true
		default:
			return 0, 0, false
		}
	}
	if signedDelta < 0 {
		abs := -signedDelta
		switch source {
		case AdjustSourceOfflineRefund:
			if receivedOpt == nil {
				return signedDelta, 0, true
			}
			r := *receivedOpt
			if r < 0 || r > abs {
				return 0, 0, false
			}
			return -r, 0, true
		case AdjustSourceCorrectionClawback:
			if receivedOpt != nil && *receivedOpt != 0 {
				return 0, 0, false
			}
			return 0, signedDelta, true
		default:
			return 0, 0, false
		}
	}
	return 0, 0, false
}

// ComputeCodeActivationAmounts calculates (received, concession) for a center-issued
// balance redeem code upon activation.
func ComputeCodeActivationAmounts(batchType string, faceMicros, unitReceivedMicros int64) (received, concession int64) {
	if faceMicros <= 0 {
		return 0, 0
	}
	if batchType == BatchTypeGift || batchType == BatchTypeCompensation {
		return 0, faceMicros
	}
	rec := unitReceivedMicros
	if rec < 0 {
		rec = 0
	} else if rec > faceMicros {
		rec = faceMicros
	}
	return rec, faceMicros - rec
}

// InviteBonusOpID builds the fixed idempotent operation ID for an invite code bonus.
func InviteBonusOpID(siteKey string, codeID int64) string {
	return "invite-bonus:" + siteKey + ":" + itoa64(codeID)
}

// RedeemEventKey builds the idempotent balance_source_ledger key for a redeem code activation.
func RedeemEventKey(siteID, codeID int64) string {
	return "redeem:" + itoa64(siteID) + ":" + itoa64(codeID)
}

// PromoEventKey builds the idempotent balance_source_ledger key for a promo code usage.
func PromoEventKey(siteID, usageID int64) string {
	return "promo:" + itoa64(siteID) + ":" + itoa64(usageID)
}

// AdjustEventKey builds the idempotent balance_source_ledger key for an admin balance adjustment.
func AdjustEventKey(siteKey, opID string) string {
	return "adjust:" + siteKey + ":" + opID
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
