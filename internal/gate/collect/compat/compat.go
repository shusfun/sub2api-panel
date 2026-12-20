// Package compat validates the official Sub2API database/runtime version
// before the Gate collector is allowed to read tables.
package compat

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	officialent "sub2api-panel/official"
	"sub2api-panel/official/schemamigration"
)

// MinSupportedVersion is the earliest official Sub2API release supported by
// the Gate read-only schema adapter (ADR 0012).
const MinSupportedVersion = "0.2.22"

const (
	// Known migration prefixes from official Sub2API releases.
	migrationPrefixV0222 = "251_"
	migrationPrefixV0223 = "252_"
)

var (
	// ErrInvalidVersion indicates the version string could not be parsed as SemVer.
	ErrInvalidVersion = errors.New("compat: invalid official Sub2API version")
	// ErrUnsupportedVersion indicates the official Sub2API version is older than MinSupportedVersion.
	ErrUnsupportedVersion = errors.New("compat: official Sub2API version below minimum supported")
)

var minVersion = mustParseVersion(MinSupportedVersion)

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
	Capabilities Capabilities
}

// Result is the structured outcome of a version compatibility evaluation.
type Result struct {
	OfficialVersion     string
	MinSupportedVersion string
	Compatible          bool
	RejectReason        string
}

// Check parses raw and returns an Adapter if the version meets MinSupportedVersion.
func Check(raw string) (*Adapter, error) {
	v, err := ParseVersion(raw)
	if err != nil {
		return nil, err
	}
	if v.Compare(minVersion) < 0 {
		return nil, fmt.Errorf("%w: %s < %s", ErrUnsupportedVersion, v.String(), MinSupportedVersion)
	}
	return &Adapter{
		Version:      v,
		MinSupported: MinSupportedVersion,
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
			Compatible:          false,
			RejectReason:        err.Error(),
		}, nil
	}
	return Result{
		OfficialVersion:     adapter.Version.String(),
		MinSupportedVersion: MinSupportedVersion,
		Compatible:          true,
	}, adapter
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
