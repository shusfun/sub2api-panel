package upgrade

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/gate/collect/compat"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
)

const (
	// DefaultRepo is the official upstream Sub2API GitHub repository.
	DefaultRepo = "Wei-Shaw/sub2api"

	// RemoteStatusOK indicates upstream release metadata is available.
	RemoteStatusOK = "ok"
	// RemoteStatusUnavailable indicates upstream release metadata could not be fetched.
	RemoteStatusUnavailable = "unavailable"

	defaultReleasePositiveTTL    = 10 * time.Minute
	defaultReleaseNegativeTTL    = 1 * time.Minute
	defaultReleaseMaxBackoff     = 15 * time.Minute
	defaultReleaseRefreshTimeout = 10 * time.Second
	maxReleaseCacheEntries       = 32
	maxReleaseBackoffShift       = 10
	defaultReleasesPerPage       = 20
)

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
	Latest       *string                `json:"latest"`
	RemoteStatus string                 `json:"remote_status"`
	Releases     []ReleaseItemView      `json:"releases"`
	Distribution []DistributionItemView `json:"distribution"`
}

type releaseSnapshot struct {
	latest string
	items  []ReleaseItemView
	ok     bool
}

type releaseCacheEntry struct {
	snap      releaseSnapshot
	failures  int
	storedAt  time.Time
	expiresAt time.Time
}

type releaseInflight struct {
	done chan struct{}
	snap releaseSnapshot
}

type releaseCache struct {
	mu             sync.Mutex
	posTTL         time.Duration
	negTTL         time.Duration
	maxBack        time.Duration
	refreshTimeout time.Duration
	nowFn          func() time.Time
	entries        map[string]releaseCacheEntry
	inflight       map[string]*releaseInflight
	bgRefreshing   bool
}

func newReleaseCache(posTTL, negTTL, maxBack time.Duration, nowFn func() time.Time) *releaseCache {
	if posTTL <= 0 {
		posTTL = defaultReleasePositiveTTL
	}
	if negTTL <= 0 {
		negTTL = defaultReleaseNegativeTTL
	}
	if maxBack < negTTL {
		maxBack = defaultReleaseMaxBackoff
		if maxBack < negTTL {
			maxBack = negTTL
		}
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &releaseCache{
		posTTL:         posTTL,
		negTTL:         negTTL,
		maxBack:        maxBack,
		refreshTimeout: defaultReleaseRefreshTimeout,
		nowFn:          nowFn,
		entries:        make(map[string]releaseCacheEntry),
		inflight:       make(map[string]*releaseInflight),
	}
}

func (c *releaseCache) backoffDuration(failures int) time.Duration {
	if failures <= 1 {
		return c.negTTL
	}
	shift := failures - 1
	if shift > maxReleaseBackoffShift {
		shift = maxReleaseBackoffShift
	}
	d := c.negTTL << shift
	if d <= 0 || d > c.maxBack {
		return c.maxBack
	}
	return d
}

func (c *releaseCache) evictLocked(now time.Time) {
	if len(c.entries) < maxReleaseCacheEntries {
		return
	}
	for k, e := range c.entries {
		if !now.Before(e.expiresAt) {
			delete(c.entries, k)
		}
	}
	for len(c.entries) >= maxReleaseCacheEntries {
		var oldestKey string
		var oldestAt time.Time
		first := true
		for k, e := range c.entries {
			if first || e.storedAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = e.storedAt
				first = false
			}
		}
		if first {
			break
		}
		delete(c.entries, oldestKey)
	}
}

func cloneSnapshot(s releaseSnapshot) releaseSnapshot {
	if len(s.items) == 0 {
		return releaseSnapshot{latest: s.latest, items: []ReleaseItemView{}, ok: s.ok}
	}
	cp := make([]ReleaseItemView, len(s.items))
	copy(cp, s.items)
	return releaseSnapshot{latest: s.latest, items: cp, ok: s.ok}
}

func (c *releaseCache) get(ctx context.Context, src ReleaseSource, repo string, perPage int) releaseSnapshot {
	if src == nil {
		return releaseSnapshot{items: []ReleaseItemView{}, ok: false}
	}
	key := fmt.Sprintf("%s|%d", repo, perPage)
	now := c.nowFn()

	c.mu.Lock()
	if entry, exists := c.entries[key]; exists && now.Before(entry.expiresAt) {
		snap := cloneSnapshot(entry.snap)
		c.mu.Unlock()
		return snap
	}
	if call, waiting := c.inflight[key]; waiting {
		c.mu.Unlock()
		select {
		case <-call.done:
			return cloneSnapshot(call.snap)
		case <-ctx.Done():
			return releaseSnapshot{items: []ReleaseItemView{}, ok: false}
		}
	}
	prevFailures := 0
	if entry, exists := c.entries[key]; exists {
		prevFailures = entry.failures
	}
	call := &releaseInflight{done: make(chan struct{})}
	c.inflight[key] = call
	c.mu.Unlock()

	return c.fetchAndStore(ctx, src, key, repo, perPage, prevFailures, call, false)
}

// peekOrRefresh returns a valid cached snapshot immediately without blocking.
// When the entry is missing or expired, it returns an unknown snapshot (ok=false)
// and triggers at most one detached background refresh sharing the same singleflight
// and negative backoff cache state.
func (c *releaseCache) peekOrRefresh(src ReleaseSource, repo string, perPage int) releaseSnapshot {
	if src == nil {
		return releaseSnapshot{items: []ReleaseItemView{}, ok: false}
	}
	key := fmt.Sprintf("%s|%d", repo, perPage)
	now := c.nowFn()

	c.mu.Lock()
	if entry, exists := c.entries[key]; exists && now.Before(entry.expiresAt) {
		snap := cloneSnapshot(entry.snap)
		c.mu.Unlock()
		return snap
	}
	if _, waiting := c.inflight[key]; waiting || c.bgRefreshing {
		c.mu.Unlock()
		return releaseSnapshot{items: []ReleaseItemView{}, ok: false}
	}
	prevFailures := 0
	if entry, exists := c.entries[key]; exists {
		prevFailures = entry.failures
	}
	call := &releaseInflight{done: make(chan struct{})}
	c.inflight[key] = call
	c.bgRefreshing = true
	timeout := c.refreshTimeout
	if timeout <= 0 {
		timeout = defaultReleaseRefreshTimeout
	}
	c.mu.Unlock()

	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		c.fetchAndStore(bgCtx, src, key, repo, perPage, prevFailures, call, true)
	}()
	return releaseSnapshot{items: []ReleaseItemView{}, ok: false}
}

func (c *releaseCache) fetchAndStore(ctx context.Context, src ReleaseSource, key, repo string, perPage, prevFailures int, call *releaseInflight, isBG bool) releaseSnapshot {
	defer func() {
		c.mu.Lock()
		delete(c.inflight, key)
		if isBG {
			c.bgRefreshing = false
		}
		c.mu.Unlock()
		close(call.done)
	}()

	raw, err := src.List(ctx, repo, perPage)
	finishedAt := c.nowFn()
	if err != nil {
		snap := releaseSnapshot{items: []ReleaseItemView{}, ok: false}
		call.snap = snap
		// Do not poison the negative cache when a caller simply disconnected.
		if errors.Is(err, context.Canceled) && errors.Is(ctx.Err(), context.Canceled) {
			return cloneSnapshot(snap)
		}
		failures := prevFailures + 1
		if failures > maxReleaseBackoffShift+1 {
			failures = maxReleaseBackoffShift + 1
		}
		c.mu.Lock()
		c.evictLocked(finishedAt)
		c.entries[key] = releaseCacheEntry{
			snap:      snap,
			failures:  failures,
			storedAt:  finishedAt,
			expiresAt: finishedAt.Add(c.backoffDuration(failures)),
		}
		c.mu.Unlock()
		return cloneSnapshot(snap)
	}

	items, latest := buildReleaseItems(raw)
	snap := releaseSnapshot{latest: latest, items: items, ok: true}
	call.snap = snap

	c.mu.Lock()
	c.evictLocked(finishedAt)
	c.entries[key] = releaseCacheEntry{
		snap:      cloneSnapshot(snap),
		failures:  0,
		storedAt:  finishedAt,
		expiresAt: finishedAt.Add(c.posTTL),
	}
	c.mu.Unlock()
	return cloneSnapshot(snap)
}

func buildReleaseItems(raw []ghrelease.Release) ([]ReleaseItemView, string) {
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
	return items, latest
}

func buildVersionDistribution(versions []string) []DistributionItemView {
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
	return dist
}

// LatestReleaseNonBlocking returns the cached latest stable Sub2API version without
// blocking the caller. On a cold or expired cache entry, it immediately returns
// ("", false) and schedules at most one detached, bounded-timeout background refresh
// sharing the same releaseCache singleflight and negative backoff state.
func (s *Service) LatestReleaseNonBlocking() (string, bool) {
	if s == nil || s.releaseCache == nil || s.releases == nil {
		return "", false
	}
	snap := s.releaseCache.peekOrRefresh(s.releases, s.repo, defaultReleasesPerPage)
	if !snap.ok || snap.latest == "" {
		return "", false
	}
	return snap.latest, true
}

// ListReleases aggregates the current fleet version distribution from the center DB
// and augments it with cached official GitHub Releases metadata. When upstream is
// unavailable, local distribution is still returned with remote_status="unavailable".
func (s *Service) ListReleases(ctx context.Context, op platform.OperatorPrincipal) (*ReleasesView, error) {
	if !platform.CanAny(op, platform.ActionSiteRead) && !platform.CanAny(op, platform.ActionUpgradeExecute) {
		return nil, platform.Fail(403, "not_allowed")
	}

	versions, err := s.store.ListAllSiteVersions(ctx)
	if err != nil {
		return nil, err
	}
	dist := buildVersionDistribution(versions)

	cache := s.releaseCache
	if cache == nil {
		cache = newReleaseCache(0, 0, 0, s.nowFn)
	}
	snap := cache.get(ctx, s.releases, s.repo, defaultReleasesPerPage)
	if !snap.ok {
		return &ReleasesView{
			Latest:       nil,
			RemoteStatus: RemoteStatusUnavailable,
			Releases:     []ReleaseItemView{},
			Distribution: dist,
		}, nil
	}
	var latestPtr *string
	if snap.latest != "" {
		v := snap.latest
		latestPtr = &v
	}
	return &ReleasesView{
		Latest:       latestPtr,
		RemoteStatus: RemoteStatusOK,
		Releases:     snap.items,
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
