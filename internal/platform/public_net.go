package platform

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

var (
	// ErrPublicURLInvalid indicates a malformed or disallowed outbound URL.
	ErrPublicURLInvalid = errors.New("public_url_invalid")
	// ErrPublicURLPrivate indicates an outbound URL targeting a non-public address.
	ErrPublicURLPrivate = errors.New("public_url_private")
	// ErrPublicUnresolvable indicates DNS resolution failed or returned no addresses.
	ErrPublicUnresolvable = errors.New("public_address_unresolvable")
	// ErrPublicConnFailed indicates no resolved public address accepted the connection.
	ErrPublicConnFailed = errors.New("public_connection_failed")
	// ErrPublicRedirectLimit indicates too many outbound HTTP redirects.
	ErrPublicRedirectLimit = errors.New("public_redirect_limit")
)

// IsPublicIP reports whether addr is a globally routable unicast address.
func IsPublicIP(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// ValidatePublicURL verifies raw is a valid http/https (or https-only) URL with no
// userinfo, no fragment, and no literal private/local host.
func ValidatePublicURL(raw string, httpsOnly bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, ErrPublicURLInvalid
	}
	if u.Scheme != "https" && (httpsOnly || u.Scheme != "http") {
		return nil, ErrPublicURLInvalid
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.Contains(host, "%") {
		return nil, ErrPublicURLPrivate
	}
	if ip, err := netip.ParseAddr(host); err == nil && !IsPublicIP(ip) {
		return nil, ErrPublicURLPrivate
	}
	return u, nil
}

// IPResolver abstracts DNS lookup for testability.
type IPResolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// PublicDialer resolves hostnames and dials only globally routable public IPs,
// preventing SSRF and DNS-rebinding against private or loopback addresses.
type PublicDialer struct {
	Resolver IPResolver
	Dialer   *net.Dialer
}

// ResolvePublic validates every resolved address before returning it.
func (p PublicDialer) ResolvePublic(ctx context.Context, host string) ([]netip.Addr, error) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.Contains(host, "%") {
		return nil, ErrPublicURLPrivate
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !IsPublicIP(ip) {
			return nil, ErrPublicURLPrivate
		}
		return []netip.Addr{ip.Unmap()}, nil
	}
	resolver := p.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	ips, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, ErrPublicUnresolvable
	}
	out := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		if !IsPublicIP(ip) {
			return nil, ErrPublicURLPrivate
		}
		out = append(out, ip.Unmap())
	}
	return out, nil
}

// DialContext connects only to resolved public IPs.
func (p PublicDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, ErrPublicURLInvalid
	}
	ips, err := p.ResolvePublic(ctx, host)
	if err != nil {
		return nil, err
	}
	dialer := p.Dialer
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 10 * time.Second}
	}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, ErrPublicConnFailed
}

// NewPublicHTTPClient returns an HTTP client whose transport refuses proxies and
// non-public IPs, and validates redirect targets against the same policy.
func NewPublicHTTPClient(timeout time.Duration, maxRedirects int) *http.Client {
	if maxRedirects <= 0 {
		maxRedirects = 5
	}
	pd := PublicDialer{}
	tr := &http.Transport{
		Proxy:                 nil,
		DisableCompression:    false,
		DialContext:           pd.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConnsPerHost:   4,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return ErrPublicRedirectLimit
			}
			_, err := ValidatePublicURL(req.URL.String(), false)
			return err
		},
	}
}
