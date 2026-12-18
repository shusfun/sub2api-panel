package panelupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifiedAssetDigestAndSize(t *testing.T) {
	content := []byte(`{"version":"0.1.0-rc.18","tag":"v0.1.0-rc.18","upgrade_from":["0.1.0-rc.17"],"migration":"none","binary_rollback":true}`)
	sum := sha256.Sum256(content)
	validDigest := fmt.Sprintf("sha256:%x", sum)

	makeRelease := func(size int64, digest string) release {
		return release{
			Tag:        "v0.1.0-rc.18",
			Immutable:  true,
			Prerelease: true,
			Assets: []asset{
				{Name: manifestName, Size: size, Digest: digest},
			},
		}
	}

	t.Run("valid digest passes", func(t *testing.T) {
		dir := t.TempDir()
		src := releaseSource{
			request: func(_ context.Context, _ string) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(content))}, nil
			},
		}
		path, err := src.verifiedAsset(t.Context(), makeRelease(int64(len(content)), validDigest), manifestName, dir, maxManifest)
		if err != nil {
			t.Fatalf("expected valid digest to pass, got: %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, content) {
			t.Fatalf("downloaded file mismatch: err=%v", err)
		}
	})

	t.Run("tampered body rejected and cleaned up", func(t *testing.T) {
		dir := t.TempDir()
		tampered := append([]byte(nil), content...)
		tampered[len(tampered)-2] ^= 1
		src := releaseSource{
			request: func(_ context.Context, _ string) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(tampered))}, nil
			},
		}
		if _, err := src.verifiedAsset(t.Context(), makeRelease(int64(len(content)), validDigest), manifestName, dir, maxManifest); err == nil {
			t.Fatal("expected tampered body to fail")
		}
		if _, err := os.Stat(filepath.Join(dir, manifestName)); !os.IsNotExist(err) {
			t.Fatalf("tampered file was not removed: %v", err)
		}
	})

	t.Run("size mismatch rejected and cleaned up", func(t *testing.T) {
		dir := t.TempDir()
		src := releaseSource{
			request: func(_ context.Context, _ string) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(content[:len(content)-1]))}, nil
			},
		}
		if _, err := src.verifiedAsset(t.Context(), makeRelease(int64(len(content)), validDigest), manifestName, dir, maxManifest); err == nil {
			t.Fatal("expected size mismatch to fail")
		}
		if _, err := os.Stat(filepath.Join(dir, manifestName)); !os.IsNotExist(err) {
			t.Fatalf("partial file was not removed: %v", err)
		}
	})

	t.Run("missing or malformed digest marks release unverified", func(t *testing.T) {
		for _, badDigest := range []string{"", "md5:1234", "sha256:short", "sha256:" + strings.Repeat("z", 64)} {
			rel := release{
				Tag:        "v0.1.0-rc.18",
				Immutable:  true,
				Prerelease: true,
				Assets: []asset{
					{Name: manifestName, Size: int64(len(content)), Digest: badDigest},
					{Name: checksumsName, Size: 64, Digest: validDigest},
					{Name: archiveName("0.1.0-rc.18"), Size: 1024, Digest: validDigest},
				},
			}
			body, err := json.Marshal([]release{rel})
			if err != nil {
				t.Fatal(err)
			}
			src := releaseSource{
				request: func(_ context.Context, _ string) (*http.Response, error) {
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
				},
			}
			cand, err := src.find(t.Context(), t.TempDir(), "0.1.0-rc.17", "rc", "")
			if err != nil || cand == nil || cand.info.Availability != "unverified" {
				t.Fatalf("digest %q: expected unverified candidate, got cand=%+v err=%v", badDigest, cand, err)
			}
		}
	})
}

func TestLiveGitHubReleaseFindAnonymous(t *testing.T) {
	if os.Getenv("PANEL_LIVE_RELEASE_TEST") != "1" {
		t.Skip("set PANEL_LIVE_RELEASE_TEST=1 to run live GitHub anonymous verification")
	}
	cand, err := githubSource().find(t.Context(), t.TempDir(), "0.1.0-rc.17", "rc", "")
	if err != nil {
		t.Fatalf("live anonymous find failed: %v", err)
	}
	if cand == nil || cand.info.Availability != "ready" {
		t.Fatalf("expected ready candidate, got: %+v", cand)
	}
	t.Logf("verified live release %s (availability=%s, url=%s)", cand.info.Version, cand.info.Availability, cand.info.URL)
}
