package system

import (
	"testing"
)

func TestMaskRedeemCode(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"空字符串", "", "••••••••"},
		{"短码全掩码", "PROMO1", "••••••••"},
		{"8位边界全掩码", "12345678", "••••••••"},
		{"9位保留末4位", "123456789", "••••••••6789"},
		{"标准优惠码保留末4位", "PROMO-SPRING-2026", "••••••••2026"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MaskRedeemCode(c.raw); got != c.want {
				t.Fatalf("MaskRedeemCode(%q) = %q, want %q", c.raw, got, c.want)
			}
		})
	}
}
