package observe

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const (
	ephemeralProbeKeyPrefix   = "panel-ephemeral-probe-"
	ephemeralProbeGroupPrefix = "panel-probe-acc-"
	orphanSweepCooldown       = 10 * time.Minute
	orphanProbeTTL            = 20 * time.Minute
)

var (
	orphanSweepMu   sync.Mutex
	lastOrphanSweep time.Time
)

// maybeSweepOrphanProbeResources 节流扫描并回收带面板巡检前缀且已过期的残留临时 Key 与临时隔离分组。
func maybeSweepOrphanProbeResources(s *core.Server, adminToken string) {
	if s == nil || strings.TrimSpace(adminToken) == "" {
		return
	}
	orphanSweepMu.Lock()
	if time.Since(lastOrphanSweep) < orphanSweepCooldown {
		orphanSweepMu.Unlock()
		return
	}
	lastOrphanSweep = time.Now()
	orphanSweepMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		sweepOrphanProbeResources(ctx, s, adminToken, time.Now())
	}()
}

func sweepOrphanProbeResources(ctx context.Context, s *core.Server, adminToken string, now time.Time) (deletedKeys, deletedGroups int) {
	if keys, err := platform.Upstream[struct {
		Items []struct {
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			ExpiresAt string `json:"expires_at"`
			CreatedAt string `json:"created_at"`
		} `json:"items"`
	}](ctx, s.Upstream, "GET", "/keys?page=1&page_size=100", adminToken, "", "", nil); err == nil {
		for _, k := range keys.Items {
			if !isExpiredOrphanProbeKey(k.Name, k.ExpiresAt, k.CreatedAt, now) {
				continue
			}
			if _, delErr := platform.Upstream[struct{}](ctx, s.Upstream, "DELETE", fmt.Sprintf("/keys/%d", k.ID), adminToken, "", "", nil); delErr == nil {
				deletedKeys++
			}
		}
	}

	if groups, err := platform.Upstream[[]struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		CreatedAt string `json:"created_at"`
	}](ctx, s.Upstream, "GET", "/admin/groups/all", adminToken, "", "", nil); err == nil {
		for _, g := range groups {
			if !isExpiredOrphanProbeGroup(g.Name, g.CreatedAt, now) {
				continue
			}
			if _, delErr := platform.Upstream[struct{}](ctx, s.Upstream, "DELETE", fmt.Sprintf("/admin/groups/%d", g.ID), adminToken, "", "", nil); delErr == nil {
				deletedGroups++
			}
		}
	}
	return deletedKeys, deletedGroups
}

func isExpiredOrphanProbeKey(name, expiresAt, createdAt string, now time.Time) bool {
	if !strings.HasPrefix(name, ephemeralProbeKeyPrefix) {
		return false
	}
	if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(expiresAt)); err == nil {
		return !ts.After(now)
	}
	if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(createdAt)); err == nil {
		return now.Sub(ts) >= orphanProbeTTL
	}
	return false
}

func isExpiredOrphanProbeGroup(name, createdAt string, now time.Time) bool {
	if !strings.HasPrefix(name, ephemeralProbeGroupPrefix) {
		return false
	}
	if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(createdAt)); err == nil {
		return now.Sub(ts) >= orphanProbeTTL
	}
	return false
}
