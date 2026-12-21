package platform

import (
	"net/netip"
	"strings"
)

// MaskClientIP masks client IP addresses for display and data minimization:
// IPv4 (including IPv4-mapped IPv6) is masked to /24 and IPv6 to /64.
// CIDR prefixes are clamped to at most /24 (IPv4) or /64 (IPv6).
// Empty or unparseable values return an empty string.
func MaskClientIP(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if prefix, err := netip.ParsePrefix(trimmed); err == nil {
		addr := prefix.Addr()
		bits := prefix.Bits()
		if addr.Is4In6() {
			addr = addr.Unmap()
			bits -= 96
			if bits < 0 {
				bits = 0
			}
		}
		maxBits := 64
		if addr.Is4() {
			maxBits = 24
		}
		if bits > maxBits {
			bits = maxBits
		}
		return netip.PrefixFrom(addr, bits).Masked().String()
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().String()
	}
	return netip.PrefixFrom(addr, 24).Masked().String()
}

// MaskClientIPPtr applies MaskClientIP to an optional value; nil or values that
// mask to empty stay nil so unparseable input is never echoed back.
func MaskClientIPPtr(raw *string) *string {
	if raw == nil {
		return nil
	}
	masked := MaskClientIP(*raw)
	if masked == "" {
		return nil
	}
	return &masked
}
