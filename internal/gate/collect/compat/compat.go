// Package compat validates the official Sub2API database/runtime version
// before the Gate collector is allowed to read tables.
package compat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	officialent "sub2api-panel/official"
	"sub2api-panel/official/schemamigration"
)

// MinSupportedVersion is the earliest official Sub2API release supported by
// the Gate read-only schema adapter (ADR 0012).
const MinSupportedVersion = "0.2.22"

// MaxSupportedVersion is the latest official Sub2API release verified by the
// Gate read-only schema adapter and docs/sub2api-compatibility.md.
const MaxSupportedVersion = "0.2.30"

const (
	// VersionSourcePublicSettings indicates the version came authoritatively from
	// local official GET /api/v1/settings/public.
	VersionSourcePublicSettings = "public_settings"
	// VersionSourceMigrationsInferred indicates the version fell back to scanning
	// schema_migrations prefixes and is therefore inferred.
	VersionSourceMigrationsInferred = "migrations_inferred"

	// Known migration prefixes from official Sub2API releases.
	// Note: v0.2.23 through v0.2.30 share the same highest migration prefix (252_).
	migrationPrefixV0222 = "251_"
	migrationPrefixV0223 = "252_"

	defaultVersionCacheTTL    = 5 * time.Minute
	defaultVersionFallbackTTL = 30 * time.Second
	defaultPublicSettingsPath = "/api/v1/settings/public"
	maxPublicSettingsBytes    = 1 << 20 // 1 MiB (official payload may embed a base64 logo)
	publicSettingsTimeout     = 5 * time.Second
)

var (
	// ErrInvalidVersion indicates the version string could not be parsed as SemVer.
	ErrInvalidVersion = errors.New("compat: invalid official Sub2API version")
	// ErrUnsupportedVersion indicates the official Sub2API version is outside [MinSupportedVersion, MaxSupportedVersion].
	ErrUnsupportedVersion = errors.New("compat: official Sub2API version unsupported")
)

var (
	minVersion = mustParseVersion(MinSupportedVersion)
	maxVersion = mustParseVersion(MaxSupportedVersion)
)

// DetectedVersion carries an official Sub2API version string along with its detection source.
type DetectedVersion struct {
	Version string
	Source  string
}

// Version represents a parsed semantic version (major.minor.patch[-prerelease]).
type Version struct {
	Major      int
	Minor      int
	Patch      int
	PreRelease string
	Raw        string
}

// String returns the normalized semantic version without leading "v".
func (v Version) String() string {
	base := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.PreRelease != "" {
		return base + "-" + v.PreRelease
	}
	return base
}

// Compare returns -1 if v < other, 0 if v == other, and +1 if v > other.
func (v Version) Compare(other Version) int {
	if v.Major != other.Major {
		return cmpInt(v.Major, other.Major)
	}
	if v.Minor != other.Minor {
		return cmpInt(v.Minor, other.Minor)
	}
	if v.Patch != other.Patch {
		return cmpInt(v.Patch, other.Patch)
	}
	if v.PreRelease == other.PreRelease {
		return 0
	}
	// Per SemVer, a pre-release version has lower precedence than a normal release.
	if v.PreRelease == "" {
		return 1
	}
	if other.PreRelease == "" {
		return -1
	}
	return comparePreRelease(v.PreRelease, other.PreRelease)
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func comparePreRelease(a, b string) int {
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
	limit := len(ap)
	if len(bp) < limit {
		limit = len(bp)
	}
	for i := 0; i < limit; i++ {
		if ap[i] == bp[i] {
			continue
		}
		ai, aNum := parseNonNegInt(ap[i])
		bi, bNum := parseNonNegInt(bp[i])
		switch {
		case aNum && bNum:
			return cmpInt(ai, bi)
		case aNum && !bNum:
			return -1
		case !aNum && bNum:
			return 1
		default:
			if ap[i] < bp[i] {
				return -1
			}
			return 1
		}
	}
	return cmpInt(len(ap), len(bp))
}

func parseNonNegInt(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// ParseVersion parses a semantic version string with an optional leading "v"/"V"
// and optional "+build" metadata suffix.
func ParseVersion(raw string) (Version, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Version{}, fmt.Errorf("%w: empty version", ErrInvalidVersion)
	}
	s := strings.TrimPrefix(strings.TrimPrefix(trimmed, "v"), "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
		if pre == "" {
			return Version{}, fmt.Errorf("%w: %q", ErrInvalidVersion, raw)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("%w: %q", ErrInvalidVersion, raw)
	}
	major, ok1 := parseNonNegInt(parts[0])
	minor, ok2 := parseNonNegInt(parts[1])
	patch, ok3 := parseNonNegInt(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return Version{}, fmt.Errorf("%w: %q", ErrInvalidVersion, raw)
	}
	return Version{
		Major:      major,
		Minor:      minor,
		Patch:      patch,
		PreRelease: pre,
		Raw:        trimmed,
	}, nil
}

func mustParseVersion(raw string) Version {
	v, err := ParseVersion(raw)
	if err != nil {
		panic(err)
	}
	return v
}

// Capabilities describes official schema features guaranteed for a matched version.
type Capabilities struct {
	AccountStatsCost       bool
	AccountRateMultiplier  bool
	PeakRate               bool
	UpstreamBillingProbe   bool
	UsageLogPKCursor       bool
	AccountGroupsComposite bool
}

// Adapter captures compatibility metadata for a verified official Sub2API version.
type Adapter struct {
	Version      Version
	MinSupported string
	MaxSupported string
	Capabilities Capabilities
}

// Result is the structured outcome of a version compatibility evaluation.
type Result struct {
	OfficialVersion     string
	MinSupportedVersion string
	MaxSupportedVersion string
	Compatible          bool
	RejectReason        string
}

// Check parses raw and returns an Adapter if the version is within [MinSupportedVersion, MaxSupportedVersion].
func Check(raw string) (*Adapter, error) {
	v, err := ParseVersion(raw)
	if err != nil {
		return nil, err
	}
	if v.Compare(minVersion) < 0 {
		return nil, fmt.Errorf("%w: %s < %s", ErrUnsupportedVersion, v.String(), MinSupportedVersion)
	}
	if v.Compare(maxVersion) > 0 {
		return nil, fmt.Errorf("%w: %s > %s", ErrUnsupportedVersion, v.String(), MaxSupportedVersion)
	}
	return &Adapter{
		Version:      v,
		MinSupported: MinSupportedVersion,
		MaxSupported: MaxSupportedVersion,
		Capabilities: Capabilities{
			AccountStatsCost:       true,
			AccountRateMultiplier:  true,
			PeakRate:               true,
			UpstreamBillingProbe:   true,
			UsageLogPKCursor:       true,
			AccountGroupsComposite: true,
		},
	}, nil
}

// Evaluate checks raw and returns both a structured Result and, when compatible,
// the active Adapter.
func Evaluate(raw string) (Result, *Adapter) {
	adapter, err := Check(raw)
	if err != nil {
		return Result{
			OfficialVersion:     strings.TrimSpace(raw),
			MinSupportedVersion: MinSupportedVersion,
			MaxSupportedVersion: MaxSupportedVersion,
			Compatible:          false,
			RejectReason:        err.Error(),
		}, nil
	}
	return Result{
		OfficialVersion:     adapter.Version.String(),
		MinSupportedVersion: MinSupportedVersion,
		MaxSupportedVersion: MaxSupportedVersion,
		Compatible:          true,
	}, adapter
}

// DetectVersionFromPublicSettings fetches the authoritative official Sub2API version
// from GET {officialBaseURL}/api/v1/settings/public with bounded size and timeout.
func DetectVersionFromPublicSettings(ctx context.Context, client *http.Client, officialBaseURL string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(officialBaseURL), "/")
	if base == "" {
		return "", fmt.Errorf("%w: official base url is empty", ErrInvalidVersion)
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", fmt.Errorf("%w: invalid official base url", ErrInvalidVersion)
	}
	endpoint := base + defaultPublicSettingsPath
	reqCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		reqCtx, cancel = context.WithTimeout(ctx, publicSettingsTimeout)
		defer cancel()
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("compat: build public settings request: %w", err)
	}
	httpClient := client
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: publicSettingsTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("compat: fetch public settings: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("compat: public settings HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPublicSettingsBytes+1))
	if err != nil {
		return "", fmt.Errorf("compat: read public settings: %w", err)
	}
	if len(body) > maxPublicSettingsBytes {
		return "", fmt.Errorf("compat: public settings response exceeds %d bytes", maxPublicSettingsBytes)
	}
	var env struct {
		Code *int `json:"code"`
		Data *struct {
			Version string `json:"version"`
		} `json:"data"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return "", fmt.Errorf("compat: decode public settings: %w", err)
	}
	rawVer := ""
	if env.Code != nil {
		if *env.Code != 0 || env.Data == nil {
			return "", fmt.Errorf("compat: public settings envelope error")
		}
		rawVer = env.Data.Version
	} else {
		rawVer = env.Version
	}
	v, err := ParseVersion(rawVer)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// VersionResolver resolves the official Sub2API version from public settings first
// and falls back to schema_migrations inference when unavailable. It maintains a
// strictly bounded single-entry in-memory cache with zero idle writes.
type VersionResolver struct {
	officialURL string
	httpClient  *http.Client
	db          *officialent.Client
	ttl         time.Duration
	fallbackTTL time.Duration
	nowFn       func() time.Time

	mu        sync.Mutex
	cached    DetectedVersion
	hasCache  bool
	expiresAt time.Time
}

// VersionResolverOption customizes a VersionResolver.
type VersionResolverOption func(*VersionResolver)

// WithVersionCacheTTL configures cache TTL for authoritative public-settings results.
func WithVersionCacheTTL(d time.Duration) VersionResolverOption {
	return func(r *VersionResolver) {
		if d > 0 {
			r.ttl = d
		}
	}
}

// WithVersionFallbackTTL configures cache TTL for inferred migration-fallback results.
func WithVersionFallbackTTL(d time.Duration) VersionResolverOption {
	return func(r *VersionResolver) {
		if d > 0 {
			r.fallbackTTL = d
		}
	}
}

// WithVersionClock overrides the clock used for cache expiry (intended for tests).
func WithVersionClock(now func() time.Time) VersionResolverOption {
	return func(r *VersionResolver) {
		if now != nil {
			r.nowFn = now
		}
	}
}

// NewVersionResolver builds a bounded single-slot VersionResolver.
func NewVersionResolver(officialURL string, httpClient *http.Client, db *officialent.Client, opts ...VersionResolverOption) *VersionResolver {
	r := &VersionResolver{
		officialURL: strings.TrimRight(strings.TrimSpace(officialURL), "/"),
		httpClient:  httpClient,
		db:          db,
		ttl:         defaultVersionCacheTTL,
		fallbackTTL: defaultVersionFallbackTTL,
		nowFn:       time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// Resolve returns the cached official version when fresh, otherwise queries
// GET /api/v1/settings/public first and falls back to schema_migrations inference.
func (r *VersionResolver) Resolve(ctx context.Context) (DetectedVersion, error) {
	if r == nil {
		return DetectedVersion{}, fmt.Errorf("%w: version resolver is nil", ErrInvalidVersion)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowFn()
	if r.hasCache && now.Before(r.expiresAt) {
		return r.cached, nil
	}
	if r.officialURL != "" {
		if ver, err := DetectVersionFromPublicSettings(ctx, r.httpClient, r.officialURL); err == nil {
			det := DetectedVersion{Version: ver, Source: VersionSourcePublicSettings}
			r.cached = det
			r.hasCache = true
			r.expiresAt = now.Add(r.ttl)
			return det, nil
		}
	}
	if r.db != nil {
		ver, err := DetectVersionFromMigrations(ctx, r.db)
		if err != nil {
			return DetectedVersion{}, err
		}
		det := DetectedVersion{Version: ver, Source: VersionSourceMigrationsInferred}
		r.cached = det
		r.hasCache = true
		r.expiresAt = now.Add(r.fallbackTTL)
		return det, nil
	}
	return DetectedVersion{}, fmt.Errorf("%w: unable to detect official Sub2API version", ErrInvalidVersion)
}

// DetectVersionFromMigrations inspects the read-only schema_migrations table
// using bounded Ent queries and returns the inferred official Sub2API version.
// Migrations older than v0.2.22 (prefix < 251_) infer "0.2.21" (or "0.0.0" if
// the table is empty) so callers reject collection cleanly.
func DetectVersionFromMigrations(ctx context.Context, client *officialent.Client) (string, error) {
	if client == nil {
		return "", fmt.Errorf("%w: official database client is nil", ErrInvalidVersion)
	}
	exists, err := client.SchemaMigration.Query().Limit(1).Exist(ctx)
	if err != nil {
		return "", fmt.Errorf("compat: query schema_migrations: %w", err)
	}
	if !exists {
		return "0.0.0", nil
	}
	has252, err := client.SchemaMigration.Query().
		Where(schemamigration.IDGTE(migrationPrefixV0223), schemamigration.IDLT("253_")).
		Limit(1).
		Exist(ctx)
	if err != nil {
		return "", fmt.Errorf("compat: query schema_migrations for %s: %w", migrationPrefixV0223, err)
	}
	if has252 {
		return "0.2.23", nil
	}
	has251, err := client.SchemaMigration.Query().
		Where(schemamigration.IDGTE(migrationPrefixV0222), schemamigration.IDLT(migrationPrefixV0223)).
		Limit(1).
		Exist(ctx)
	if err != nil {
		return "", fmt.Errorf("compat: query schema_migrations for %s: %w", migrationPrefixV0222, err)
	}
	if has251 {
		return "0.2.22", nil
	}
	// Check for newer numeric migrations (e.g. 253_*, 260_*, 300_*) using a bounded scan.
	candidates, err := client.SchemaMigration.Query().
		Where(schemamigration.IDGTE(migrationPrefixV0222)).
		Order(officialent.Desc(schemamigration.FieldID)).
		Limit(32).
		All(ctx)
	if err != nil {
		return "", fmt.Errorf("compat: query schema_migrations candidates: %w", err)
	}
	for _, row := range candidates {
		if n, ok := migrationNumber(row.ID); ok && n >= 252 {
			return "0.2.23", nil
		}
		if n, ok := migrationNumber(row.ID); ok && n >= 251 {
			return "0.2.22", nil
		}
	}
	return "0.2.21", nil
}

func migrationNumber(filename string) (int, bool) {
	idx := strings.IndexByte(filename, '_')
	if idx <= 0 {
		return 0, false
	}
	prefix := filename[:idx]
	// Strip optional trailing letter suffix (e.g. "238b").
	digits := prefix
	for len(digits) > 0 && (digits[len(digits)-1] < '0' || digits[len(digits)-1] > '9') {
		digits = digits[:len(digits)-1]
	}
	return parseNonNegInt(digits)
}
