package sitecall

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strings"

	"sub2api-panel/internal/fleetproto"
)

const maxGeneralMoneyMicros int64 = 1_000_000_000 * fleetproto.MicroScale

func convertMicrosField(obj map[string]json.RawMessage, srcKey, dstKey string, required, allowNull, allowZero bool, maxMicros int64) error {
	raw, exists := obj[srcKey]
	if !exists {
		if required {
			return newErr(ErrCodeInvalidBody)
		}
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		if !allowNull {
			return newErr(ErrCodeInvalidBody)
		}
		delete(obj, srcKey)
		obj[dstKey] = json.RawMessage("null")
		return nil
	}
	micros, err := decodeStrictInt64Micros(trimmed)
	if err != nil || micros < 0 || micros > maxMicros || (!allowZero && micros == 0) {
		return newErr(ErrCodeInvalidBody)
	}
	decRaw, err := json.Marshal(fleetproto.MicrosToDecimalNumber(micros))
	if err != nil {
		return newErr(ErrCodeInvalidBody)
	}
	delete(obj, srcKey)
	obj[dstKey] = decRaw
	return nil
}

func transformBodyMap(body []byte, fn func(obj map[string]json.RawMessage) error) ([]byte, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, newErr(ErrCodeInvalidBody)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil || obj == nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	if err := fn(obj); err != nil {
		return nil, err
	}
	return json.Marshal(obj)
}

func transformAPIKeyUpdateBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		return convertMicrosField(obj, "quota_micros", "quota", false, false, true, maxUserBalanceMicros)
	})
}

func transformAmountRequiredBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		return convertMicrosField(obj, "amount_micros", "amount", true, false, false, maxGeneralMoneyMicros)
	})
}

func transformPaymentConfigBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		for _, pair := range [][2]string{
			{"min_amount_micros", "min_amount"},
			{"max_amount_micros", "max_amount"},
			{"daily_limit_micros", "daily_limit"},
		} {
			if err := convertMicrosField(obj, pair[0], pair[1], false, false, true, maxGeneralMoneyMicros); err != nil {
				return err
			}
		}
		mode := ""
		if rawMode, exists := obj["recharge_bonus_mode"]; exists {
			if err := json.Unmarshal(rawMode, &mode); err != nil {
				return newErr(ErrCodeInvalidBody)
			}
			mode = strings.ToLower(strings.TrimSpace(mode))
			if mode != "" && mode != "bonus" && mode != "discount" {
				return newErr(ErrCodeInvalidBody)
			}
			if mode == "" {
				mode = "bonus"
			}
			encodedMode, err := json.Marshal(mode)
			if err != nil {
				return newErr(ErrCodeInvalidBody)
			}
			obj["recharge_bonus_mode"] = encodedMode
		}
		if rawTiers, exists := obj["recharge_bonus_tiers"]; exists {
			trimmed := bytes.TrimSpace(rawTiers)
			if bytes.Equal(trimmed, []byte("null")) {
				return newErr(ErrCodeInvalidBody)
			}
			var inTiers []map[string]json.RawMessage
			if err := json.Unmarshal(trimmed, &inTiers); err != nil || inTiers == nil || len(inTiers) > 20 {
				return newErr(ErrCodeInvalidBody)
			}
			type officialTier struct {
				MinAmountMicros int64       `json:"-"`
				MinAmount       json.Number `json:"min_amount"`
				BonusPercent    float64     `json:"bonus_percent"`
			}
			seen := make(map[int64]struct{}, len(inTiers))
			out := make([]officialTier, 0, len(inTiers))
			for _, item := range inTiers {
				if item == nil || len(item) != 2 {
					return newErr(ErrCodeInvalidBody)
				}
				rawMin, hasMin := item["min_amount_micros"]
				rawPct, hasPct := item["bonus_percent"]
				if !hasMin || !hasPct {
					return newErr(ErrCodeInvalidBody)
				}
				minMicros, err := decodeStrictInt64Micros(bytes.TrimSpace(rawMin))
				if err != nil || minMicros < 0 || minMicros > maxGeneralMoneyMicros {
					return newErr(ErrCodeInvalidBody)
				}
				if _, dup := seen[minMicros]; dup {
					return newErr(ErrCodeInvalidBody)
				}
				seen[minMicros] = struct{}{}
				var pct float64
				if err := json.Unmarshal(bytes.TrimSpace(rawPct), &pct); err != nil || math.IsNaN(pct) || math.IsInf(pct, 0) || pct < 0 || pct > 1000 {
					return newErr(ErrCodeInvalidBody)
				}
				if math.Trunc(pct) != pct {
					return newErr(ErrCodeInvalidBody)
				}
				if mode == "discount" && pct >= 100 {
					return newErr(ErrCodeInvalidBody)
				}
				out = append(out, officialTier{
					MinAmountMicros: minMicros,
					MinAmount:       fleetproto.MicrosToDecimalNumber(minMicros),
					BonusPercent:    pct,
				})
			}
			sort.SliceStable(out, func(i, j int) bool {
				return out[i].MinAmountMicros < out[j].MinAmountMicros
			})
			encoded, err := json.Marshal(out)
			if err != nil {
				return newErr(ErrCodeInvalidBody)
			}
			obj["recharge_bonus_tiers"] = encoded
		}
		return nil
	})
}

func transformPaymentPlanCreateBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		if err := convertMicrosField(obj, "price_micros", "price", true, false, true, maxGeneralMoneyMicros); err != nil {
			return err
		}
		return convertMicrosField(obj, "original_price_micros", "original_price", false, true, true, maxGeneralMoneyMicros)
	})
}

func transformPaymentPlanUpdateBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		if err := convertMicrosField(obj, "price_micros", "price", false, false, true, maxGeneralMoneyMicros); err != nil {
			return err
		}
		return convertMicrosField(obj, "original_price_micros", "original_price", false, true, true, maxGeneralMoneyMicros)
	})
}

func transformRedeemWriteBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		var kind string
		if rawType, ok := obj["type"]; !ok || json.Unmarshal(rawType, &kind) != nil {
			return newErr(ErrCodeInvalidBody)
		}
		if kind == "balance" {
			if _, hasQty := obj["quantity"]; hasQty {
				return newErr(ErrCodeInvalidBody)
			}
			return convertMicrosField(obj, "value_micros", "value", true, false, false, maxUserBalanceMicros)
		}
		if _, hasMicros := obj["value_micros"]; hasMicros {
			return newErr(ErrCodeInvalidBody)
		}
		rawQty, hasQty := obj["quantity"]
		if !hasQty || bytes.Equal(bytes.TrimSpace(rawQty), []byte("null")) {
			if kind == "invitation" {
				delete(obj, "quantity")
				obj["value"] = json.RawMessage("0")
				return nil
			}
			return newErr(ErrCodeInvalidBody)
		}
		q, err := decodeStrictInt64Micros(rawQty)
		if err != nil || q < 0 || q > 1_000_000 {
			return newErr(ErrCodeInvalidBody)
		}
		delete(obj, "quantity")
		obj["value"] = bytes.TrimSpace(rawQty)
		return nil
	})
}

func transformPromoCreateBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		return convertMicrosField(obj, "bonus_amount_micros", "bonus_amount", true, false, false, maxUserBalanceMicros)
	})
}

func transformPromoUpdateBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		return convertMicrosField(obj, "bonus_amount_micros", "bonus_amount", false, false, true, maxUserBalanceMicros)
	})
}

func transformAccountWriteBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		rawExtra, hasExtra := obj["extra"]
		if !hasExtra || bytes.Equal(bytes.TrimSpace(rawExtra), []byte("null")) {
			return nil
		}
		var extra map[string]json.RawMessage
		if err := json.Unmarshal(rawExtra, &extra); err != nil || extra == nil {
			return newErr(ErrCodeInvalidBody)
		}
		for _, pair := range [][2]string{
			{"window_cost_limit_micros", "window_cost_limit"},
			{"window_cost_sticky_reserve_micros", "window_cost_sticky_reserve"},
			{"daily_quota_micros", "daily_quota"},
			{"total_quota_micros", "total_quota"},
		} {
			if err := convertMicrosField(extra, pair[0], pair[1], false, true, true, maxGeneralMoneyMicros); err != nil {
				return err
			}
		}
		encoded, err := json.Marshal(extra)
		if err != nil {
			return newErr(ErrCodeInvalidBody)
		}
		obj["extra"] = encoded
		return nil
	})
}

func transformGroupWriteBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		for _, pair := range [][2]string{
			{"daily_limit_micros", "daily_limit_usd"},
			{"weekly_limit_micros", "weekly_limit_usd"},
			{"monthly_limit_micros", "monthly_limit_usd"},
		} {
			if err := convertMicrosField(obj, pair[0], pair[1], false, true, true, maxGeneralMoneyMicros); err != nil {
				return err
			}
		}
		return nil
	})
}

func transformPlatformQuotasBody(body []byte) ([]byte, error) {
	return transformBodyMap(body, func(obj map[string]json.RawMessage) error {
		rawQuotas, hasQuotas := obj["quotas"]
		if !hasQuotas {
			return newErr(ErrCodeInvalidBody)
		}
		var list []map[string]json.RawMessage
		if err := json.Unmarshal(rawQuotas, &list); err != nil || list == nil {
			return newErr(ErrCodeInvalidBody)
		}
		for _, q := range list {
			if q == nil {
				return newErr(ErrCodeInvalidBody)
			}
			for _, pair := range [][2]string{
				{"daily_limit_micros", "daily_limit_usd"},
				{"weekly_limit_micros", "weekly_limit_usd"},
				{"monthly_limit_micros", "monthly_limit_usd"},
			} {
				if err := convertMicrosField(q, pair[0], pair[1], false, true, true, maxGeneralMoneyMicros); err != nil {
					return err
				}
			}
		}
		encoded, err := json.Marshal(list)
		if err != nil {
			return newErr(ErrCodeInvalidBody)
		}
		obj["quotas"] = encoded
		return nil
	})
}
