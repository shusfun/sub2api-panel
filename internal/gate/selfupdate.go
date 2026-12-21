package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/selfupdate"
)

const (
	updateCooldown = 10 * time.Minute
	maxReleaseSize = 256 << 20
)

type updater struct {
	mu       sync.Mutex
	status   *fleetproto.SelfUpdateStatus
	running  *updateRun
	failedAt time.Time
}

type updateRun struct {
	version string
	done    chan struct{}
	err     error
}

func (a *Agent) updateStatus() *fleetproto.SelfUpdateStatus {
	a.up.mu.Lock()
	defer a.up.mu.Unlock()
	if a.up.status == nil {
		return nil
	}
	cp := *a.up.status
	return &cp
}

func (a *Agent) setUpdateStatus(st *fleetproto.SelfUpdateStatus) {
	a.up.mu.Lock()
	a.up.status = st
	a.up.mu.Unlock()
}

// TriggerSelfUpdate starts a manual self-update to rel using the existing
// mirror/center fallback download, digest verification, and atomic replace flow.
func (a *Agent) TriggerSelfUpdate(ctx context.Context, rel fleetproto.ReleaseTarget) error {
	_, err := a.startSelfUpdate(ctx, rel, true)
	return err
}

func (a *Agent) followCenterRelease(ctx context.Context, rel *fleetproto.ReleaseTarget) {
	if rel == nil || rel.Version == "" || rel.Version == a.version {
		a.up.mu.Lock()
		if a.up.running == nil {
			a.up.status = nil
		}
		a.up.mu.Unlock()
		return
	}
	_, _ = a.startSelfUpdate(ctx, *rel, false)
}

func (a *Agent) startSelfUpdate(ctx context.Context, rel fleetproto.ReleaseTarget, manual bool) (*updateRun, error) {
	a.up.mu.Lock()
	defer a.up.mu.Unlock()
	if r := a.up.running; r != nil {
		if r.version != rel.Version {
			return nil, fmt.Errorf("update to %s already in progress", r.version)
		}
		return r, nil
	}
	if !manual && !a.up.failedAt.IsZero() && a.nowFn().Sub(a.up.failedAt) < updateCooldown {
		return nil, nil
	}
	r := &updateRun{version: rel.Version, done: make(chan struct{})}
	a.up.running = r
	go func() {
		r.err = a.runSelfUpdate(ctx, rel)
		a.up.mu.Lock()
		a.up.running = nil
		if r.err != nil {
			a.up.failedAt = a.nowFn()
		} else {
			a.up.failedAt = time.Time{}
		}
		a.up.mu.Unlock()
		close(r.done)
	}()
	return r, nil
}

func (a *Agent) runSelfUpdate(ctx context.Context, rel fleetproto.ReleaseTarget) error {
	fail := func(msg string) error {
		a.setUpdateStatus(&fleetproto.SelfUpdateStatus{
			Version: rel.Version,
			State:   "failed",
			Error:   msg,
			At:      a.nowFn().UTC(),
		})
		return errors.New(msg)
	}
	if !selfupdate.SafeVersion(rel.Version) {
		return fail("invalid release version")
	}
	updateDir := filepath.Join(a.paths.DataDir, "update")
	if err := os.MkdirAll(updateDir, 0o700); err != nil {
		return fail(err.Error())
	}
	binPath := filepath.Join(updateDir, "sub2api-panel-"+rel.Version+".bin")
	defer os.Remove(binPath)

	a.setUpdateStatus(&fleetproto.SelfUpdateStatus{Version: rel.Version, State: "downloading", At: a.nowFn().UTC()})
	var binSHA string
	var reasons []string
	if len(rel.URLs) > 0 && isLowerHex64(rel.SHA256) {
		sum, err := a.downloadFromMirrors(ctx, rel, updateDir, binPath)
		if err != nil {
			reasons = append(reasons, err.Error())
		} else {
			binSHA = sum
		}
	}
	if binSHA == "" {
		if !isLowerHex64(rel.CenterSHA256) || rel.CenterSize < 0 || rel.CenterSize > maxReleaseSize {
			reasons = append(reasons, "center fallback digest unavailable")
		} else if err := a.downloadFromCenter(ctx, rel, binPath); err != nil {
			reasons = append(reasons, err.Error())
		} else {
			binSHA = strings.ToLower(rel.CenterSHA256)
		}
	}
	if binSHA == "" {
		return fail(strings.Join(reasons, "; "))
	}
	a.setUpdateStatus(&fleetproto.SelfUpdateStatus{Version: rel.Version, State: "replacing", At: a.nowFn().UTC()})
	if err := a.CheckExecutionLease(ctx); err != nil {
		return fail(err.Error())
	}
	if a.ReplaceFn != nil {
		if err := a.ReplaceFn(ctx, rel.Version, binSHA, binPath); err != nil {
			return fail(err.Error())
		}
	} else {
		exe, err := os.Executable()
		if err != nil {
			return fail(err.Error())
		}
		if err := selfupdate.AtomicReplaceBinary(exe, binPath, binSHA); err != nil {
			return fail(err.Error())
		}
	}
	a.setUpdateStatus(nil)
	return nil
}

func (a *Agent) downloadFromMirrors(ctx context.Context, rel fleetproto.ReleaseTarget, dir, binPath string) (string, error) {
	pkgPath := filepath.Join(dir, "sub2api-panel-"+rel.Version+".tar.gz")
	defer os.Remove(pkgPath)
	err := selfupdate.Download(ctx, selfupdate.DownloadRequest{
		URLs:    rel.URLs,
		Dest:    pkgPath,
		SHA256:  rel.SHA256,
		MaxSize: maxReleaseSize,
		HTTP:    a.ExternalHTTP,
		OnProgress: func(p selfupdate.Progress) {
			a.setUpdateStatus(&fleetproto.SelfUpdateStatus{
				Version: rel.Version,
				State:   "downloading",
				Done:    p.Done,
				Total:   p.Total,
				Speed:   p.Speed,
				Source:  p.Source,
				At:      a.nowFn().UTC(),
			})
		},
	})
	if err != nil {
		return "", err
	}
	pkgBytes, err := os.ReadFile(pkgPath)
	if err != nil {
		return "", err
	}
	files, err := ghrelease.VerifiedPackage(pkgBytes, "sub2api-panel")
	if err != nil {
		return "", err
	}
	bin := files["sub2api-panel"]
	sum := sha256.Sum256(bin)
	if err := os.WriteFile(binPath, bin, 0o700); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum[:]), nil
}

func (a *Agent) downloadFromCenter(ctx context.Context, rel fleetproto.ReleaseTarget, binPath string) error {
	resp, err := a.center.DownloadStream(ctx, "/gate/release/"+rel.Version)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return parseCenterError(resp)
	}
	f, err := os.OpenFile(binPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxReleaseSize+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxReleaseSize || (rel.CenterSize > 0 && n != rel.CenterSize) {
		return errors.New("center binary size mismatch")
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(rel.CenterSHA256) {
		return errors.New("center binary sha256 mismatch")
	}
	return nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
