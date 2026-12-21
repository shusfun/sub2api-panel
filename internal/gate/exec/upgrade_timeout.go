package exec

import (
	"log/slog"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	// EnvMaxDBRollbackTimeout overrides the default upper bound for DB rollback
	// timeouts on this Gate host (Go duration string, e.g. "90m" or "2h").
	EnvMaxDBRollbackTimeout = "GATE_UPGRADE_MAX_ROLLBACK_TIMEOUT"

	// DefaultAppRollbackTimeout is the short timeout for app/config-only rollbacks.
	DefaultAppRollbackTimeout = fleetproto.DefaultAppRollbackTimeout

	// DefaultDBRollbackBaseTimeout covers stop, connection termination, app/config
	// restore, start, and health verification around a database restore.
	DefaultDBRollbackBaseTimeout = 5 * time.Minute

	// DefaultDBRollbackPerGiB scales DB rollback timeout by compressed (-Fc) dump size.
	// Real PG18 snapshot (~6.8 GiB) compresses to ~0.58 GiB (-Fc); full plain-SQL
	// restore took ~543s (~9m), so 20m/GiB + 5m base gives ~16.6m (~1.8x headroom).
	DefaultDBRollbackPerGiB = 20 * time.Minute

	dbBackupFilename     = "db.dump"
	dbBackupFormatCustom = "custom"
	dbCleanupTimeout     = 15 * time.Second
	migrationProbeWindow = 15 * time.Second
)

// DeriveDBRollbackTimeout computes the timeout for a rollback that restores a
// custom-format (-Fc) database dump of sizeBytes, bounded by the configured floor
// and maxCap (defaulting to fleetproto.DefaultMaxDBRollbackTimeout).
func DeriveDBRollbackTimeout(sizeBytes int64, maxCap time.Duration) time.Duration {
	if maxCap <= 0 {
		maxCap = fleetproto.DefaultMaxDBRollbackTimeout
	}
	floor := fleetproto.DefaultMinDBRollbackTimeout
	if floor > maxCap {
		floor = maxCap
	}
	if sizeBytes <= 0 {
		return floor
	}
	const giB = int64(1 << 30)
	const perGiBSec = int64(DefaultDBRollbackPerGiB / time.Second)

	wholeGiB := sizeBytes / giB
	remBytes := sizeBytes % giB

	if wholeGiB > int64(maxCap/DefaultDBRollbackPerGiB) {
		return maxCap
	}
	total := DefaultDBRollbackBaseTimeout + time.Duration(wholeGiB)*DefaultDBRollbackPerGiB
	if remBytes > 0 {
		// remBytes < 1<<30 and perGiBSec == 1200, so product fits well within int64.
		extraSec := (remBytes * perGiBSec) / giB
		total += time.Duration(extraSec) * time.Second
	}
	if total < floor {
		return floor
	}
	if total > maxCap || total < 0 {
		return maxCap
	}
	return total
}

func resolveMaxDBRollbackTimeout(explicit time.Duration, getenv func(string) string, log *slog.Logger) time.Duration {
	if explicit > 0 {
		return explicit
	}
	if getenv != nil {
		if raw := strings.TrimSpace(getenv(EnvMaxDBRollbackTimeout)); raw != "" {
			d, err := time.ParseDuration(raw)
			if err == nil && d > 0 {
				return d
			}
			if log != nil {
				log.Warn("ignoring invalid GATE_UPGRADE_MAX_ROLLBACK_TIMEOUT; using default", "value", raw)
			}
		}
	}
	return fleetproto.DefaultMaxDBRollbackTimeout
}
