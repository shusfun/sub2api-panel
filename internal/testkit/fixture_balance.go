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

func siteUserBalanceKey(siteKey string, id int64) string {
	return siteKey + ":" + strconv.FormatInt(id, 10)
}

func (f *fixture) userBalanceMicros(id int64) int64 {
	return f.userBalanceMicrosForSite("", id)
}

func (f *fixture) userBalanceMicrosForSite(siteKey string, id int64) int64 {
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	if siteKey != "" {
		if f.previewUserBalancesBySite != nil {
			if v, ok := f.previewUserBalancesBySite[siteUserBalanceKey(siteKey, id)]; ok {
				return v
			}
		}
		if spec, ok := lookupPreviewFleetUser(siteKey, id); ok {
			return spec.balanceMicros
		}
	}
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

func (f *fixture) userBalanceDecimalForSite(siteKey string, id int64) json.Number {
	return formatMicrosDecimal(f.userBalanceMicrosForSite(siteKey, id))
}

func (f *fixture) applyUserBalanceAdjustment(id int64, op string, amountMicros int64) (int64, string) {
	return f.applyUserBalanceAdjustmentForSite("", id, op, amountMicros)
}

func (f *fixture) applyUserBalanceAdjustmentForSite(siteKey string, id int64, op string, amountMicros int64) (int64, string) {
	if amountMicros < 0 || amountMicros > maxFixtureUserBalanceMicros {
		return 0, "INVALID_REQUEST"
	}
	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	var cur int64
	if siteKey != "" {
		if f.previewUserBalancesBySite == nil {
			f.previewUserBalancesBySite = map[string]int64{}
		}
		key := siteUserBalanceKey(siteKey, id)
		var ok bool
		cur, ok = f.previewUserBalancesBySite[key]
		if !ok {
			if spec, found := lookupPreviewFleetUser(siteKey, id); found {
				cur = spec.balanceMicros
			} else if f.previewUserBalances != nil {
				if v, has := f.previewUserBalances[id]; has {
					cur = v
				} else {
					cur = defaultFixtureUserBalanceMicros
				}
			} else {
				cur = defaultFixtureUserBalanceMicros
			}
		}
	} else {
		if f.previewUserBalances == nil {
			f.previewUserBalances = map[int64]int64{}
		}
		var ok bool
		cur, ok = f.previewUserBalances[id]
		if !ok {
			cur = defaultFixtureUserBalanceMicros
		}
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
	if siteKey != "" {
		f.previewUserBalancesBySite[siteUserBalanceKey(siteKey, id)] = next
	} else {
		f.previewUserBalances[id] = next
	}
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
	siteKey := strings.TrimSpace(r.Header.Get("X-Preview-Site-Key"))
	next, reason := f.applyUserBalanceAdjustmentForSite(siteKey, userID, in.Operation, amountMicros)
	if reason != "" {
		officialFail(w, http.StatusBadRequest, reason, "balance adjustment rejected")
		return
	}
	email := "user@example.test"
	if spec, ok := lookupPreviewFleetUser(siteKey, userID); ok {
		email = spec.email
	}
	officialSuccess(w, map[string]any{
		"id": userID, "role": "user", "email": email,
		"balance": formatMicrosDecimal(next), "status": "active", "concurrency": 5, "secret": fixtureLeak,
	})
}
