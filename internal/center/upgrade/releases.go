package upgrade

import (
	"context"
	"slices"
	"strings"
	"time"

	"sub2api-panel/internal/gate/collect/compat"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
)

// DefaultRepo is the official upstream Sub2API GitHub repository.
const DefaultRepo = "Wei-Shaw/sub2api"

// ReleaseSource abstracts GitHub Release queries (backed by internal/ghrelease in production).
type ReleaseSource interface {
	List(ctx context.Context, repo string, perPage int) ([]ghrelease.Release, error)
	Tag(ctx context.Context, repo, tag string) (ghrelease.Release, error)
	URLs(raw string) ([]string, error)
}

// ReleaseItemView is the whitelisted release entry returned by GET /api/fleet/upgrades/releases.
type ReleaseItemView struct {
	Version     string `json:"version"`
	Supported   bool   `json:"supported"`
	PublishedAt string `json:"published_at"`
}

// DistributionItemView summarizes how many sites run each Sub2API version.
type DistributionItemView struct {
	Version   string `json:"version"`
	Count     int    `json:"count"`
	Supported bool   `json:"supported"`
}

// ReleasesView is returned by GET /api/fleet/upgrades/releases.
type ReleasesView struct {
	Latest       string                 `json:"latest"`
	Releases     []ReleaseItemView      `json:"releases"`
	Distribution []DistributionItemView `json:"distribution"`
}

// ListReleases queries official GitHub Releases, flags Gate adapter compatibility,
// and aggregates the current fleet version distribution.
func (s *Service) ListReleases(ctx context.Context, op platform.OperatorPrincipal) (*ReleasesView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) && !platform.CanAny(op, platform.ActionUpgradeExecute) {
		return nil, platform.Fail(403, "not_allowed")
	}
	if s.releases == nil {
		return nil, platform.Fail(503, "service_unavailable")
	}
	raw, err := s.releases.List(ctx, s.repo, 20)
	if err != nil {
		return nil, platform.Fail(502, "upstream_unavailable")
	}
	items := make([]ReleaseItemView, 0, len(raw))
	latest := ""
	for _, rel := range raw {
		if rel.Draft || rel.Prerelease {
			continue
		}
		ver := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(rel.Tag), "v"), "V")
		if ver == "" {
			continue
		}
		_, compatErr := compat.Check(ver)
		items = append(items, ReleaseItemView{
			Version:     ver,
			Supported:   compatErr == nil,
			PublishedAt: rel.Published.UTC().Format(time.RFC3339),
		})
		if latest == "" {
			latest = ver
		}
	}

	versions, err := s.store.ListAllSiteVersions(ctx)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, v := range versions {
		nv := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
		if nv == "" {
			nv = "unknown"
		}
		counts[nv]++
	}
	dist := make([]DistributionItemView, 0, len(counts))
	for v, c := range counts {
		supported := false
		if v != "unknown" {
			_, err := compat.Check(v)
			supported = err == nil
		}
		dist = append(dist, DistributionItemView{
			Version:   v,
			Count:     c,
			Supported: supported,
		})
	}
	slices.SortFunc(dist, func(a, b DistributionItemView) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Version, b.Version)
	})
	return &ReleasesView{
		Latest:       latest,
		Releases:     items,
		Distribution: dist,
	}, nil
}

// selectVerifiedAsset chooses the first release asset carrying a valid SHA-256 digest.
func selectVerifiedAsset(rel ghrelease.Release, preferredName string) (ghrelease.Asset, string, bool) {
	if preferredName != "" {
		if a, ok := rel.Asset(preferredName); ok {
			if digest := a.SHA256(); digest != "" {
				return a, digest, true
			}
		}
	}
	for _, a := range rel.Assets {
		if strings.Contains(strings.ToLower(a.Name), "linux") || strings.HasSuffix(strings.ToLower(a.Name), ".tar.gz") {
			if digest := a.SHA256(); digest != "" {
				return a, digest, true
			}
		}
	}
	for _, a := range rel.Assets {
		if digest := a.SHA256(); digest != "" {
			return a, digest, true
		}
	}
	return ghrelease.Asset{}, "", false
}
