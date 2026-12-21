package testkit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/balancesourceledger"
	"sub2api-panel/ent/issue"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/center/fleetstore"
)

type previewIssueSeedSpec struct {
	op                 string
	siteKey            string
	kind               string
	codeID             int64
	faceValueMicros    int64
	batchType          string
	unitReceivedMicros int64
	bonusMicros        int64
	bonusStatus        string
	bonusUsedBy        int64
	bonusError         string
	agoSec             int64
}

type previewBalanceLedgerSpec struct {
	eventKey        string
	siteKey         string
	sourceKind      string
	entryType       string
	refTable        string
	refID           int64
	opID            string
	targetUserID    int64
	faceValueMicros int64
	receivedMicros  int64
	concessionMicro int64
	unregistered    bool
	notes           string
	agoSec          int64
}

func previewFleetIssueSpecs() []previewIssueSeedSpec {
	return []previewIssueSeedSpec{
		// Balance code batches: shop_sale / discount / gift / compensation
		{op: "00000000-0000-4000-8000-000000000001", siteKey: previewSingleSiteKey, kind: "balance", codeID: 901, faceValueMicros: 50_000_000, batchType: fleetstore.BatchTypeShopSale, unitReceivedMicros: 45_000_000, agoSec: 86400 * 3},
		{op: "00000000-0000-4000-8000-000000000002", siteKey: previewSingleSiteKey, kind: "balance", codeID: 902, faceValueMicros: 50_000_000, batchType: fleetstore.BatchTypeShopSale, unitReceivedMicros: 45_000_000, agoSec: 86400 * 2},
		{op: "00000000-0000-4000-8000-000000000003", siteKey: previewSingleSiteKey, kind: "balance", codeID: 903, faceValueMicros: 100_000_000, batchType: fleetstore.BatchTypeDiscount, unitReceivedMicros: 80_000_000, agoSec: 86400 * 2},
		{op: "00000000-0000-4000-8000-000000000004", siteKey: previewSingleSiteKey, kind: "balance", codeID: 904, faceValueMicros: 20_000_000, batchType: fleetstore.BatchTypeGift, unitReceivedMicros: 0, agoSec: 86400},
		{op: "00000000-0000-4000-8000-000000000005", siteKey: previewSingleSiteKey, kind: "balance", codeID: 905, faceValueMicros: 10_000_000, batchType: fleetstore.BatchTypeCompensation, unitReceivedMicros: 0, agoSec: 3600 * 12},
		// Invitation codes with bonus balance in all 4 statuses
		{op: "00000000-0000-4000-8000-000000000006", siteKey: previewSingleSiteKey, kind: "invitation", codeID: 911, bonusMicros: 5_000_000, bonusStatus: fleetstore.BonusStatusInactive, agoSec: 86400 * 2},
		{op: "00000000-0000-4000-8000-000000000007", siteKey: previewSingleSiteKey, kind: "invitation", codeID: 912, bonusMicros: 5_000_000, bonusStatus: fleetstore.BonusStatusPending, bonusUsedBy: 2, agoSec: 3600 * 6},
		{op: "00000000-0000-4000-8000-000000000008", siteKey: previewSingleSiteKey, kind: "invitation", codeID: 913, bonusMicros: 8_000_000, bonusStatus: fleetstore.BonusStatusCredited, bonusUsedBy: 2, agoSec: 86400},
		{op: "00000000-0000-4000-8000-000000000009", siteKey: previewSingleSiteKey, kind: "invitation", codeID: 914, bonusMicros: 6_000_000, bonusStatus: fleetstore.BonusStatusFailed, bonusUsedBy: 2, bonusError: "gate_offline", agoSec: 3600 * 3},
	}
}

func previewFleetBalanceLedgerSpecs() []previewBalanceLedgerSpec {
	return []previewBalanceLedgerSpec{
		// Activated balance codes (matching issues above)
		{eventKey: "pv:redeem:901", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindRedeemCode, entryType: fleetstore.BatchTypeShopSale, refTable: fleetstore.RefTableRedeemCodes, refID: 901, opID: "00000000-0000-4000-8000-000000000001", targetUserID: 2, faceValueMicros: 50_000_000, receivedMicros: 45_000_000, concessionMicro: 5_000_000, notes: "小铺售卖批次激活", agoSec: 86400 * 2},
		{eventKey: "pv:redeem:903", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindRedeemCode, entryType: fleetstore.BatchTypeDiscount, refTable: fleetstore.RefTableRedeemCodes, refID: 903, opID: "00000000-0000-4000-8000-000000000003", targetUserID: 2, faceValueMicros: 100_000_000, receivedMicros: 80_000_000, concessionMicro: 20_000_000, notes: "折扣码激活", agoSec: 86400},
		{eventKey: "pv:redeem:904", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindRedeemCode, entryType: fleetstore.BatchTypeGift, refTable: fleetstore.RefTableRedeemCodes, refID: 904, opID: "00000000-0000-4000-8000-000000000004", targetUserID: 2, faceValueMicros: 20_000_000, receivedMicros: 0, concessionMicro: 20_000_000, notes: "活动赠送码激活", agoSec: 3600 * 20},
		{eventKey: "pv:redeem:905", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindRedeemCode, entryType: fleetstore.BatchTypeCompensation, refTable: fleetstore.RefTableRedeemCodes, refID: 905, opID: "00000000-0000-4000-8000-000000000005", targetUserID: 2, faceValueMicros: 10_000_000, receivedMicros: 0, concessionMicro: 10_000_000, notes: "故障补偿码激活", agoSec: 3600 * 10},
		// Admin balance adjustments: all 5 sources
		{eventKey: "pv:adj:offline_pay", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindAdminAdjust, entryType: fleetstore.AdjustSourceOfflinePayment, refTable: fleetstore.RefTableAdminAdjust, opID: "pv_adj_pay", targetUserID: 2, faceValueMicros: 40_000_000, receivedMicros: 38_000_000, concessionMicro: 2_000_000, notes: "线下收款充值", agoSec: 86400 * 2},
		{eventKey: "pv:adj:gift", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindAdminAdjust, entryType: fleetstore.AdjustSourceGift, refTable: fleetstore.RefTableAdminAdjust, opID: "pv_adj_gift", targetUserID: 2, faceValueMicros: 5_000_000, receivedMicros: 0, concessionMicro: 5_000_000, notes: "老客赠送", agoSec: 3600 * 18},
		{eventKey: "pv:adj:comp", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindAdminAdjust, entryType: fleetstore.AdjustSourceCompensation, refTable: fleetstore.RefTableAdminAdjust, opID: "pv_adj_comp", targetUserID: 2, faceValueMicros: 3_000_000, receivedMicros: 0, concessionMicro: 3_000_000, notes: "延迟补偿", agoSec: 3600 * 16},
		{eventKey: "pv:adj:refund", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindAdminAdjust, entryType: fleetstore.AdjustSourceOfflineRefund, refTable: fleetstore.RefTableAdminAdjust, opID: "pv_adj_refund", targetUserID: 2, faceValueMicros: -10_000_000, receivedMicros: -10_000_000, concessionMicro: 0, notes: "线下退款冲减收入", agoSec: 3600 * 14},
		{eventKey: "pv:adj:clawback", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindAdminAdjust, entryType: fleetstore.AdjustSourceCorrectionClawback, refTable: fleetstore.RefTableAdminAdjust, opID: "pv_adj_clawback", targetUserID: 2, faceValueMicros: -2_000_000, receivedMicros: 0, concessionMicro: -2_000_000, notes: "重复赠送纠错扣回", agoSec: 3600 * 12},
		// Promo code bonus concession
		{eventKey: "pv:promo:1", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindPromoUsage, entryType: fleetstore.EntryTypePromo, refTable: fleetstore.RefTablePromoCodeUsages, refID: 1, targetUserID: 2, faceValueMicros: 4_000_000, receivedMicros: 0, concessionMicro: 4_000_000, notes: "注册优惠码赠送", agoSec: 3600 * 8},
		// Invite bonus credited concession
		{eventKey: "invite-bonus:site-caowo:913", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindInviteBonus, entryType: fleetstore.EntryTypeInvite, refTable: fleetstore.RefTableRedeemCodes, opID: "invite-bonus:site-caowo:913", targetUserID: 2, faceValueMicros: 8_000_000, receivedMicros: 0, concessionMicro: 8_000_000, notes: "邀请码附带余额", agoSec: 3600 * 5},
		// Unregistered source (generated directly in official admin without center record)
		{eventKey: "pv:unreg:999", siteKey: previewSingleSiteKey, sourceKind: fleetstore.SourceKindRedeemCode, entryType: fleetstore.EntryTypeUnregistered, refTable: fleetstore.RefTableRedeemCodes, refID: 999, targetUserID: 2, faceValueMicros: 15_000_000, receivedMicros: 0, concessionMicro: 0, unregistered: true, notes: "官方后台直生码", agoSec: 3600 * 4},
	}
}

func seedPreviewBalanceSources(ctx context.Context, db *ent.Client, siteIDByKey map[string]int64, now time.Time) error {
	if db == nil {
		return nil
	}
	nowUnix := now.UTC().Unix()
	var actorID int64 = 1
	if op, err := db.Operator.Query().Where(operator.EmailEQ("admin@example.test")).Only(ctx); err == nil {
		actorID = int64(op.ID)
	}
	resolveSiteID := func(key string) int64 {
		if id, ok := siteIDByKey[key]; ok && id > 0 {
			return id
		}
		if s, err := db.Site.Query().Where(site.SiteKeyEQ(key)).Only(ctx); err == nil {
			return int64(s.ID)
		}
		return 0
	}

	for _, spec := range previewFleetIssueSpecs() {
		sid := resolveSiteID(spec.siteKey)
		if sid <= 0 {
			continue
		}
		exists, err := db.Issue.Query().Where(issue.OpEQ(spec.op)).Exist(ctx)
		if err != nil {
			return fmt.Errorf("check preview issue %s: %w", spec.op, err)
		}
		if exists {
			continue
		}
		created := nowUnix - spec.agoSec
		b := db.Issue.Create().
			SetOp(spec.op).
			SetActor(actorID).
			SetSiteID(sid).
			SetKind(spec.kind).
			SetAmount(spec.faceValueMicros / 10_000).
			SetFaceValueMicros(spec.faceValueMicros).
			SetBatchType(spec.batchType).
			SetUnitReceivedMicros(spec.unitReceivedMicros).
			SetBonusMicros(spec.bonusMicros).
			SetBonusStatus(spec.bonusStatus).
			SetBonusError(spec.bonusError).
			SetGrantEpoch(0).
			SetState("issued").
			SetCodeID(spec.codeID).
			SetCreated(created).
			SetTrace("preview-" + spec.op).
			SetRefunded(false)
		if spec.bonusUsedBy > 0 {
			b.SetBonusUsedBy(spec.bonusUsedBy).
				SetBonusUsedAt(created + 60).
				SetBonusOpID(fleetstore.InviteBonusOpID(spec.siteKey, spec.codeID))
		}
		if spec.bonusStatus == fleetstore.BonusStatusCredited {
			b.SetBonusCreditedAt(created + 120)
		}
		if err := b.Exec(ctx); err != nil {
			return fmt.Errorf("seed preview issue %s: %w", spec.op, err)
		}
	}

	for _, spec := range previewFleetBalanceLedgerSpecs() {
		sid := resolveSiteID(spec.siteKey)
		if sid <= 0 {
			continue
		}
		exists, err := db.BalanceSourceLedger.Query().Where(balancesourceledger.EventKeyEQ(spec.eventKey)).Exist(ctx)
		if err != nil {
			return fmt.Errorf("check preview balance source %s: %w", spec.eventKey, err)
		}
		if exists {
			continue
		}
		occurred := nowUnix - spec.agoSec
		b := db.BalanceSourceLedger.Create().
			SetEventKey(spec.eventKey).
			SetSiteID(sid).
			SetSourceKind(spec.sourceKind).
			SetEntryType(spec.entryType).
			SetRefTable(spec.refTable).
			SetOpID(spec.opID).
			SetFaceValueMicros(spec.faceValueMicros).
			SetReceivedMicros(spec.receivedMicros).
			SetConcessionMicros(spec.concessionMicro).
			SetUnregistered(spec.unregistered).
			SetNotes(spec.notes).
			SetOccurredAt(occurred).
			SetCreatedAt(occurred)
		if spec.refID > 0 {
			b.SetRefID(spec.refID)
		}
		if !spec.unregistered && actorID > 0 {
			b.SetActorID(actorID)
		}
		if spec.targetUserID > 0 {
			b.SetTargetUserID(spec.targetUserID)
		}
		if err := b.Exec(ctx); err != nil {
			return fmt.Errorf("seed preview balance source %s: %w", spec.eventKey, err)
		}
	}
	return nil
}

func previewMockRedeemCodesPage() map[string]any {
	items := []any{
		map[string]any{
			"id": 51, "code": fixtureLeak + "-9988", "type": "balance", "value": 20.0, "status": "used",
			"used_by": 2, "used_at": "2026-11-21T09:00:00Z", "created_at": "2026-11-20T09:00:00Z",
			"user": map[string]any{"id": 2, "email": "user@example.test", "password_hash": fixtureLeak},
		},
		map[string]any{
			"id": 901, "code": fixtureLeak + "-0901", "type": "balance", "value": 50.0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T09:30:00Z", "created_at": "2026-11-20T09:00:00Z",
		},
		map[string]any{
			"id": 902, "code": fixtureLeak + "-0902", "type": "balance", "value": 50.0, "status": "unused",
			"created_at": "2026-11-20T10:00:00Z",
		},
		map[string]any{
			"id": 903, "code": fixtureLeak + "-0903", "type": "balance", "value": 100.0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T10:30:00Z", "created_at": "2026-11-20T10:00:00Z",
		},
		map[string]any{
			"id": 904, "code": fixtureLeak + "-0904", "type": "balance", "value": 20.0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T11:00:00Z", "created_at": "2026-11-20T10:30:00Z",
		},
		map[string]any{
			"id": 905, "code": fixtureLeak + "-0905", "type": "balance", "value": 10.0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T11:30:00Z", "created_at": "2026-11-20T11:00:00Z",
		},
		map[string]any{
			"id": 911, "code": fixtureLeak + "-0911", "type": "invitation", "value": 0, "status": "unused",
			"created_at": "2026-11-20T11:00:00Z",
		},
		map[string]any{
			"id": 912, "code": fixtureLeak + "-0912", "type": "invitation", "value": 0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T12:00:00Z", "created_at": "2026-11-20T11:30:00Z",
		},
		map[string]any{
			"id": 913, "code": fixtureLeak + "-0913", "type": "invitation", "value": 0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T12:30:00Z", "created_at": "2026-11-20T12:00:00Z",
		},
		map[string]any{
			"id": 914, "code": fixtureLeak + "-0914", "type": "invitation", "value": 0, "status": "used",
			"used_by": 2, "used_at": "2026-11-20T13:00:00Z", "created_at": "2026-11-20T12:30:00Z",
		},
		map[string]any{
			"id": 999, "code": fixtureLeak + "-0999", "type": "admin_balance", "value": 15.0, "status": "used",
			"used_by": 2, "used_at": "2026-11-21T10:00:00Z", "created_at": "2026-11-21T10:00:00Z", "notes": "官方后台直生码",
		},
	}
	return map[string]any{"items": items, "total": len(items), "pages": 1}
}

func servePreviewMockRedeemGenerate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Count int     `json:"count"`
		Type  string  `json:"type"`
		Value float64 `json:"value"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Count < 1 {
		in.Count = 1
	}
	items := make([]map[string]any, 0, in.Count)
	for i := 0; i < in.Count; i++ {
		items = append(items, map[string]any{
			"id":    1000 + i,
			"code":  fmt.Sprintf("MOCK-%s-%04d", strings.ToUpper(in.Type), 1000+i),
			"type":  in.Type,
			"value": in.Value,
		})
	}
	officialSuccess(w, items)
}
