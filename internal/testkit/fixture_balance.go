package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"sub2api-panel/internal/fleetproto"
)

const (
	defaultFixtureUserBalanceMicros int64 = 12_500_000
	maxFixtureUserBalanceMicros     int64 = 1_000_000 * fleetproto.MicroScale
)

func parseExactDecimalMicros(raw json.Number) (int64, bool) {
	s := strings.TrimSpace(raw.String())
	if s == "" {
		return 0, false
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
	} else if s[0] == '+' {
		s = s[1:]
	}
	if s == "" || strings.ContainsAny(s, "eE") {
		return 0, false
	}
	wholeStr, fracStr, hasDot := strings.Cut(s, ".")
	if wholeStr == "" && (!hasDot || fracStr == "") {
		return 0, false
	}
	if len(fracStr) > 6 {
		return 0, false
	}
	for i := 0; i < len(wholeStr); i++ {
		if wholeStr[i] < '0' || wholeStr[i] > '9' {
			return 0, false
		}
	}
	for i := 0; i < len(fracStr); i++ {
		if fracStr[i] < '0' || fracStr[i] > '9' {
			return 0, false
		}
	}
	var whole int64
	if wholeStr != "" {
		parsed, err := strconv.ParseInt(wholeStr, 10, 64)
		if err != nil || parsed > maxFixtureUserBalanceMicros/fleetproto.MicroScale {
			return 0, false
		}
		whole = parsed
	}
	var frac int64
	if fracStr != "" {
		padded := fracStr + strings.Repeat("0", 6-len(fracStr))
		parsed, err := strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, false
		}
		frac = parsed
	}
	total := whole*fleetproto.MicroScale + frac
	if total > maxFixtureUserBalanceMicros {
		return 0, false
	}
	if neg {
		total = -total
	}
	return total, true
}

func formatMicrosDecimal(v int64) json.Number {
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

func (f *fixture) userBalanceMicros(id int64) int64 {
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if f.previewUserBalances != nil {
		if v, ok := f.previewUserBalances[id]; ok {
			return v
		}
	}
	return defaultFixtureUserBalanceMicros
}

func (f *fixture) userBalanceDecimal(id int64) json.Number {
	return formatMicrosDecimal(f.userBalanceMicros(id))
}

func (f *fixture) applyUserBalanceAdjustment(id int64, op string, amountMicros int64) (int64, string) {
	if amountMicros < 0 || amountMicros > maxFixtureUserBalanceMicros {
		return 0, "INVALID_REQUEST"
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if f.previewUserBalances == nil {
		f.previewUserBalances = map[int64]int64{}
	}
	cur, ok := f.previewUserBalances[id]
	if !ok {
		cur = defaultFixtureUserBalanceMicros
	}
	var next int64
	switch op {
	case "add":
		if amountMicros == 0 || cur > maxFixtureUserBalanceMicros-amountMicros {
			return 0, "INVALID_REQUEST"
		}
		next = cur + amountMicros
	case "subtract":
		if amountMicros == 0 {
			return 0, "INVALID_REQUEST"
		}
		if cur < amountMicros {
			return 0, "INSUFFICIENT_BALANCE"
		}
		next = cur - amountMicros
	case "set":
		next = amountMicros
	default:
		return 0, "INVALID_REQUEST"
	}
	f.previewUserBalances[id] = next
	return next, ""
}

func (f *fixture) serveFixtureUserBalance(w http.ResponseWriter, r *http.Request, path string) {
	rawID := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/users/"), "/balance")
	userID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || userID <= 0 {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid user id")
		return
	}
	var in struct {
		Operation     string      `json:"operation"`
		Balance       json.Number `json:"balance"`
		BalanceMicros *int64      `json:"balance_micros"`
		Notes         string      `json:"notes"`
	}
	dec := json.NewDecoder(r.Body)
	dec.UseNumber()
	if dec.Decode(&in) != nil {
		officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid json")
		return
	}
	var amountMicros int64
	if in.BalanceMicros != nil {
		amountMicros = *in.BalanceMicros
	} else {
		parsed, ok := parseExactDecimalMicros(in.Balance)
		if !ok {
			officialFail(w, http.StatusBadRequest, "INVALID_REQUEST", "invalid balance")
			return
		}
		amountMicros = parsed
	}
	next, reason := f.applyUserBalanceAdjustment(userID, in.Operation, amountMicros)
	if reason != "" {
		officialFail(w, http.StatusBadRequest, reason, "balance adjustment rejected")
		return
	}
	officialSuccess(w, map[string]any{
		"id": userID, "role": "user", "email": "user@example.test",
		"balance": formatMicrosDecimal(next), "status": "active", "concurrency": 5, "secret": fixtureLeak,
	})
}
