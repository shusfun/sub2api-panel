package router

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sub2api-panel/internal/center/fleetapi"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/jobs"
	"sub2api-panel/internal/center/upgrade"
	"sub2api-panel/internal/ghrelease"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/auth"
	"sub2api-panel/internal/server/billing"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/observe"
	"sub2api-panel/internal/server/pool"
	"sub2api-panel/internal/server/system"
	"sub2api-panel/internal/server/users"
	"sub2api-panel/internal/standalone"
	standaloneauth "sub2api-panel/internal/standalone/auth"
	"sub2api-panel/internal/standalone/userproxy"
)

func WireHubs(s *core.Server) {
	s.UsageHub = core.NewUsageStreamHub(observe.BuildUsageStreamSnapshot(s))
	s.UsageHub.Commit = observe.CommitUsageSnapshot(s)
	s.OpsHub = core.NewOpsStreamHub(observe.BuildOpsStreamSnapshot(s))
	s.AccountHub = core.NewOpsStreamHub(pool.BuildAccountActivitySnapshot(s))
	billing.WireLedger(s)
}

func StartRuntime(ctx context.Context, s *core.Server) {
	s.EnsurePlugins()
	observe.StartPatrolScheduler(ctx, s)
	s.StartBalanceMonitor(ctx)
	WireHubs(s)
	billing.StartLedgerRollup(ctx, s)
}

func NewHandler(s *core.Server, static http.Handler) http.Handler {
	return NewHandlerWithGateHub(s, static, nil)
}

func NewHandlerWithGateHub(s *core.Server, static http.Handler, hub *gatehub.Hub) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", static)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, "unknown route")
		defer end()
		platform.WriteError(w, r, platform.Fail(404, "not_found"))
	})

	gatehub.RegisterRoutes(mux, hub)
	if s != nil {
		var latestReleaseFn func() (string, bool)
		if hub != nil {
			s.GateHub = hub
			resolveOp := func(r *http.Request) (platform.OperatorPrincipal, error) {
				if s.IsStandalone() {
					sess, ok := core.StandaloneSessionFromContext(r.Context())
					if !ok {
						if s.StandaloneSessions == nil {
							return platform.OperatorPrincipal{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
						}
						var err error
						sess, err = s.StandaloneSessions.Authenticate(nil, r, s.Origin, time.Now())
						if err != nil {
							return platform.OperatorPrincipal{}, err
						}
					}
					if sess.OfficialRole() != standalone.RoleAdmin {
						return platform.OperatorPrincipal{}, platform.Fail(http.StatusForbidden, "not_allowed")
					}
					var localID int64
					if id, _, rErr := s.ResolveStandaloneSiteID(r.Context()); rErr == nil && id > 0 {
						localID = id
					}
					return core.SynthesizeStandaloneAdminPrincipal(sess, localID), nil
				}
				if s.Sessions == nil || s.Database == nil {
					return platform.OperatorPrincipal{}, platform.Fail(http.StatusUnauthorized, "sign_in_required")
				}
				active, err := s.Sessions.Authenticate(nil, r, s.Origin, time.Now())
				if err != nil {
					return platform.OperatorPrincipal{}, err
				}
				return platform.LoadOperatorPrincipal(r.Context(), s.Database, active.OperatorID())
			}
			verifyStepUp := s.VerifyOptionalOperatorStepUp
			targetMux := mux
			var standaloneFleetMux *http.ServeMux
			if s.IsStandalone() {
				standaloneFleetMux = http.NewServeMux()
				targetMux = standaloneFleetMux
			}
			if jobsSvc, err := jobs.NewService(jobs.Options{
				Store:      jobs.NewEntStore(s.Database),
				Dispatcher: hub,
				Presence:   hub,
				DB:         s.Database,
				VerifyTOTP: verifyStepUp,
			}); err == nil {
				jobs.RegisterRoutes(targetMux, jobsSvc, resolveOp)
			}
			if upgradeSvc, err := upgrade.NewService(upgrade.Options{
				Store:      upgrade.NewEntStore(s.Database),
				Releases:   ghrelease.Client{},
				Dispatcher: hub,
				Presence:   hub,
				DB:         s.Database,
				VerifyTOTP: verifyStepUp,
			}); err == nil {
				latestReleaseFn = upgradeSvc.LatestReleaseNonBlocking
				upgrade.RegisterRoutes(targetMux, upgradeSvc, resolveOp)
			}
			if standaloneFleetMux != nil {
				wrapped := withStandaloneSessionCtx(s, standaloneFleetMux)
				mux.Handle("/api/fleet/jobs", wrapped)
				mux.Handle("/api/fleet/jobs/", wrapped)
				mux.Handle("/api/fleet/templates", wrapped)
				mux.Handle("/api/fleet/templates/", wrapped)
				mux.Handle("/api/fleet/upgrades", wrapped)
				mux.Handle("/api/fleet/upgrades/", wrapped)
			}
		}
		hubAdapter := fleetapi.NewGateHubAdapter(hub)
		fleetapi.RegisterRoutes(mux, fleetapi.Config{
			Server:          s,
			Repo:            fleetapi.NewEntRepo(s.Database),
			Commands:        hubAdapter,
			Presence:        hubAdapter,
			LatestReleaseFn: latestReleaseFn,
		})
		userproxy.Register(mux, userproxy.Deps{
			Enabled:  s.IsStandalone(),
			Origin:   s.Origin,
			Sessions: s.StandaloneSessions,
			Official: s.OfficialClient,
			KV:       s.KV,
			ClientIP: s.ClientIP,
		})
	}
	if s != nil && s.IsStandalone() {
		standaloneauth.RegisterRoutes(mux, s)
	}
	auth.RegisterRoutes(mux, s)
	pool.RegisterRoutes(mux, s)
	users.RegisterRoutes(mux, s)
	billing.RegisterRoutes(mux, s)
	observe.RegisterRoutes(mux, s)
	system.RegisterRoutes(mux, s)

	isDocRoute := IsCenterDocumentRoute
	standaloneMode := s != nil && s.IsStandalone()
	if standaloneMode {
		isDocRoute = IsStandaloneDocumentRoute
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		policy := "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self'; frame-src 'self'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'; form-action 'self'"
		if r.URL.Path == "/verification.html" {
			const vendors = " https://challenges.cloudflare.com https://turing.captcha.qcloud.com https://ca.turing.captcha.qcloud.com https://*.alicdn.com https://*.aliyuncs.com"
			policy = "default-src 'none'; sandbox allow-scripts allow-forms allow-popups; script-src 'self'" + vendors +
				"; style-src 'unsafe-inline'" + vendors + "; img-src data:" + vendors + "; connect-src" + vendors +
				"; frame-src" + vendors + "; frame-ancestors " + s.Origin + "; base-uri 'none'; form-action 'none'"
		} else if strings.HasPrefix(r.URL.Path, "/custom/") && isDocRoute(r.URL.Path) {
			policy = strings.Replace(policy, "frame-src 'self'", "frame-src https: http:", 1)
		} else if standaloneMode && r.URL.Path == "/home" && s.OfficialClient != nil {
			if snap, ok := s.OfficialClient.GetPublicSettings(r.Context()); ok {
				if frameOrigin := externalFrameOrigin(snap.HomeContent); frameOrigin != "" {
					policy = strings.Replace(policy, "frame-src 'self'", "frame-src 'self' "+frameOrigin, 1)
				}
			}
		}
		// The isolated verification document has an opaque origin and loads one public Vite module.
		if strings.HasPrefix(r.URL.Path, "/assets/verification-") && r.Header.Get("Origin") == "null" {
			w.Header().Set("Access-Control-Allow-Origin", "null")
		}
		w.Header().Set("Content-Security-Policy", policy)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if s == nil || strings.HasPrefix(s.Origin, "https://") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		mux.ServeHTTP(w, r)
	})
}

func externalFrameOrigin(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n;'\"\\") {
		return ""
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return ""
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Opaque != "" || u.User != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "https" && scheme != "http") || u.Host == "" || u.Hostname() == "" {
		return ""
	}
	origin := scheme + "://" + u.Host
	if strings.ContainsAny(origin, " \t\r\n;'\"\\") {
		return ""
	}
	return origin
}

func withStandaloneSessionCtx(s *core.Server, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s == nil || s.StandaloneSessions == nil {
			platform.WriteError(w, r, platform.Fail(http.StatusServiceUnavailable, "service_unavailable"))
			return
		}
		sess, err := s.StandaloneSessions.Authenticate(nil, r, s.Origin, time.Now())
		if err != nil {
			platform.WriteError(w, r, err)
			return
		}
		if sess.OfficialRole() != standalone.RoleAdmin {
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "not_allowed"))
			return
		}
		next.ServeHTTP(w, r.WithContext(core.WithStandaloneSession(r.Context(), sess)))
	})
}
