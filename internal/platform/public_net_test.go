package platform

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

type stubResolver struct {
	ips []netip.Addr
	err error
}

func (s stubResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return s.ips, s.err
}

func TestIsPublicIP(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"1.1.1.1", true},
		{"8.8.8.8", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"10.0.0.1", false},
		{"172.16.0.1", false},
		{"192.168.1.10", false},
		{"169.254.169.254", false},
		{"100.64.0.1", false},
		{"::1", false},
		{"::ffff:127.0.0.1", false},
		{"fe80::1", false},
		{"fc00::1", false},
		{"192.0.2.1", false},
		{"2001:db8::1", false},
	}
	for _, tc := range cases {
		ip := netip.MustParseAddr(tc.raw)
		if got := IsPublicIP(ip); got != tc.want {
			t.Errorf("IsPublicIP(%s) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestValidatePublicURLAndResolver(t *testing.T) {
	if _, err := ValidatePublicURL("https://api.github.com/repos", true); err != nil {
		t.Fatalf("expected public https URL allowed: %v", err)
	}
	if _, err := ValidatePublicURL("http://api.github.com/", true); !errors.Is(err, ErrPublicURLInvalid) {
		t.Fatalf("expected http rejected when httpsOnly, got %v", err)
	}
	for _, bad := range []string{"https://localhost/", "https://127.0.0.1/", "https://10.0.0.5/", "https://user:pass@1.1.1.1/", "https://1.1.1.1/#frag"} {
		if _, err := ValidatePublicURL(bad, false); err == nil {
			t.Errorf("expected URL %q rejected", bad)
		}
	}
	pd := PublicDialer{Resolver: stubResolver{ips: []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("127.0.0.1")}}}
	if _, err := pd.ResolvePublic(context.Background(), "rebind.example"); !errors.Is(err, ErrPublicURLPrivate) {
		t.Fatalf("expected mixed public/private DNS answer rejected, got %v", err)
	}
	pdOK := PublicDialer{Resolver: stubResolver{ips: []netip.Addr{netip.MustParseAddr("93.184.216.34")}}}
	ips, err := pdOK.ResolvePublic(context.Background(), "example.com")
	if err != nil || len(ips) != 1 || ips[0].String() != "93.184.216.34" {
		t.Fatalf("unexpected resolve result: ips=%v err=%v", ips, err)
	}
}
