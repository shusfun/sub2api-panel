package sitecall

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"sub2api-panel/internal/fleetproto"
)

const maxUserBalanceMicros int64 = 1_000_000 * fleetproto.MicroScale

// microsToDecimalNumber formats an int64 micro-unit value as an exact decimal
// json.Number without using floating-point arithmetic.
func microsToDecimalNumber(v int64) json.Number {
	neg := v < 0
	abs := uint64(v)
	if neg {
		abs = uint64(^v) + 1
	}
	scale := uint64(fleetproto.MicroScale)
	whole := abs / scale
	frac := abs % scale
	sign := ""
	if neg {
		sign = "-"
	}
	if frac == 0 {
		return json.Number(fmt.Sprintf("%s%d", sign, whole))
	}
	fracStr := strings.TrimRight(fmt.Sprintf("%06d", frac), "0")
	return json.Number(fmt.Sprintf("%s%d.%s", sign, whole, fracStr))
}

func decodeStrictInt64Micros(raw json.RawMessage) (int64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, newErr(ErrCodeInvalidBody)
	}
	// Reject quoted strings, floats, scientific notation, booleans, arrays, objects.
	s := string(trimmed)
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, newErr(ErrCodeInvalidBody)
	}
	return v, nil
}

func transformUsersCreateBody(body []byte) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, newErr(ErrCodeInvalidBody)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	rawMicros, hasMicros := obj["balance_micros"]
	if !hasMicros || bytes.Equal(bytes.TrimSpace(rawMicros), []byte("null")) {
		delete(obj, "balance_micros")
		return json.Marshal(obj)
	}
	micros, err := decodeStrictInt64Micros(rawMicros)
	if err != nil || micros < 0 || micros > maxUserBalanceMicros {
		return nil, newErr(ErrCodeInvalidBody)
	}
	decRaw, err := json.Marshal(microsToDecimalNumber(micros))
	if err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	delete(obj, "balance_micros")
	obj["balance"] = decRaw
	return json.Marshal(obj)
}

func transformUsersBalanceAdjustBody(body []byte) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, newErr(ErrCodeInvalidBody)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	rawOp, hasOp := obj["operation"]
	if !hasOp {
		return nil, newErr(ErrCodeInvalidBody)
	}
	var op string
	if err := json.Unmarshal(rawOp, &op); err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	if op != "add" && op != "subtract" && op != "set" {
		return nil, newErr(ErrCodeInvalidBody)
	}
	rawMicros, hasMicros := obj["balance_micros"]
	if !hasMicros {
		return nil, newErr(ErrCodeInvalidBody)
	}
	micros, err := decodeStrictInt64Micros(rawMicros)
	if err != nil || micros < 0 || micros > maxUserBalanceMicros {
		return nil, newErr(ErrCodeInvalidBody)
	}
	if op != "set" && micros == 0 {
		return nil, newErr(ErrCodeInvalidBody)
	}
	decRaw, err := json.Marshal(microsToDecimalNumber(micros))
	if err != nil {
		return nil, newErr(ErrCodeInvalidBody)
	}
	delete(obj, "balance_micros")
	obj["balance"] = decRaw
	return json.Marshal(obj)
}
