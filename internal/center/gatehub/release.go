package gatehub

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"sync"

	"sub2api-panel/internal/platform"
)

var selfBinCache struct {
	once sync.Once
	path string
	sha  string
	err  error
}

func selfExecutableDigest() (string, string, error) {
	selfBinCache.once.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			selfBinCache.err = err
			return
		}
		f, err := os.Open(exe)
		if err != nil {
			selfBinCache.err = err
			return
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			selfBinCache.err = err
			return
		}
		selfBinCache.path = exe
		selfBinCache.sha = hex.EncodeToString(h.Sum(nil))
	})
	return selfBinCache.path, selfBinCache.sha, selfBinCache.err
}

// HandleRelease serves the running center executable for Gate self-update fallback
// when version matches the center build version.
func (h *Hub) HandleRelease(w http.ResponseWriter, r *http.Request) {
	want := r.PathValue("version")
	if want == "" || want != h.version {
		platform.WriteError(w, r, platform.Fail(http.StatusNotFound, "release_unavailable"))
		return
	}
	path, sum, err := selfExecutableDigest()
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "release_unavailable"))
		return
	}
	f, err := os.Open(path)
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "release_unavailable"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "release_unavailable"))
		return
	}
	w.Header().Set("X-Release-SHA256", sum)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "sub2api-panel", st.ModTime(), f)
}
