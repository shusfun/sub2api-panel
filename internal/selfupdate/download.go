// Package selfupdate implements verified release download, checksum validation,
// mirror fallback, and atomic binary replacement for Gate and center binaries.
package selfupdate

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
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
)

// Progress reports streaming download progress.
type Progress struct {
	Done   int64  `json:"done"`
	Total  int64  `json:"total"`
	Speed  int64  `json:"speed"`
	Source string `json:"source"`
}

// DownloadRequest configures a verified, resumable multi-source download.
type DownloadRequest struct {
	URLs       []string
	Dest       string
	SHA256     string
	MaxSize    int64
	HTTP       *http.Client
	Headers    map[string]string
	IdleTimout time.Duration
	OnProgress func(Progress)
}

const (
	defaultMaxDownloadSize = 256 << 20
	defaultIdleTimeout     = 45 * time.Second
)

// Download tries URLs in order, streaming into Dest+".part" with Range resume
// support, enforcing MaxSize and IdleTimout, and verifying SHA256 before moving
// into place. Any checksum mismatch discards the partial file and fails closed.
func Download(ctx context.Context, req DownloadRequest) error {
	want := strings.ToLower(strings.TrimSpace(req.SHA256))
	if !isLowerHex64(want) {
		return errors.New("valid sha256 digest required")
	}
	if len(req.URLs) == 0 {
		return errors.New("no download urls provided")
	}
	maxSize := req.MaxSize
	if maxSize <= 0 {
		maxSize = defaultMaxDownloadSize
	}
	idle := req.IdleTimout
	if idle <= 0 {
		idle = defaultIdleTimeout
	}
	client := req.HTTP
	if client == nil {
		client = platform.NewPublicHTTPClient(0, 5)
	}
	if err := os.MkdirAll(filepath.Dir(req.Dest), 0o700); err != nil {
		return err
	}
	partPath := req.Dest + ".part"
	var errs []error
	for _, rawURL := range req.URLs {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := downloadOne(ctx, client, rawURL, partPath, want, maxSize, idle, req.Headers, req.OnProgress)
		if err == nil {
			if err := os.Rename(partPath, req.Dest); err != nil {
				return err
			}
			return nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", rawURL, err))
	}
	return errors.Join(errs...)
}

func downloadOne(ctx context.Context, client *http.Client, rawURL, partPath, wantSHA string, maxSize int64, idle time.Duration, headers map[string]string, onProgress func(Progress)) error {
	var offset int64
	if st, err := os.Stat(partPath); err == nil && st.Mode().IsRegular() {
		if st.Size() > maxSize {
			_ = os.Remove(partPath)
		} else {
			offset = st.Size()
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	var total int64
	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0
		flags |= os.O_TRUNC
		if resp.ContentLength > 0 {
			total = resp.ContentLength
		}
	case http.StatusPartialContent:
		flags |= os.O_APPEND
		total = parseTotalFromContentRange(resp.Header.Get("Content-Range"))
	case http.StatusRequestedRangeNotSatisfiable:
		if offset > 0 {
			if sum, err := fileSHA256(partPath); err == nil && sum == wantSHA {
				return nil
			}
			_ = os.Remove(partPath)
		}
		return errors.New("range not satisfiable")
	default:
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	if total > maxSize {
		return errors.New("remote file exceeds max size")
	}

	f, err := os.OpenFile(partPath, flags, 0o600)
	if err != nil {
		return err
	}
	written, copyErr := copyWithIdle(ctx, f, resp.Body, offset, total, maxSize, idle, rawURL, onProgress)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written > maxSize {
		_ = os.Remove(partPath)
		return errors.New("downloaded file exceeds max size")
	}
	sum, err := fileSHA256(partPath)
	if err != nil {
		return err
	}
	if sum != wantSHA {
		_ = os.Remove(partPath)
		return errors.New("sha256 checksum mismatch")
	}
	return nil
}

func copyWithIdle(ctx context.Context, dst io.Writer, src io.Reader, offset, total, maxSize int64, idle time.Duration, source string, onProgress func(Progress)) (int64, error) {
	buf := make([]byte, 64<<10)
	done := offset
	started := time.Now()
	lastRead := time.Now()
	lastReport := time.Time{}
	for {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		if time.Since(lastRead) > idle {
			return done, errors.New("download stalled")
		}
		n, err := src.Read(buf)
		if n > 0 {
			lastRead = time.Now()
			done += int64(n)
			if done > maxSize {
				return done, errors.New("download exceeds max size")
			}
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return done, werr
			}
			if onProgress != nil && time.Since(lastReport) >= 500*time.Millisecond {
				elapsed := time.Since(started).Seconds()
				var speed int64
				if elapsed > 0 {
					speed = int64(float64(done-offset) / elapsed)
				}
				onProgress(Progress{Done: done, Total: total, Speed: speed, Source: source})
				lastReport = time.Now()
			}
		}
		if err == io.EOF {
			if onProgress != nil {
				elapsed := time.Since(started).Seconds()
				var speed int64
				if elapsed > 0 {
					speed = int64(float64(done-offset) / elapsed)
				}
				onProgress(Progress{Done: done, Total: total, Speed: speed, Source: source})
			}
			return done, nil
		}
		if err != nil {
			return done, err
		}
	}
}

func parseTotalFromContentRange(header string) int64 {
	_, after, ok := strings.Cut(header, "/")
	if !ok || after == "*" {
		return 0
	}
	v, err := strconv.ParseInt(strings.TrimSpace(after), 10, 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
