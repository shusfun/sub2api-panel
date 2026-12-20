// Package ghrelease queries GitHub Releases for official version metadata,
// SHA-256 digests, and mirror-accelerated download URLs.
// Digests are sourced exclusively from the GitHub API; mirrors only accelerate
// transfer and callers must always verify downloaded bytes against the digest.
package ghrelease

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"sub2api-panel/internal/platform"
)

// Asset describes a single release asset file.
type Asset struct {
	Name      string `json:"name"`
	State     string `json:"state"`
	URL       string `json:"browser_download_url"`
	Digest    string `json:"digest"` // "sha256:<hex>"
	Size      int64  `json:"size"`
	Downloads int64  `json:"download_count"`
}

// SHA256 returns the lowercase 64-char hex digest if present and valid.
func (a Asset) SHA256() string {
	if !strings.HasPrefix(a.Digest, "sha256:") {
		return ""
	}
	d := strings.TrimPrefix(a.Digest, "sha256:")
	if raw, err := hex.DecodeString(d); err == nil && len(raw) == 32 {
		return strings.ToLower(d)
	}
	return ""
}

// Release describes a GitHub Release record.
type Release struct {
	Tag        string    `json:"tag_name"`
	Name       string    `json:"name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"`
	Body       string    `json:"body"`
	HTMLURL    string    `json:"html_url"`
	Assets     []Asset   `json:"assets"`
}

// Asset finds an asset by filename.
func (r Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Source kinds: direct GitHub or HTTPS mirror prefix.
const (
	SourceDirect = "direct"
	SourceMirror = "mirror"
)

// Source represents an ordered GitHub download source.
type Source struct {
	Kind   string `json:"kind"`
	Prefix string `json:"prefix,omitempty"`
}

// URL expands raw using this source; returns empty if unsupported.
func (s Source) URL(raw string) string {
	switch s.Kind {
	case SourceDirect:
		return raw
	case SourceMirror:
		return s.Prefix + raw
	default:
		return ""
	}
}

// ValidPrefix validates an HTTPS mirror prefix ending in '/'.
func ValidPrefix(v string) bool {
	if len(v) > 200 || !strings.HasSuffix(v, "/") || strings.ContainsAny(v, " \t\r\n") {
		return false
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// Mirrors returns default GitHub acceleration mirrors (overridable via
// PANEL_GITHUB_MIRRORS=off or comma-separated hostnames).
func Mirrors() []string {
	raw := strings.TrimSpace(os.Getenv("PANEL_GITHUB_MIRRORS"))
	if raw == "off" {
		return nil
	}
	hosts := []string{"gh-proxy.com", "ghfast.top", "ghproxy.net", "gh.llkk.cc"}
	if raw != "" {
		hosts = strings.Split(raw, ",")
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if validHost(h) {
			out = append(out, "https://"+h)
		}
	}
	return out
}

// DefaultSources returns direct GitHub followed by configured mirrors.
func DefaultSources() []Source {
	out := []Source{{Kind: SourceDirect}}
	for _, m := range Mirrors() {
		out = append(out, Source{Kind: SourceMirror, Prefix: m + "/"})
	}
	return out
}

func validHost(h string) bool {
	if h == "" || len(h) > 253 || strings.HasPrefix(h, "-") {
		return false
	}
	for _, r := range h {
		if !(r == '.' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return strings.Contains(h, ".")
}

var (
	// ErrNotFound indicates the repository or release tag does not exist.
	ErrNotFound = errors.New("github release not found")
	// ErrRateLimited indicates GitHub API rate limiting (HTTP 403 / 429).
	ErrRateLimited = errors.New("github api rate limited")
)

// Client accesses the GitHub Releases API through a public-only HTTP client by default.
type Client struct {
	HTTP    *http.Client
	API     string
	Host    string
	Mirrors []string
	Sources []Source
	MaxBody int64
}

func (c Client) maxBody() int64 {
	if c.MaxBody > 0 {
		return c.MaxBody
	}
	return 16 << 20
}

func (c Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return platform.NewPublicHTTPClient(30*time.Second, 5)
}

func (c Client) api() string {
	if c.API != "" {
		return strings.TrimRight(c.API, "/")
	}
	return "https://api.github.com"
}

// Tag fetches a single release by tag name.
func (c Client) Tag(ctx context.Context, repo, tag string) (Release, error) {
	var out Release
	err := c.getJSON(ctx, fmt.Sprintf("%s/repos/%s/releases/tags/%s", c.api(), repo, url.PathEscape(tag)), &out)
	return out, err
}

// Latest fetches the latest non-draft, non-prerelease release.
func (c Client) Latest(ctx context.Context, repo string) (Release, error) {
	var out Release
	err := c.getJSON(ctx, fmt.Sprintf("%s/repos/%s/releases/latest", c.api(), repo), &out)
	return out, err
}

// List fetches up to perPage releases from page 1.
func (c Client) List(ctx context.Context, repo string, perPage int) ([]Release, error) {
	if perPage <= 0 || perPage > 100 {
		perPage = 30
	}
	var out []Release
	err := c.getJSON(ctx, fmt.Sprintf("%s/repos/%s/releases?per_page=%d", c.api(), repo, perPage), &out)
	return out, err
}

// URLs returns ordered download candidate URLs for raw, ensuring raw belongs
// to the allowed HTTPS download host.
func (c Client) URLs(raw string) ([]string, error) {
	if err := c.Allowed(raw); err != nil {
		return nil, err
	}
	if len(c.Sources) > 0 {
		out := make([]string, 0, len(c.Sources))
		for _, s := range c.Sources {
			if u := s.URL(raw); u != "" {
				out = append(out, u)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	out := []string{raw}
	for _, m := range c.Mirrors {
		m = strings.TrimRight(strings.TrimSpace(m), "/") + "/"
		if ValidPrefix(m) {
			out = append(out, m+raw)
		}
	}
	return out, nil
}

// Allowed verifies raw is an HTTPS URL targeting the expected GitHub host.
func (c Client) Allowed(raw string) error {
	host := c.Host
	if host == "" {
		host = "github.com"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != host || u.User != nil {
		return fmt.Errorf("download url must be https on %s", host)
	}
	return nil
}

func (c Client) getJSON(ctx context.Context, target string, out any) error {
	limit := c.maxBody()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "sub2api-panel")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("github api request failed: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusForbidden, http.StatusTooManyRequests:
		return fmt.Errorf("%w (http %d)", ErrRateLimited, resp.StatusCode)
	default:
		return fmt.Errorf("github api returned http %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("read github api response: %w", err)
	}
	if int64(len(raw)) > limit {
		return errors.New("github api response exceeds limit")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid github api json: %w", err)
	}
	return nil
}
