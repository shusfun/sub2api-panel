package userproxy

import (
	"encoding/json"
	"net/http"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
)

type wireRedeem struct {
	ID           FlexID            `json:"id"`
	Code         string            `json:"code"`
	Type         string            `json:"type"`
	Value        float64           `json:"value"`
	Status       string            `json:"status"`
	UsedAt       *string           `json:"used_at"`
	CreatedAt    string            `json:"created_at"`
	ExpiresAt    *string           `json:"expires_at"`
	GroupID      FlexID            `json:"group_id"`
	ValidityDays int               `json:"validity_days"`
	Notes        string            `json:"notes"`
	Group        *wireGroupSummary `json:"group"`
}

func mapRedeem(w wireRedeem) (RedeemCodeView, error) {
	var valMicros, qty *int64
	if sitecall.IsNonMonetaryRedeemType(w.Type) {
		q, err := sitecall.FloatToInt64Quantity(w.Value)
		if err != nil {
			return RedeemCodeView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
		qty = &q
	} else {
		m, err := moneyToMicros(w.Value)
		if err != nil {
			return RedeemCodeView{}, err
		}
		valMicros = &m
	}
	return RedeemCodeView{
		ID:           w.ID.String(),
		CodeMasked:   maskRedeemCode(w.Code),
		Type:         w.Type,
		ValueMicros:  valMicros,
		Quantity:     qty,
		Status:       w.Status,
		UsedAt:       w.UsedAt,
		CreatedAt:    w.CreatedAt,
		ExpiresAt:    w.ExpiresAt,
		GroupID:      flexIDPtr(w.GroupID),
		ValidityDays: w.ValidityDays,
		Notes:        w.Notes,
		Group:        mapGroupSummary(w.Group),
	}, nil
}

func projectRedeem(raw json.RawMessage) (any, error) {
	w, err := decodeOfficial[wireRedeem](raw)
	if err != nil {
		return nil, err
	}
	return mapRedeem(w)
}

func projectRedeemHistory(raw json.RawMessage) (any, error) {
	rows, err := decodeOfficial[[]wireRedeem](raw)
	if err != nil {
		return nil, err
	}
	items := make([]RedeemCodeView, 0, len(rows))
	for _, r := range rows {
		mapped, mErr := mapRedeem(r)
		if mErr != nil {
			return nil, mErr
		}
		items = append(items, mapped)
	}
	return RedeemHistoryView{Items: items}, nil
}
