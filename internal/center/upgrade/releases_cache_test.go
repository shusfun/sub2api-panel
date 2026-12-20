package upgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
)

type countingReleases struct {
	calls atomic.Int32
	fn    func(ctx context.Context, repo string, perPage int) ([]ghrelease.Release, error)
}

func (r *countingReleases) List(ctx context.Context, repo string, perPage int) ([]ghrelease.Release, error) {
	r.calls.Add(1)
	return r.fn(ctx, repo, perPage)
}

func (r *countingReleases) Tag(context.Context, string, string) (ghrelease.Release, error) {
	return ghrelease.Release{}, ErrNotFound
}

func (r *countingReleases) URLs(raw string) ([]string, error) { return []string{raw}, nil }

func TestListReleasesOfflineFallbackAndBackoffCache(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", Version: "0.2.19"}
	store.sites[2] = SiteSnapshot{SiteID: 2, SiteKey: "s2", Version: "0.2.22"}
	store.sites[3] = SiteSnapshot{SiteID: 3, SiteKey: "s3", Version: "0.2.23"}
	store.sites[4] = SiteSnapshot{SiteID: 4, SiteKey: "s4", Version: "0.2.24"}

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var returnErr error = errors.New("network unreachable")
	var returnReleases []ghrelease.Release

	src := &countingReleases{
		fn: func(context.Context, string, int) ([]ghrelease.Release, error) {
			mu.Lock()
			defer mu.Unlock()
			if returnErr != nil {
				return nil, returnErr
			}
			return returnReleases, nil
		},
	}

	svc, err := NewService(Options{
		Store:              store,
		Releases:           src,
		ReleasePositiveTTL: 10 * time.Minute,
		ReleaseNegativeTTL: 1 * time.Minute,
		ReleaseMaxBackoff:  5 * time.Minute,
		NowFn:              func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}

	// 1. Initial failure: returns local distribution with remote_status=unavailable and latest=nil.
	view, err := svc.ListReleases(context.Background(), owner)
	if err != nil {
		t.Fatalf("expected offline fallback, got error: %v", err)
	}
	if view.RemoteStatus != RemoteStatusUnavailable {
		t.Fatalf("expected remote_status=%q, got %q", RemoteStatusUnavailable, view.RemoteStatus)
	}
	if view.Latest != nil {
		t.Fatalf("expected latest=nil when unavailable, got %v", *view.Latest)
	}
	if len(view.Releases) != 0 {
		t.Fatalf("expected empty releases slice, got %+v", view.Releases)
	}
	if len(view.Distribution) != 4 {
		t.Fatalf("expected 4 distribution entries from center DB, got %+v", view.Distribution)
	}
	if got := src.calls.Load(); got != 1 {
		t.Fatalf("expected 1 upstream call, got %d", got)
	}

	// 2. Repeated calls within negative TTL hit cache without calling upstream.
	now = now.Add(30 * time.Second)
	view2, err := svc.ListReleases(context.Background(), owner)
	if err != nil {
		t.Fatalf("negative cache call failed: %v", err)
	}
	if view2.RemoteStatus != RemoteStatusUnavailable || view2.Latest != nil || len(view2.Distribution) != 4 {
		t.Fatalf("unexpected cached offline view: %+v", view2)
	}
	if got := src.calls.Load(); got != 1 {
		t.Fatalf("expected negative cache hit (1 upstream call), got %d", got)
	}

	// 3. After negative TTL (1m), retries upstream; failure doubles backoff to 2m.
	now = now.Add(31 * time.Second)
	if _, err := svc.ListReleases(context.Background(), owner); err != nil {
		t.Fatalf("retry after negTTL failed: %v", err)
	}
	if got := src.calls.Load(); got != 2 {
		t.Fatalf("expected retry after negTTL (2 upstream calls), got %d", got)
	}

	// At +90s since second failure (< 2m backoff), still hits negative cache.
	now = now.Add(90 * time.Second)
	if _, err := svc.ListReleases(context.Background(), owner); err != nil {
		t.Fatalf("backed-off cache call failed: %v", err)
	}
	if got := src.calls.Load(); got != 2 {
		t.Fatalf("expected backoff cache hit (2 upstream calls), got %d", got)
	}

	// 4. After 2m backoff expires and upstream recovers, returns ok + caches positively.
	mu.Lock()
	returnErr = nil
	returnReleases = []ghrelease.Release{
		{Tag: "v0.2.25-rc.1", Prerelease: true, Published: now},
		{Tag: "v0.2.25", Published: now},
		{Tag: "v0.2.24", Published: now.Add(-24 * time.Hour)},
	}
	mu.Unlock()
	now = now.Add(31 * time.Second)
	view3, err := svc.ListReleases(context.Background(), owner)
	if err != nil {
		t.Fatalf("recovery call failed: %v", err)
	}
	if view3.RemoteStatus != RemoteStatusOK || view3.Latest == nil || *view3.Latest != "0.2.25" {
		t.Fatalf("expected recovered latest=0.2.25, got %+v", view3)
	}
	if len(view3.Releases) != 2 {
		t.Fatalf("expected 2 stable releases, got %+v", view3.Releases)
	}
	if got := src.calls.Load(); got != 3 {
		t.Fatalf("expected 3 upstream calls after recovery, got %d", got)
	}

	// Positive cache hit within 10m TTL.
	now = now.Add(5 * time.Minute)
	view4, err := svc.ListReleases(context.Background(), owner)
	if err != nil {
		t.Fatalf("positive cache call failed: %v", err)
	}
	if view4.RemoteStatus != RemoteStatusOK || view4.Latest == nil || *view4.Latest != "0.2.25" {
		t.Fatalf("expected positive cached view, got %+v", view4)
	}
	if got := src.calls.Load(); got != 3 {
		t.Fatalf("expected positive cache hit (3 upstream calls), got %d", got)
	}

	// After positive TTL expires, refreshes from upstream again.
	now = now.Add(6 * time.Minute)
	if _, err := svc.ListReleases(context.Background(), owner); err != nil {
		t.Fatalf("post-posTTL call failed: %v", err)
	}
	if got := src.calls.Load(); got != 4 {
		t.Fatalf("expected upstream refresh after posTTL (4 calls), got %d", got)
	}
}

func TestListReleasesHTTPReturns200WhenRemoteUnavailable(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", Version: "0.2.23"}
	store.sites[2] = SiteSnapshot{SiteID: 2, SiteKey: "s2", Version: ""}

	svc, err := NewService(Options{
		Store:    store,
		Releases: nil,
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	mux := http.NewServeMux()
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
	RegisterRoutes(mux, svc, func(*http.Request) (platform.OperatorPrincipal, error) {
		return owner, nil
	})

	req := httptest.NewRequest(http.MethodGet, "/api/fleet/upgrades/releases", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK when remote unavailable, got %d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if payload["remote_status"] != RemoteStatusUnavailable {
		t.Fatalf("expected remote_status=unavailable, got %v", payload["remote_status"])
	}
	if v, exists := payload["latest"]; !exists || v != nil {
		t.Fatalf("expected explicit latest=null, got exists=%v val=%v", exists, v)
	}
	dist, ok := payload["distribution"].([]any)
	if !ok || len(dist) != 2 {
		t.Fatalf("expected 2 distribution rows (0.2.23 and unknown), got %v", payload["distribution"])
	}
}

func TestListReleasesForbiddenAndCanceledContextAndBounds(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", Version: "0.2.23"}

	src := &countingReleases{
		fn: func(ctx context.Context, _ string, _ int) ([]ghrelease.Release, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return []ghrelease.Release{{Tag: "v0.2.25", Published: time.Unix(1_760_000_000, 0)}}, nil
		},
	}
	svc, err := NewService(Options{Store: store, Releases: src})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}

	// Unauthorized operator must be denied with 403.
	denied := platform.OperatorPrincipal{ID: 9, RoleCode: platform.RoleViewer, Status: platform.OperatorStatusActive}
	_, err = svc.ListReleases(context.Background(), denied)
	var apiErr *platform.Problem
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 not_allowed, got %v", err)
	}

	// Client-canceled request must not poison the negative cache.
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	view, err := svc.ListReleases(canceledCtx, owner)
	if err != nil || view.RemoteStatus != RemoteStatusUnavailable {
		t.Fatalf("expected unavailable fallback for canceled ctx, got view=%+v err=%v", view, err)
	}
	viewOK, err := svc.ListReleases(context.Background(), owner)
	if err != nil || viewOK.RemoteStatus != RemoteStatusOK {
		t.Fatalf("expected canceled ctx not to poison negative cache, got view=%+v err=%v", viewOK, err)
	}

	// Cache entries stay strictly bounded by maxReleaseCacheEntries.
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	cache := newReleaseCache(10*time.Minute, time.Minute, 5*time.Minute, func() time.Time { return now })
	for i := 0; i < maxReleaseCacheEntries+15; i++ {
		now = now.Add(time.Second)
		_ = cache.get(context.Background(), src, fmt.Sprintf("org/repo-%d", i), 20)
	}
	cache.mu.Lock()
	gotLen := len(cache.entries)
	cache.mu.Unlock()
	if gotLen > maxReleaseCacheEntries {
		t.Fatalf("expected bounded cache <= %d entries, got %d", maxReleaseCacheEntries, gotLen)
	}
}

func TestListReleasesConcurrentSingleflight(t *testing.T) {
	store := newMemUpgradeStore()
	store.sites[1] = SiteSnapshot{SiteID: 1, SiteKey: "s1", Version: "0.2.23"}
	started := make(chan struct{})
	release := make(chan struct{})
	src := &countingReleases{
		fn: func(context.Context, string, int) ([]ghrelease.Release, error) {
			select {
			case <-started:
			default:
				close(started)
			}
			<-release
			return []ghrelease.Release{{Tag: "v0.2.25", Published: time.Unix(1_760_000_000, 0)}}, nil
		},
	}
	svc, err := NewService(Options{Store: store, Releases: src})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	owner := platform.OperatorPrincipal{ID: 1, RoleCode: platform.RoleOwner, Status: platform.OperatorStatusActive}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			view, err := svc.ListReleases(context.Background(), owner)
			if err != nil {
				errs <- err
				return
			}
			if view.RemoteStatus != RemoteStatusOK || view.Latest == nil || *view.Latest != "0.2.25" {
				errs <- fmt.Errorf("unexpected view: %+v", view)
			}
		}()
	}
	<-started
	time.Sleep(15 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if got := src.calls.Load(); got != 1 {
		t.Fatalf("expected singleflight to collapse concurrent calls to 1, got %d", got)
	}
}
