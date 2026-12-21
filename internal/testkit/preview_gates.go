package testkit

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	gateexec "sub2api-panel/internal/gate/exec"
	"sub2api-panel/internal/gate/exec/sitecall"
)

const (
	previewGateVersion  = "0.9.0"
	previewGateArch     = "amd64"
	previewGateAdminKey = "preview-gate-local-admin-key"
)

// previewCenterTransport routes Gate HTTP calls straight into the fixture's
// in-process HTTP mux without opening any extra network port.
type previewCenterTransport struct {
	handler http.Handler
}

func (tr previewCenterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if tr.handler == nil {
		return nil, errors.New("preview center handler is nil")
	}
	cloned := req.Clone(req.Context())
	if cloned.RemoteAddr == "" {
		cloned.RemoteAddr = "127.0.0.1:0"
	}
	rec := httptest.NewRecorder()
	tr.handler.ServeHTTP(rec, cloned)
	return rec.Result(), nil
}

// previewSiteCallTransport adapts Gate's local sitecall x-api-key requests to
// the existing mock upstream's bearer admin authentication and trace headers,
// without relaxing serveUpstream's machine-key guard for other tests.
type previewSiteCallTransport struct {
	base    http.RoundTripper
	siteKey string
}

func (tr previewSiteCallTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	if key := r.Header.Get("X-API-Key"); key != "" {
		if key != previewGateAdminKey {
			rec := httptest.NewRecorder()
			rec.WriteHeader(http.StatusForbidden)
			return rec.Result(), nil
		}
		r.Header.Del("X-API-Key")
		r.Header.Set("Authorization", "Bearer admin-token")
		r.Header.Set("X-Preview-Auth-Kind", "admin-api-key")
	}
	if tr.siteKey != "" {
		r.Header.Set("X-Preview-Site-Key", tr.siteKey)
	}
	var traceBytes [16]byte
	var spanBytes [8]byte
	_, _ = rand.Read(traceBytes[:])
	_, _ = rand.Read(spanBytes[:])
	traceID := hex.EncodeToString(traceBytes[:])
	spanID := hex.EncodeToString(spanBytes[:])
	r.Header.Set("X-Request-ID", traceID)
	r.Header.Set("traceparent", fmt.Sprintf("00-%s-%s-01", traceID, spanID))
	base := tr.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r)
}

func previewSiteCallHTTPClientForSite(siteKey string) *http.Client {
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: previewSiteCallTransport{siteKey: siteKey},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// startPreviewGates starts one real in-process gate.Agent for every online
// preview site (leaving previewOfflineSiteKey intentionally offline). Each agent
// uses its Ed25519 keypair to authenticate via /api/v1/gate/challenge + /auth,
// reports heartbeats on fleetproto.HeartbeatInterval (idle zero DB writes),
// long-polls signed commands, and executes site.query/site.mutate through the
// real sitecall executor against the existing mock upstream.
func (f *fixture) startPreviewGates(t testing.TB, parent context.Context) (online, offline int, err error) {
	return f.startPreviewGateSpecs(t, parent, previewSiteSpecs())
}

func (f *fixture) startPreviewGateSpecs(t testing.TB, parent context.Context, specs []previewSiteSpec) (online, offline int, err error) {
	t.Helper()
	if f.panel == nil || f.panel.GateHub == nil {
		return 0, 0, errors.New("preview gate hub is not initialized")
	}
	if f.upstreamURL == "" {
		return 0, 0, errors.New("preview mock upstream URL is not initialized")
	}
	cmdPub, cmdKeyID := f.panel.GateHub.CommandPublicKey()
	centerOrigin := "http://" + browserFixtureAddr
	gateRoot := t.TempDir()

	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})

	shortClient := &http.Client{
		Timeout:   30 * time.Second,
		Transport: previewCenterTransport{handler: f.app},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	longClient := &http.Client{
		Timeout:   2 * time.Minute,
		Transport: previewCenterTransport{handler: f.app},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	for _, spec := range specs {
		if !spec.online {
			offline++
			continue
		}
		siteCallClient := previewSiteCallHTTPClientForSite(spec.siteKey)
		_, priv := previewDeviceKeyPair(spec.deviceID)
		paths := gate.DefaultPaths(filepath.Join(gateRoot, spec.deviceID))
		cfg := gate.Config{
			Center:           centerOrigin,
			DeviceID:         spec.deviceID,
			SiteKey:          spec.siteKey,
			PrivateKey:       base64.StdEncoding.EncodeToString(priv),
			CommandPublicKey: cmdPub,
			CommandKeyID:     cmdKeyID,
			SiteOfficialURL:  f.upstreamURL,
		}
		if err := gate.SaveConfig(paths.Config, cfg); err != nil {
			cancel()
			wg.Wait()
			return 0, 0, fmt.Errorf("save preview gate config %s: %w", spec.deviceID, err)
		}
		loaded, err := gate.LoadConfig(paths.Config)
		if err != nil {
			cancel()
			wg.Wait()
			return 0, 0, fmt.Errorf("load preview gate config %s: %w", spec.deviceID, err)
		}
		cc, err := gate.NewCenterClientWithHTTP(loaded, shortClient, longClient)
		if err != nil {
			cancel()
			wg.Wait()
			return 0, 0, fmt.Errorf("create preview gate client %s: %w", spec.deviceID, err)
		}
		agent := gate.NewAgentWithClient(paths, loaded, previewGateVersion, cc)
		agent.HeartbeatEvery = 5 * time.Second
		agent.HeartbeatFullEvery = fleetproto.HeartbeatFullEvery
		_, cleanupCol, _ := gate.AttachCollector(ctx, agent, gate.CollectorAttachOptions{
			OfficialURL: f.upstreamURL,
			HTTPClient:  siteCallClient,
			DataDir:     paths.DataDir,
			DeployMode:  spec.deployMode,
		})
		t.Cleanup(cleanupCol)
		s := spec
		var opsTick atomic.Int64
		agent.SnapshotFn = func(context.Context) fleetproto.Heartbeat {
			// Omit Health so seeded ok/warn/bad status and drift counters stay intact
			// while steady-state heartbeats produce zero DB writes.
			return fleetproto.Heartbeat{
				Version:        previewGateVersion,
				Arch:           previewGateArch,
				Hostname:       s.hostname,
				DeployMode:     s.deployMode,
				Sub2APIVersion: s.sub2apiVersion,
				Ops:            buildPreviewOpsSample(s, opsTick.Add(1)),
			}
		}
		gateexec.RegisterSiteCall(agent.Registry(), gateexec.SiteCallDeps{
			OfficialBaseURL: f.upstreamURL,
			AdminAPIKey:     previewGateAdminKey,
			HTTPClient:      siteCallClient,
			FetchPluginStage: func(fctx context.Context, stageID, opID string) (sitecall.PluginStageBlob, error) {
				name, data, sum, err := cc.DownloadPluginStage(fctx, stageID, opID, sitecall.MaxPluginUploadBytes)
				if err != nil {
					return sitecall.PluginStageBlob{}, err
				}
				return sitecall.PluginStageBlob{Filename: name, Data: data, SHA256: sum}, nil
			},
		})

		// Perform the initial authenticated full heartbeat synchronously so online
		// sites are immediately callable via GateHub.Call without startup races.
		if err := agent.HeartbeatOnce(ctx); err != nil {
			cancel()
			wg.Wait()
			return 0, 0, fmt.Errorf("initial preview gate heartbeat %s: %w", spec.deviceID, err)
		}
		online++
		wg.Add(1)
		go func(a *gate.Agent) {
			defer wg.Done()
			_ = a.Run(ctx)
		}(agent)
	}
	return online, offline, nil
}
