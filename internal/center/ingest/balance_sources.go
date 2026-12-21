package ingest

import (
	"context"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/balancesourceledger"
	"sub2api-panel/ent/issue"
	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
)

const matchAdjustWindowSec int64 = 120

// InviteBonusHandler is invoked when an activated invitation code with a
// positive bonus_micros transitions to pending and needs its bonus balance credited.
type InviteBonusHandler func(ctx context.Context, siteID int64, issueOp string)

// WithInviteBonusHandler configures the callback triggered when a newly
// activated invitation code carries an attached balance bonus.
func WithInviteBonusHandler(fn InviteBonusHandler) Option {
	return func(in *Ingestor) {
		in.inviteBonusFn = fn
	}
}

// EntBalanceSourceStore persists redeem code activations, admin balance
// reconciliation links, promo code bonuses, and invitation bonus triggers into
// the center PostgreSQL database via Ent.
type EntBalanceSourceStore struct {
	db *ent.Client
}

// NewEntBalanceSourceStore constructs an Ent-backed BalanceSourceStore.
func NewEntBalanceSourceStore(db *ent.Client) *EntBalanceSourceStore {
	return &EntBalanceSourceStore{db: db}
}

// BalanceSourceStore persists balance-source events reported by site Gates.
type BalanceSourceStore interface {
	ApplyRedeemActivations(ctx context.Context, siteID int64, siteKey string, items []fleetproto.RedeemActivationSnapshot, nowUnix int64) (pendingInviteOps []string, err error)
	ApplyPromoUsages(ctx context.Context, siteID int64, items []fleetproto.PromoUsageSnapshot, nowUnix int64) error
}

func (in *Ingestor) applyBalanceSources(ctx context.Context, siteID int64, report fleetproto.Report, nowUnix int64) error {
	if in.balanceSources == nil {
		return nil
	}
	if len(report.RedeemActivations) > 0 {
		siteKey := ""
		if in.sites != nil {
			if st, err := in.sites.GetSiteState(ctx, siteID); err == nil && st != nil {
				siteKey = st.SiteKey
			}
		}
		ops, err := in.balanceSources.ApplyRedeemActivations(ctx, siteID, siteKey, report.RedeemActivations, nowUnix)
		if err != nil {
			return err
		}
		if in.inviteBonusFn != nil {
			for _, op := range ops {
				in.inviteBonusFn(ctx, siteID, op)
			}
		}
	}
	if len(report.PromoUsages) > 0 {
		if err := in.balanceSources.ApplyPromoUsages(ctx, siteID, report.PromoUsages, nowUnix); err != nil {
			return err
		}
	}
	return nil
}

func (s *EntBalanceSourceStore) ApplyRedeemActivations(
	ctx context.Context,
	siteID int64,
	siteKey string,
	items []fleetproto.RedeemActivationSnapshot,
	nowUnix int64,
) ([]string, error) {
	if s == nil || s.db == nil || len(items) == 0 {
		return nil, nil
	}
	var pendingOps []string
	for _, rc := range items {
		if rc.ID <= 0 || rc.Status != "used" || rc.UsedAt.IsZero() {
			continue
		}
		occurred := rc.UsedAt.UTC().Unix()
		if occurred <= 0 {
			occurred = nowUnix
		}
		switch rc.Type {
		case "balance":
			if err := s.applyBalanceCode(ctx, siteID, rc, occurred, nowUnix); err != nil {
				return nil, err
			}
		case "admin_balance":
			if err := s.applyAdminBalance(ctx, siteID, rc, occurred, nowUnix); err != nil {
				return nil, err
			}
		case "invitation":
			op, err := s.applyInvitationActivation(ctx, siteID, siteKey, rc, occurred)
			if err != nil {
				return nil, err
			}
			if op != "" {
				pendingOps = append(pendingOps, op)
			}
		}
	}
	return pendingOps, nil
}

func (s *EntBalanceSourceStore) applyBalanceCode(
	ctx context.Context,
	siteID int64,
	rc fleetproto.RedeemActivationSnapshot,
	occurred, nowUnix int64,
) error {
	eventKey := fleetstore.RedeemEventKey(siteID, rc.ID)
	exists, err := s.db.BalanceSourceLedger.Query().
		Where(balancesourceledger.EventKeyEQ(eventKey)).
		Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	alreadyLinked, err := s.db.BalanceSourceLedger.Query().
		Where(
			balancesourceledger.SiteIDEQ(siteID),
			balancesourceledger.RefTableEQ(fleetstore.RefTableRedeemCodes),
			balancesourceledger.RefIDEQ(rc.ID),
		).
		Exist(ctx)
	if err != nil {
		return err
	}
	if alreadyLinked {
		return nil
	}

	// Check if this balance code was directly created-and-redeemed by center before official ID was known.
	if rc.UsedBy != nil && *rc.UsedBy > 0 {
		matched, err := s.linkPendingLedgerRow(ctx, siteID, []string{fleetstore.SourceKindRedeemCode}, fleetstore.RefTableRedeemDirect, *rc.UsedBy, rc.ValueMicros, occurred, rc.ID)
		if err != nil {
			return err
		}
		if matched {
			return nil
		}
	}

	iss, err := s.db.Issue.Query().
		Where(issue.SiteIDEQ(siteID), issue.CodeIDEQ(rc.ID)).
		Order(ent.Desc(issue.FieldID)).
		First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return err
	}

	create := s.db.BalanceSourceLedger.Create().
		SetEventKey(eventKey).
		SetSiteID(siteID).
		SetSourceKind(fleetstore.SourceKindRedeemCode).
		SetRefTable(fleetstore.RefTableRedeemCodes).
		SetRefID(rc.ID).
		SetFaceValueMicros(rc.ValueMicros).
		SetNotes(strings.TrimSpace(rc.Notes)).
		SetOccurredAt(occurred).
		SetCreatedAt(nowUnix)
	if rc.UsedBy != nil && *rc.UsedBy > 0 {
		create.SetTargetUserID(*rc.UsedBy)
	}

	if iss != nil && fleetstore.ValidBatchType(iss.BatchType) {
		received, concession := fleetstore.ComputeCodeActivationAmounts(iss.BatchType, rc.ValueMicros, iss.UnitReceivedMicros)
		create.
			SetEntryType(iss.BatchType).
			SetOpID(iss.Op).
			SetActorID(iss.Actor).
			SetReceivedMicros(received).
			SetConcessionMicros(concession).
			SetUnregistered(false)
	} else {
		create.
			SetEntryType(fleetstore.EntryTypeUnregistered).
			SetReceivedMicros(0).
			SetConcessionMicros(0).
			SetUnregistered(true)
	}
	if err := create.Exec(ctx); err != nil && !ent.IsConstraintError(err) {
		return err
	}
	return nil
}

func (s *EntBalanceSourceStore) applyAdminBalance(
	ctx context.Context,
	siteID int64,
	rc fleetproto.RedeemActivationSnapshot,
	occurred, nowUnix int64,
) error {
	eventKey := fleetstore.RedeemEventKey(siteID, rc.ID)
	exists, err := s.db.BalanceSourceLedger.Query().
		Where(balancesourceledger.EventKeyEQ(eventKey)).
		Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	alreadyLinked, err := s.db.BalanceSourceLedger.Query().
		Where(
			balancesourceledger.SiteIDEQ(siteID),
			balancesourceledger.RefTableEQ(fleetstore.RefTableRedeemCodes),
			balancesourceledger.RefIDEQ(rc.ID),
		).
		Exist(ctx)
	if err != nil {
		return err
	}
	if alreadyLinked {
		return nil
	}

	// Reconcile against an unlinked center-recorded admin_adjust or invite_bonus row.
	if rc.UsedBy != nil && *rc.UsedBy > 0 {
		matched, err := s.linkPendingLedgerRow(
			ctx,
			siteID,
			[]string{fleetstore.SourceKindAdminAdjust, fleetstore.SourceKindInviteBonus},
			"",
			*rc.UsedBy,
			rc.ValueMicros,
			occurred,
			rc.ID,
		)
		if err != nil {
			return err
		}
		if matched {
			return nil
		}
	}

	create := s.db.BalanceSourceLedger.Create().
		SetEventKey(eventKey).
		SetSiteID(siteID).
		SetSourceKind(fleetstore.SourceKindAdminAdjust).
		SetEntryType(fleetstore.EntryTypeUnregistered).
		SetRefTable(fleetstore.RefTableRedeemCodes).
		SetRefID(rc.ID).
		SetFaceValueMicros(rc.ValueMicros).
		SetReceivedMicros(0).
		SetConcessionMicros(0).
		SetUnregistered(true).
		SetNotes(strings.TrimSpace(rc.Notes)).
		SetOccurredAt(occurred).
		SetCreatedAt(nowUnix)
	if rc.UsedBy != nil && *rc.UsedBy > 0 {
		create.SetTargetUserID(*rc.UsedBy)
	}
	if err := create.Exec(ctx); err != nil && !ent.IsConstraintError(err) {
		return err
	}
	return nil
}

func (s *EntBalanceSourceStore) linkPendingLedgerRow(
	ctx context.Context,
	siteID int64,
	sourceKinds []string,
	refTable string,
	targetUserID, faceMicros, occurred, codeID int64,
) (bool, error) {
	q := s.db.BalanceSourceLedger.Query().Where(
		balancesourceledger.SiteIDEQ(siteID),
		balancesourceledger.SourceKindIn(sourceKinds...),
		balancesourceledger.RefIDIsNil(),
		balancesourceledger.TargetUserIDEQ(targetUserID),
		balancesourceledger.FaceValueMicrosEQ(faceMicros),
		balancesourceledger.OccurredAtGTE(occurred-matchAdjustWindowSec),
		balancesourceledger.OccurredAtLTE(occurred+matchAdjustWindowSec),
	)
	if refTable != "" {
		q = q.Where(balancesourceledger.RefTableEQ(refTable))
	}
	row, err := q.Order(ent.Asc(balancesourceledger.FieldOccurredAt), ent.Asc(balancesourceledger.FieldID)).First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	n, err := s.db.BalanceSourceLedger.Update().
		Where(
			balancesourceledger.IDEQ(row.ID),
			balancesourceledger.RefIDIsNil(),
		).
		SetRefID(codeID).
		Save(ctx)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *EntBalanceSourceStore) applyInvitationActivation(
	ctx context.Context,
	siteID int64,
	siteKey string,
	rc fleetproto.RedeemActivationSnapshot,
	occurred int64,
) (string, error) {
	if rc.UsedBy == nil || *rc.UsedBy <= 0 {
		return "", nil
	}
	iss, err := s.db.Issue.Query().
		Where(issue.SiteIDEQ(siteID), issue.CodeIDEQ(rc.ID), issue.KindEQ("invitation")).
		Order(ent.Desc(issue.FieldID)).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return "", nil
		}
		return "", err
	}
	if iss.BonusMicros <= 0 || iss.BonusStatus != fleetstore.BonusStatusInactive {
		return "", nil
	}
	opKey := siteKey
	if opKey == "" {
		opKey = "site-" + itoaSimple(siteID)
	}
	bonusOpID := fleetstore.InviteBonusOpID(opKey, rc.ID)
	n, err := s.db.Issue.Update().
		Where(
			issue.IDEQ(iss.ID),
			issue.BonusStatusEQ(fleetstore.BonusStatusInactive),
		).
		SetBonusStatus(fleetstore.BonusStatusPending).
		SetBonusUsedBy(*rc.UsedBy).
		SetBonusUsedAt(occurred).
		SetBonusOpID(bonusOpID).
		Save(ctx)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", nil
	}
	return iss.Op, nil
}

func (s *EntBalanceSourceStore) ApplyPromoUsages(
	ctx context.Context,
	siteID int64,
	items []fleetproto.PromoUsageSnapshot,
	nowUnix int64,
) error {
	if s == nil || s.db == nil || len(items) == 0 {
		return nil
	}
	for _, pu := range items {
		if pu.ID <= 0 || pu.UserID <= 0 || pu.UsedAt.IsZero() {
			continue
		}
		eventKey := fleetstore.PromoEventKey(siteID, pu.ID)
		exists, err := s.db.BalanceSourceLedger.Query().
			Where(balancesourceledger.EventKeyEQ(eventKey)).
			Exist(ctx)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		occurred := pu.UsedAt.UTC().Unix()
		if occurred <= 0 {
			occurred = nowUnix
		}
		if err := s.db.BalanceSourceLedger.Create().
			SetEventKey(eventKey).
			SetSiteID(siteID).
			SetSourceKind(fleetstore.SourceKindPromoUsage).
			SetEntryType(fleetstore.EntryTypePromo).
			SetRefTable(fleetstore.RefTablePromoCodeUsages).
			SetRefID(pu.ID).
			SetTargetUserID(pu.UserID).
			SetFaceValueMicros(pu.BonusAmountMicros).
			SetReceivedMicros(0).
			SetConcessionMicros(pu.BonusAmountMicros).
			SetUnregistered(false).
			SetOccurredAt(occurred).
			SetCreatedAt(nowUnix).
			Exec(ctx); err != nil && !ent.IsConstraintError(err) {
			return err
		}
	}
	return nil
}

func itoaSimple(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
