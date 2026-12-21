package exec

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
)

const (
	// EnvMaxDBRollbackTimeout optionally lowers (never raises) the upper bound
	// for DB rollback timeouts issued by center via max_db_rollback_timeout_sec
	// (Go duration string, e.g. "30m").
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

type rollbackMaxCapContextKey struct{}

func withRollbackMaxCap(ctx context.Context, capDur time.Duration) context.Context {
	if capDur <= 0 {
		return ctx
	}
	return context.WithValue(ctx, rollbackMaxCapContextKey{}, capDur)
}

func rollbackMaxCapFromContext(ctx context.Context) (time.Duration, bool) {
	if ctx == nil {
		return 0, false
	}
	d, ok := ctx.Value(rollbackMaxCapContextKey{}).(time.Duration)
	if !ok || d <= 0 {
		return 0, false
	}
	return d, true
}

// DeriveRollbackMaxCap computes the effective upper bound for DB rollback timeout
// from the center-issued payload cap and optional local override. When localCap
// is unset (<= 0), payloadCap is used directly; otherwise the smaller value wins
// so Gate can only lower (never exceed) the budget covered by center's ExpiresAt.
func DeriveRollbackMaxCap(payloadCap, localCap time.Duration) time.Duration {
	if payloadCap <= 0 {
		if localCap > 0 {
			return localCap
		}
		return fleetproto.DefaultMaxDBRollbackTimeout
	}
	if localCap > 0 && localCap < payloadCap {
		return localCap
	}
	return payloadCap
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
				log.Warn("ignoring invalid GATE_UPGRADE_MAX_ROLLBACK_TIMEOUT; no local override applied", "value", raw)
			}
		}
	}
	return 0
}

func (r *HostUpgradeRunner) loadBackupManifest(backupRef string) (string, backupManifest, error) {
	if !validBackupRef(backupRef) {
		return "", backupManifest{}, newUpgradeError(errCodeInvalidInput, "invalid backup reference", false, errors.New("invalid ref"))
	}
	dir := filepath.Join(r.backupRoot, backupRef)
	manifestRaw, err := r.ufs.ReadFile(filepath.Join(dir, backupManifestFile))
	if err != nil {
		return "", backupManifest{}, newUpgradeError(errCodeUpgradeRollbackFailed, "backup manifest not found", false, err)
	}
	var m backupManifest
	if err := json.Unmarshal(manifestRaw, &m); err != nil {
		return "", backupManifest{}, newUpgradeError(errCodeUpgradeRollbackFailed, "backup manifest corrupted", false, err)
	}
	return dir, m, nil
}

func (r *HostUpgradeRunner) backupDumpSize(dir string, m backupManifest) int64 {
	if m.DBBackupSizeBytes > 0 {
		return m.DBBackupSizeBytes
	}
	if m.DBBackupFile == "" {
		return 0
	}
	if st, err := r.ufs.Stat(filepath.Join(dir, m.DBBackupFile)); err == nil && !st.IsDir() {
		return st.Size()
	}
	return 0
}

func (r *HostUpgradeRunner) effectiveMaxDBRollbackTimeout(ctx context.Context) time.Duration {
	payloadCap, _ := rollbackMaxCapFromContext(ctx)
	return DeriveRollbackMaxCap(payloadCap, r.maxDBRollbackTimeout)
}

// PlanRollbackTimeout determines whether rolling back backupRef requires a
// database restore and returns the corresponding timeout budget.
func (r *HostUpgradeRunner) PlanRollbackTimeout(ctx context.Context, deploy DeploymentInfo, backupRef string) (time.Duration, bool) {
	dir, m, err := r.loadBackupManifest(backupRef)
	if err != nil || m.DBBackupFile == "" || m.PreMigrationID == "" {
		return DefaultAppRollbackTimeout, false
	}
	probeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), migrationProbeWindow)
	defer cancel()
	curMigration := r.readMigrationState(probeCtx, deploy, m)
	if curMigration == "" || curMigration == m.PreMigrationID {
		return DefaultAppRollbackTimeout, false
	}
	return DeriveDBRollbackTimeout(r.backupDumpSize(dir, m), r.effectiveMaxDBRollbackTimeout(ctx)), true
}

func planRollbackTimeout(ctx context.Context, runner UpgradeRunner, deploy DeploymentInfo, backupRef string) time.Duration {
	if p, ok := runner.(RollbackTimeoutPlanner); ok {
		if d, _ := p.PlanRollbackTimeout(ctx, deploy, backupRef); d > 0 {
			return d
		}
	}
	return DefaultAppRollbackTimeout
}

func hasHealthyStep(steps []UpgradeStepResult) bool {
	for _, s := range steps {
		if s.Step == "health_wait" && s.Status == "ok" {
			return true
		}
	}
	return false
}

func runRollbackWithOptionalOutcome(ctx context.Context, runner UpgradeRunner, deploy DeploymentInfo, backupRef string) (RollbackOutcome, error) {
	if rr, ok := runner.(RollbackReporter); ok {
		return rr.RollbackWithOutcome(ctx, deploy, backupRef)
	}
	return RollbackOutcome{}, runner.Rollback(ctx, deploy, backupRef)
}

func isLowerHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func validBackupRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" || len(ref) > 256 {
		return false
	}
	if strings.Contains(ref, "..") || strings.ContainsAny(ref, "/\\\r\n\x00") {
		return false
	}
	return true
}
