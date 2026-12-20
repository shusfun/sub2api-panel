package observe

import (
	"strings"
	"time"
)

const (
	ephemeralProbeKeyPrefix   = "panel-ephemeral-probe-"
	ephemeralProbeGroupPrefix = "panel-probe-acc-"
	orphanProbeTTL            = 20 * time.Minute
)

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
