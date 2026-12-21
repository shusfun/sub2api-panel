package sitecall

import "math"

// FloatToNonNegMicros converts a non-negative official USD float into int64 micro-units.
func FloatToNonNegMicros(v float64) (int64, error) {
	if v < 0 {
		return 0, ErrInvalidPayload
	}
	return FloatToMicros(v)
}

// FloatPtrToNonNegMicros converts an optional non-negative official USD float into int64 micro-units.
func FloatPtrToNonNegMicros(p *float64) (*int64, error) {
	if p == nil {
		return nil, nil
	}
	if *p < 0 {
		return nil, ErrInvalidPayload
	}
	return FloatPtrToMicros(p)
}

func addMicrosChecked(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrInvalidPayload
	}
	return a + b, nil
}

// sumFloatMapMicros collapses a currency->float64 map into a single credited-wallet
// int64 micro-unit total, rejecting NaN, Inf, and int64 overflow.
func sumFloatMapMicros(src map[string]float64) (int64, error) {
	var total int64
	for _, v := range src {
		m, err := FloatToMicros(v)
		if err != nil {
			return 0, err
		}
		total, err = addMicrosChecked(total, m)
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

// FloatToInt64Quantity converts an official non-monetary numeric quantity (e.g.
// concurrency slots, subscription days, invite count) into int64, rejecting NaN/Inf/overflow.
func FloatToInt64Quantity(v float64) (int64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v > float64(math.MaxInt64/2) || v < float64(math.MinInt64/2) {
		return 0, ErrInvalidPayload
	}
	return int64(math.Round(v)), nil
}
