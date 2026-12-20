package fleetstore

import (
	"context"
	"fmt"
	"strings"

	"sub2api-panel/ent"
	"sub2api-panel/ent/keypurpose"
	"sub2api-panel/ent/supplier"
)

func (s *EntStore) UpsertKeyPurpose(ctx context.Context, item KeyPurposeRecord, nowUnix int64) (UpsertResult, error) {
	if err := requireSiteID(item.SiteID); err != nil {
		return UpsertResult{}, err
	}
	if err := requirePositiveID("key_id", item.KeyID); err != nil {
		return UpsertResult{}, err
	}
	purpose, err := NormalizePurpose(item.Purpose)
	if err != nil {
		return UpsertResult{}, err
	}
	item.Purpose = purpose
	item.DownstreamName = strings.TrimSpace(item.DownstreamName)
	now := normalizeNow(nowUnix)

	cur, err := s.db.KeyPurpose.Query().
		Where(keypurpose.SiteIDEQ(item.SiteID), keypurpose.KeyIDEQ(item.KeyID)).
		Only(ctx)
	if err != nil {
		if !ent.IsNotFound(err) {
			return UpsertResult{}, err
		}
		if _, err := s.db.KeyPurpose.Create().
			SetSiteID(item.SiteID).
			SetKeyID(item.KeyID).
			SetPurpose(keypurpose.Purpose(item.Purpose)).
			SetDownstreamName(item.DownstreamName).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			return UpsertResult{}, err
		}
		return UpsertResult{Inserted: 1}, nil
	}
	curRec := KeyPurposeRecord{
		SiteID:         cur.SiteID,
		KeyID:          cur.KeyID,
		Purpose:        string(cur.Purpose),
		DownstreamName: cur.DownstreamName,
	}
	if keyPurposeEqual(curRec, item) {
		return UpsertResult{Unchanged: 1}, nil
	}
	if _, err := s.db.KeyPurpose.UpdateOneID(cur.ID).
		SetPurpose(keypurpose.Purpose(item.Purpose)).
		SetDownstreamName(item.DownstreamName).
		SetUpdatedAt(now).
		Save(ctx); err != nil {
		return UpsertResult{}, err
	}
	return UpsertResult{Updated: 1}, nil
}

func (s *EntStore) ListKeyPurposes(ctx context.Context, siteIDs []int64) (map[KeyRef]string, error) {
	out := make(map[KeyRef]string)
	if siteIDs != nil && len(siteIDs) == 0 {
		return out, nil
	}
	q := s.db.KeyPurpose.Query()
	if siteIDs != nil {
		q = q.Where(keypurpose.SiteIDIn(uniqueInt64s(siteIDs)...))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[KeyRef{SiteID: r.SiteID, KeyID: r.KeyID}] = string(r.Purpose)
	}
	return out, nil
}

func (s *EntStore) UpsertSupplier(ctx context.Context, item SupplierRecord, nowUnix int64) (UpsertResult, error) {
	host, err := NormalizeHost(item.Host)
	if err != nil {
		return UpsertResult{}, err
	}
	kind, err := NormalizeSupplierKind(item.Kind)
	if err != nil {
		return UpsertResult{}, err
	}
	if item.BillingDay != nil && (*item.BillingDay < 1 || *item.BillingDay > 31) {
		return UpsertResult{}, fmt.Errorf("%w: billing_day must be between 1 and 31", ErrInvalidInput)
	}
	item.Host = host
	item.Kind = kind
	item.DisplayName = strings.TrimSpace(item.DisplayName)
	now := normalizeNow(nowUnix)

	cur, err := s.db.Supplier.Query().Where(supplier.HostEQ(host)).Only(ctx)
	if err != nil {
		if !ent.IsNotFound(err) {
			return UpsertResult{}, err
		}
		cr := s.db.Supplier.Create().
			SetHost(host).
			SetDisplayName(item.DisplayName).
			SetKind(supplier.Kind(kind)).
			SetNote(item.Note).
			SetUpdatedAt(now)
		if item.MonthlyFeeMicros != nil {
			cr.SetMonthlyFeeMicros(*item.MonthlyFeeMicros)
		}
		if item.BillingDay != nil {
			cr.SetBillingDay(*item.BillingDay)
		}
		if _, err := cr.Save(ctx); err != nil {
			return UpsertResult{}, err
		}
		return UpsertResult{Inserted: 1}, nil
	}
	if supplierEqual(*toSupplierRecord(cur), item) {
		return UpsertResult{Unchanged: 1}, nil
	}
	upd := s.db.Supplier.UpdateOneID(cur.ID).
		SetDisplayName(item.DisplayName).
		SetKind(supplier.Kind(kind)).
		SetNote(item.Note).
		SetUpdatedAt(now)
	if item.MonthlyFeeMicros != nil {
		upd.SetMonthlyFeeMicros(*item.MonthlyFeeMicros)
	} else {
		upd.ClearMonthlyFeeMicros()
	}
	if item.BillingDay != nil {
		upd.SetBillingDay(*item.BillingDay)
	} else {
		upd.ClearBillingDay()
	}
	if _, err := upd.Save(ctx); err != nil {
		return UpsertResult{}, err
	}
	return UpsertResult{Updated: 1}, nil
}

func (s *EntStore) GetSupplier(ctx context.Context, host string) (*SupplierRecord, error) {
	normalized, err := NormalizeHost(host)
	if err != nil {
		return nil, err
	}
	row, err := s.db.Supplier.Query().Where(supplier.HostEQ(normalized)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toSupplierRecord(row), nil
}
