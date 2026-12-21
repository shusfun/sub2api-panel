// Package gate implements the site-side Gate agent: pairing with the center,
// Ed25519 challenge-response authentication, delta heartbeats, long-poll command
// dispatch with signature/expiry/idempotency verification, revocation, and self-update.
package gate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"sub2api-panel/internal/fleetproto"
)

// Paths locates Gate's persistent files inside its private data directory.
type Paths struct {
	DataDir string // root Gate data directory (0700)
	Config  string // device identity, keys, and center URL (0600)
	State   string // persistent idempotency & sync state (0600)
	Revoked string // durable fail-closed revocation marker (0600)
}

// DefaultPaths returns standard file paths under dataDir.
func DefaultPaths(dataDir string) Paths {
	clean := filepath.Clean(dataDir)
	return Paths{
		DataDir: clean,
		Config:  filepath.Join(clean, "agent.json"),
		State:   filepath.Join(clean, "state.json"),
		Revoked: filepath.Join(clean, ".revoked"),
	}
}

// Config stores Gate's device identity and center connection metadata with mode 0600.
type Config struct {
	Center                  string   `json:"center"`
	DeviceID                string   `json:"device_id"`
	SiteKey                 string   `json:"site_key"`
	PrivateKey              string   `json:"private_key"`                  // base64 Ed25519 private key
	CommandPublicKey        string   `json:"command_public_key,omitempty"` // base64 center command signing pubkey
	CommandKeyID            string   `json:"command_key_id,omitempty"`
	CAFile                  string   `json:"ca_file,omitempty"`
	SiteAdminKeyFile        string   `json:"site_admin_key_file,omitempty"`
	SiteOfficialURL         string   `json:"site_official_url,omitempty"`
	SiteOfficialPort        int      `json:"site_official_port,omitempty"`
	OfficialDatabaseURL     string   `json:"official_database_url,omitempty"`
	OfficialDatabaseURLFile string   `json:"official_database_url_file,omitempty"`
	SiteOnePanelDB          string   `json:"site_onepanel_db,omitempty"`
	SiteOnePanelAppsDir     string   `json:"site_onepanel_apps_dir,omitempty"`
	SiteComposeDirs         []string `json:"site_compose_dirs,omitempty"`
	SiteSystemdUnits        []string `json:"site_systemd_units,omitempty"`
}

// LoadConfig reads and validates Gate's identity config.
func LoadConfig(path string) (Config, error) {
	if _, err := os.Stat(path + ".pairing"); err == nil {
		return Config{}, errors.New("device pairing is incomplete; retry pairing before starting gate")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	var c Config
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, err
	}
	if err := fleetproto.ValidateCenterURL(c.Center); err != nil {
		return c, err
	}
	priv, err := base64.StdEncoding.DecodeString(c.PrivateKey)
	if c.DeviceID == "" || c.SiteKey == "" || err != nil || len(priv) != ed25519.PrivateKeySize {
		return c, errors.New("device configuration incomplete; pair again")
	}
	if c.CommandPublicKey != "" {
		pub, err := base64.StdEncoding.DecodeString(c.CommandPublicKey)
		if err != nil || len(pub) != ed25519.PublicKeySize {
			return c, errors.New("invalid command public key in config")
		}
	}
	c.Center = strings.TrimRight(c.Center, "/")
	return c, nil
}

// SaveConfig atomically writes Gate config with strict 0600 permissions.
func SaveConfig(path string, c Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

func newHTTPClient(c Config, timeout time.Duration) (*http.Client, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if c.CAFile != "" {
		pemData, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, errors.New("ca_file has no valid certificates")
		}
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// PairOptions carries optional site metadata sent during initial pairing.
type PairOptions struct {
	Name           string
	SiteName       string
	Domain         string
	Region         string
	Tags           []string
	DeployMode     string
	Sub2APIVersion string
	Version        string
	CAFile         string
	Replace        bool
	HTTPClient     *http.Client
}

// Pair generates a fresh Ed25519 device keypair, registers it with center using
// a one-time pairing token, and persists Config with 0600 permissions.
func Pair(ctx context.Context, p Paths, center, token string, opts PairOptions) error {
	center = strings.TrimRight(strings.TrimSpace(center), "/")
	if err := fleetproto.ValidateCenterURL(center); err != nil {
		return err
	}
	marker := p.Config + ".pairing"
	if _, err := os.Stat(marker); err == nil && !opts.Replace {
		return errors.New("device pairing is incomplete; retry pairing before starting gate")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(p.Config); err == nil && !opts.Replace {
		return nil
	}

	name := strings.TrimSpace(opts.Name)
	hostname, _ := os.Hostname()
	if name == "" {
		name = hostname
	}
	if name == "" {
		name = "gate"
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	cfg := Config{
		Center:     center,
		PrivateKey: base64.StdEncoding.EncodeToString(priv),
		CAFile:     opts.CAFile,
	}
	client := opts.HTTPClient
	if client == nil {
		client, err = newHTTPClient(cfg, 15*time.Second)
		if err != nil {
			return err
		}
	}
	pairReq := fleetproto.PairRequest{
		Token:          strings.TrimSpace(token),
		PublicKey:      base64.StdEncoding.EncodeToString(pub),
		Name:           name,
		SiteName:       strings.TrimSpace(opts.SiteName),
		Domain:         strings.TrimSpace(opts.Domain),
		Region:         strings.TrimSpace(opts.Region),
		Tags:           opts.Tags,
		DeployMode:     strings.TrimSpace(opts.DeployMode),
		Sub2APIVersion: strings.TrimSpace(opts.Sub2APIVersion),
		Version:        strings.TrimSpace(opts.Version),
		Arch:           runtime.GOARCH,
		Hostname:       hostname,
	}
	if err := pairReq.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(pairReq)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, center+"/api/v1/gate/pair", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return parseCenterError(resp)
	}
	var res fleetproto.PairResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, fleetproto.MaxAuthBodyBytes)).Decode(&res); err != nil {
		return fmt.Errorf("invalid pair response: %w", err)
	}
	if res.DeviceID == "" || res.SiteKey == "" || res.CommandPublicKey == "" || res.CommandKeyID == "" {
		return errors.New("incomplete pair response")
	}
	if pubBytes, err := base64.StdEncoding.DecodeString(res.CommandPublicKey); err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid command public key in pair response")
	}
	cfg.DeviceID = res.DeviceID
	cfg.SiteKey = res.SiteKey
	cfg.CommandPublicKey = res.CommandPublicKey
	cfg.CommandKeyID = res.CommandKeyID

	if opts.Replace {
		if err := os.MkdirAll(filepath.Dir(p.Config), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			return err
		}
	}
	if err := SaveConfig(p.Config, cfg); err != nil {
		return err
	}
	if opts.Replace {
		if err := os.Remove(p.State); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Remove(p.Revoked); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Remove(marker); err != nil {
			return err
		}
	}
	return nil
}

// LocalPair pairs a standalone local Gate against the co-located center over
// loopback using a one-time token file, deleting the token file on success.
func LocalPair(ctx context.Context, p Paths, center, tokenFile string, opts PairOptions) error {
	if !fleetproto.IsLoopbackURL(center) {
		return errors.New("local pair requires loopback center url")
	}
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		if _, statErr := os.Stat(p.Config); statErr == nil {
			return nil
		}
		return errors.New("local pair token unavailable")
	}
	token := strings.TrimSpace(string(raw))
	for {
		err = Pair(ctx, p, center, token, opts)
		if err == nil {
			_ = os.Remove(tokenFile)
			return nil
		}
		var se statusError
		if errors.As(err, &se) && se.code != http.StatusServiceUnavailable && se.code != http.StatusTooManyRequests && se.code < 500 {
			return fmt.Errorf("local pair refused: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

type statusError struct {
	code    int
	errCode string
}

func (e statusError) Error() string {
	if e.errCode != "" {
		return fmt.Sprintf("center HTTP %d (%s)", e.code, e.errCode)
	}
	return fmt.Sprintf("center HTTP %d", e.code)
}
