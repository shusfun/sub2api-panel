package gate

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sub2api-panel/internal/fleetproto"
)

// CenterClient manages authenticated HTTP transport from Gate to center.
// It exchanges an Ed25519 signature over a single-use challenge for a 15-minute
// bearer token, refreshes proactively, retries once on 401, supports runtime
// center URL switching, and compresses large payloads with gzip.
type CenterClient struct {
	revoked atomic.Bool
	http    *http.Client
	long    *http.Client

	mu       sync.Mutex
	center   string
	deviceID string
	privKey  ed25519.PrivateKey
	cmdPub   ed25519.PublicKey
	cmdKeyID string
	token    string
	until    time.Time
	nowFn    func() time.Time
}

// NewCenterClient constructs a client from Gate's persisted Config.
func NewCenterClient(cfg Config) (*CenterClient, error) {
	short, err := newHTTPClient(cfg, 30*time.Second)
	if err != nil {
		return nil, err
	}
	long, err := newHTTPClient(cfg, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	return newCenterClientWithHTTP(cfg, short, long)
}

// NewCenterClientWithHTTP constructs a CenterClient using caller-supplied HTTP
// clients (for example, an in-process RoundTripper in tests or preview fixtures).
func NewCenterClientWithHTTP(cfg Config, short, long *http.Client) (*CenterClient, error) {
	return newCenterClientWithHTTP(cfg, short, long)
}

func newCenterClientWithHTTP(cfg Config, short, long *http.Client) (*CenterClient, error) {
	if err := fleetproto.ValidateCenterURL(cfg.Center); err != nil {
		return nil, err
	}
	priv, err := base64.StdEncoding.DecodeString(cfg.PrivateKey)
	if err != nil || len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid device private key")
	}
	var cmdPub ed25519.PublicKey
	if cfg.CommandPublicKey != "" {
		raw, err := base64.StdEncoding.DecodeString(cfg.CommandPublicKey)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, errors.New("invalid command public key")
		}
		cmdPub = ed25519.PublicKey(raw)
	}
	return &CenterClient{
		http:     short,
		long:     long,
		center:   strings.TrimRight(cfg.Center, "/"),
		deviceID: cfg.DeviceID,
		privKey:  ed25519.PrivateKey(priv),
		cmdPub:   cmdPub,
		cmdKeyID: cfg.CommandKeyID,
		nowFn:    time.Now,
	}, nil
}

// Origin returns the current center URL.
func (c *CenterClient) Origin() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.center
}

// SetOrigin switches the active center origin and invalidates any cached bearer token.
func (c *CenterClient) SetOrigin(center string) error {
	trimmed := strings.TrimRight(strings.TrimSpace(center), "/")
	if err := fleetproto.ValidateCenterURL(trimmed); err != nil {
		return err
	}
	c.mu.Lock()
	c.center = trimmed
	c.token = ""
	c.until = time.Time{}
	c.mu.Unlock()
	return nil
}

// CommandPublicKey returns the currently trusted center command signing key.
func (c *CenterClient) CommandPublicKey() (ed25519.PublicKey, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cmdPub) == 0 {
		return nil, ""
	}
	cp := make(ed25519.PublicKey, len(c.cmdPub))
	copy(cp, c.cmdPub)
	return cp, c.cmdKeyID
}

// UpdateCommandKey refreshes the trusted command signing key returned by center.
func (c *CenterClient) UpdateCommandKey(pubBase64, keyID string) bool {
	if pubBase64 == "" || keyID == "" {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(pubBase64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return false
	}
	c.mu.Lock()
	changed := !bytes.Equal(c.cmdPub, raw) || c.cmdKeyID != keyID
	c.cmdPub = ed25519.PublicKey(raw)
	c.cmdKeyID = keyID
	c.mu.Unlock()
	return changed
}

// Revoked reports whether the center has revoked this device identity.
func (c *CenterClient) Revoked() bool {
	return c.revoked.Load()
}

// Call executes an authenticated JSON request with automatic 401 re-authentication (once).
func (c *CenterClient) Call(ctx context.Context, method, path string, body, out any) (int, error) {
	client := c.http
	if path == "/gate/poll" {
		client = c.long
	}
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := c.do(ctx, client, method, path, body, true)
		if err != nil {
			return 0, err
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_ = resp.Body.Close()
			c.clearToken()
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			err := parseCenterError(resp)
			if errors.Is(err, ErrGateRevoked) {
				c.revoked.Store(true)
			}
			return resp.StatusCode, err
		}
		if out != nil && resp.StatusCode != http.StatusNoContent {
			if err := json.NewDecoder(io.LimitReader(resp.Body, fleetproto.MaxHeartbeatBytes)).Decode(out); err != nil {
				return resp.StatusCode, err
			}
		}
		return resp.StatusCode, nil
	}
	return http.StatusUnauthorized, statusError{code: http.StatusUnauthorized, errCode: fleetproto.ErrCodeUnauthorized}
}

// DownloadStream issues an authenticated GET and returns the raw response for streaming downloads.
func (c *CenterClient) DownloadStream(ctx context.Context, path string) (*http.Response, error) {
	return c.do(ctx, c.long, http.MethodGet, path, nil, true)
}

// DownloadPluginStage fetches a one-time staged .s2plugin archive bound to (stageID, opID),
// enforcing size bounds and verifying the X-Plugin-SHA256 digest header.
func (c *CenterClient) DownloadPluginStage(ctx context.Context, stageID, opID string, maxBytes int64) (string, []byte, string, error) {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	path := "/gate/plugin-stages/" + url.PathEscape(strings.TrimSpace(stageID)) + "?op_id=" + url.QueryEscape(strings.TrimSpace(opID))
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := c.do(ctx, c.long, http.MethodGet, path, nil, true)
		if err != nil {
			return "", nil, "", err
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_ = resp.Body.Close()
			c.clearToken()
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", nil, "", parseCenterError(resp)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			return "", nil, "", err
		}
		if int64(len(data)) == 0 || int64(len(data)) > maxBytes {
			return "", nil, "", errors.New("staged plugin size out of bounds")
		}
		sum := sha256.Sum256(data)
		gotSHA := hex.EncodeToString(sum[:])
		if wantSHA := strings.TrimSpace(resp.Header.Get("X-Plugin-SHA256")); wantSHA != "" && !strings.EqualFold(wantSHA, gotSHA) {
			return "", nil, "", errors.New("staged plugin sha256 mismatch")
		}
		filename, _ := url.QueryUnescape(strings.TrimSpace(resp.Header.Get("X-Plugin-Filename")))
		if filename == "" {
			filename = "plugin.s2plugin"
		}
		return filename, data, gotSHA, nil
	}
	return "", nil, "", statusError{code: http.StatusUnauthorized, errCode: fleetproto.ErrCodeUnauthorized}
}

func (c *CenterClient) clearToken() {
	c.mu.Lock()
	c.token = ""
	c.until = time.Time{}
	c.mu.Unlock()
}

func (c *CenterClient) do(ctx context.Context, client *http.Client, method, path string, body any, auth bool) (*http.Response, error) {
	var rd io.Reader
	compressed := false
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if len(raw) >= fleetproto.GzipThresholdBytes && (path == "/gate/heartbeat" || strings.HasSuffix(path, "/result")) {
			zipped, err := fleetproto.GzipEncode(raw)
			if err != nil {
				return nil, err
			}
			if len(zipped) < len(raw) {
				raw = zipped
				compressed = true
			}
		}
		rd = bytes.NewReader(raw)
	}
	origin := c.Origin()
	req, err := http.NewRequestWithContext(ctx, method, origin+"/api/v1"+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if compressed {
		req.Header.Set("Content-Encoding", "gzip")
	}
	if auth {
		tok, err := c.bearer(ctx)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized && auth {
		c.clearToken()
	}
	return resp, nil
}

func (c *CenterClient) bearer(ctx context.Context) (string, error) {
	now := c.nowFn()
	c.mu.Lock()
	if c.token != "" && now.Before(c.until) {
		tok := c.token
		c.mu.Unlock()
		return tok, nil
	}
	deviceID := c.deviceID
	priv := c.privKey
	c.mu.Unlock()

	var ch fleetproto.ChallengeResponse
	if err := c.plain(ctx, "/gate/challenge", fleetproto.ChallengeRequest{DeviceID: deviceID}, &ch); err != nil {
		if errors.Is(err, ErrGateRevoked) {
			c.revoked.Store(true)
		}
		return "", err
	}
	if ch.Challenge == "" {
		return "", errors.New("empty authentication challenge")
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge)))
	var res fleetproto.AuthResponse
	if err := c.plain(ctx, "/gate/auth", fleetproto.AuthRequest{
		DeviceID:  deviceID,
		Challenge: ch.Challenge,
		Signature: sig,
	}, &res); err != nil {
		if errors.Is(err, ErrGateRevoked) {
			c.revoked.Store(true)
		}
		return "", err
	}
	if res.Token == "" {
		return "", errors.New("empty access token")
	}
	ttl := fleetproto.AccessTokenTTL - fleetproto.AccessTokenRefreshBefore
	if res.ExpiresIn > 0 {
		serverTTL := time.Duration(res.ExpiresIn) * time.Second
		if serverTTL > fleetproto.AccessTokenRefreshBefore {
			ttl = serverTTL - fleetproto.AccessTokenRefreshBefore
		} else {
			ttl = serverTTL / 2
		}
	}
	c.mu.Lock()
	c.token = res.Token
	c.until = c.nowFn().Add(ttl)
	c.mu.Unlock()
	if res.CommandPublicKey != "" && res.CommandKeyID != "" {
		c.UpdateCommandKey(res.CommandPublicKey, res.CommandKeyID)
	}
	return res.Token, nil
}

func (c *CenterClient) plain(ctx context.Context, path string, body, out any) error {
	resp, err := c.do(ctx, c.http, http.MethodPost, path, body, false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return parseCenterError(resp)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, fleetproto.MaxAuthBodyBytes)).Decode(out)
}

func parseCenterError(resp *http.Response) error {
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body)
	code := body.Code
	if len(code) > 80 || strings.IndexFunc(code, func(r rune) bool {
		return r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) >= 0 {
		code = ""
	}
	if resp.StatusCode == http.StatusForbidden && code == fleetproto.ErrCodeGateRevoked {
		return ErrGateRevoked
	}
	return statusError{code: resp.StatusCode, errCode: code}
}
