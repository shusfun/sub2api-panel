package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/internal/extplugin"
	"sub2api-panel/internal/panelupdate"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/platformcfg"
	"sub2api-panel/internal/pluginrt"
	officialent "sub2api-panel/official"
	"sub2api-panel/official/officialuser"
	"sub2api-panel/plugins/all"
	patrolplugin "sub2api-panel/plugins/patrol"
	"sub2api-panel/plugins/probelmfpd"
)

type Server struct {
	Origin             string
	Official           string
	Upstream           platform.ServiceClient
	Issuer             platform.ServiceClient
	PanelUpdater       *panelupdate.Client
	Secret             string
	SecretBox          *platform.SecretBox
	InitTokens         *platform.InitTokens
	TrustedProxies     []*net.IPNet
	Sessions           *platform.Sessions
	UsageLocation      *time.Location
	UsageSampleVersion string
	UsageHub           *UsageStreamHub
	OpsHub             *OpsStreamHub
	AccountHub         *OpsStreamHub
	Balances           *BalanceMonitor
	Database           *ent.Client
	OfficialDB         *officialent.Client
	LedgerCards        func(ctx context.Context, ids []int64) (map[int64]LedgerCardSummary, error)
	DataDir            string
	PluginRT           *pluginrt.Runtime
	ExtPlugins         *extplugin.Manager
	Platforms          *platformcfg.Registry
	DevAccounts        []DevLoginAccount
	Setup              bool
	RuntimeMu          sync.RWMutex
}

type SessionAuth struct {
	Operator platform.OperatorPrincipal
	Local    *platform.Session
}

type Task func(http.ResponseWriter, *http.Request, SessionAuth) error

type AuditTarget struct {
	Action     string
	SiteID     int64
	TargetType string
	TargetKey  string
}

type DevLoginAccount struct {
	Label    string `json:"label"`
	Email    string `json:"email"`
	Password string `json:"password"`
	OTP      string `json:"otp,omitempty"`
}

func (s *Server) EnsureSecretBox() *platform.SecretBox {
	s.RuntimeMu.Lock()
	defer s.RuntimeMu.Unlock()
	if s.SecretBox == nil {
		s.SecretBox = platform.NewSecretBox(s.Secret)
	}
	return s.SecretBox
}

func (s *Server) EnsureInitTokens() *platform.InitTokens {
	s.RuntimeMu.Lock()
	defer s.RuntimeMu.Unlock()
	if s.InitTokens == nil {
		s.InitTokens = platform.NewInitTokens(nil)
	}
	return s.InitTokens
}

func (s *Server) ClientIP(r *http.Request) string {
	return platform.ClientIP(r, s.TrustedProxies)
}

func (s *Server) Public(mux *http.ServeMux, pattern string, run func(http.ResponseWriter, *http.Request) error) {
	s.PublicWithLimit(mux, pattern, platform.MaxBody, run)
}

func (s *Server) PublicWithLimit(mux *http.ServeMux, pattern string, limit int64, run func(http.ResponseWriter, *http.Request) error) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, pattern)
		defer end()
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != s.Origin {
			platform.WriteError(w, r, platform.Fail(403, "csrf_rejected"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if limit > platform.MaxBody {
			defer func() { _ = r.Body.Close() }()
		}
		if err := run(w, r); err != nil {
			platform.WriteError(w, r, platform.TranslateUpstream(err))
		}
	})
}

func (s *Server) Route(mux *http.ServeMux, pattern string, admin bool, run Task) {
	s.RouteWithLimit(mux, pattern, admin, platform.MaxBody, run)
}

func (s *Server) RouteWithLimit(mux *http.ServeMux, pattern string, admin bool, limit int64, run Task) {
	s.PublicWithLimit(mux, pattern, limit, func(w http.ResponseWriter, r *http.Request) error {
		return s.handleAuthorized(w, r, pattern, admin, "", nil, run)
	})
}

// RouteAction registers a route enforced by the unified Can(operator, action, siteID)
// rule table and automatically records AuditEvent rows on mutating HTTP methods.
func (s *Server) RouteAction(mux *http.ServeMux, pattern, action string, siteIDFn func(*http.Request) int64, run Task) {
	s.PublicWithLimit(mux, pattern, platform.MaxBody, func(w http.ResponseWriter, r *http.Request) error {
		return s.handleAuthorized(w, r, pattern, false, action, siteIDFn, run)
	})
}

func (s *Server) handleAuthorized(
	w http.ResponseWriter,
	r *http.Request,
	pattern string,
	ownerOnly bool,
	action string,
	siteIDFn func(*http.Request) int64,
	run Task,
) error {
	s.RuntimeMu.RLock()
	setup := s.Setup
	s.RuntimeMu.RUnlock()
	if setup {
		return platform.Fail(503, "setup_required")
	}
	active, err := s.Sessions.Authenticate(w, r, s.Origin, time.Now())
	if err != nil {
		if isMutatingMethod(r.Method) {
			s.AuditRequest(r, platform.OperatorPrincipal{}, inferAuditTarget(r, pattern, action, siteIDFn), err)
		}
		return err
	}
	op, err := platform.LoadOperatorPrincipal(r.Context(), s.Database, active.OperatorID())
	if err != nil {
		if isMutatingMethod(r.Method) {
			s.AuditRequest(r, platform.OperatorPrincipal{ID: active.OperatorID()}, inferAuditTarget(r, pattern, action, siteIDFn), err)
		}
		return err
	}
	target := inferAuditTarget(r, pattern, action, siteIDFn)
	if ownerOnly && op.RoleCode != platform.RoleOwner {
		deny := platform.Fail(403, "not_allowed")
		if isMutatingMethod(r.Method) {
			s.AuditRequest(r, op, target, deny)
		}
		return deny
	}
	if action != "" {
		if deny := platform.CheckAccess(op, action, target.SiteID); deny != nil {
			if isMutatingMethod(r.Method) {
				s.AuditRequest(r, op, target, deny)
			}
			return deny
		}
	}
	err = run(w, r, SessionAuth{Operator: op, Local: active})
	if isMutatingMethod(r.Method) {
		s.AuditRequest(r, op, target, err)
	}
	return err
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func inferAuditTarget(r *http.Request, pattern, action string, siteIDFn func(*http.Request) int64) AuditTarget {
	t := AuditTarget{
		Action: action,
	}
	if t.Action == "" {
		t.Action = pattern
	}
	if siteIDFn != nil {
		if sid := siteIDFn(r); sid > 0 {
			t.SiteID = sid
		}
	} else if raw := strings.TrimSpace(r.PathValue("site_id")); raw != "" {
		if sid, err := strconv.ParseInt(raw, 10, 64); err == nil && sid > 0 {
			t.SiteID = sid
		}
	} else if raw := strings.TrimSpace(r.URL.Query().Get("site_id")); raw != "" {
		if sid, err := strconv.ParseInt(raw, 10, 64); err == nil && sid > 0 {
			t.SiteID = sid
		}
	}
	if id := strings.TrimSpace(r.PathValue("id")); id != "" {
		t.TargetKey = id
	}
	return t
}

// AuditRequest records an append-only AuditEvent for a completed or rejected request.
func (s *Server) AuditRequest(r *http.Request, op platform.OperatorPrincipal, target AuditTarget, reqErr error) {
	result := platform.AuditResultSuccess
	statusCode := http.StatusOK
	reason := ""
	if reqErr != nil {
		var prob *platform.Problem
		if errors.As(reqErr, &prob) {
			statusCode = prob.Status
			reason = prob.Code
			if prob.Status == http.StatusUnauthorized || prob.Status == http.StatusForbidden {
				result = platform.AuditResultDenied
			} else {
				result = platform.AuditResultError
			}
		} else {
			statusCode = http.StatusInternalServerError
			result = platform.AuditResultError
			reason = "internal_error"
		}
	}
	_ = platform.RecordAuditEvent(r.Context(), s.Database, platform.AuditEntry{
		OperatorID:    op.ID,
		OperatorEmail: op.Email,
		RoleCode:      op.RoleCode,
		Action:        target.Action,
		SiteID:        target.SiteID,
		TargetType:    target.TargetType,
		TargetKey:     target.TargetKey,
		Result:        result,
		StatusCode:    statusCode,
		RequestID:     platform.Meta(r.Context()).Trace,
		IP:            s.ClientIP(r),
		Method:        r.Method,
		Path:          r.URL.Path,
		Reason:        reason,
		CreatedAt:     time.Now(),
	})
}

func QueryPage[T any, V any](ctx context.Context, c platform.ServiceClient, token, path string, page int, query url.Values, project func(T) (V, error)) (platform.PageResult[V], error) {
	return platform.QueryPage(ctx, c, token, path, page, query, project)
}

func LoadUsageLocation(name string) (*time.Location, error) {
	if name == "" {
		name = "Asia/Shanghai"
	}
	return time.LoadLocation(name)
}

func (s *Server) UsageZone() *time.Location {
	if s.UsageLocation != nil {
		return s.UsageLocation
	}
	location, _ := LoadUsageLocation("")
	return location
}

func UsageScope(userID int64, query string) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", userID, query)))
	return hex.EncodeToString(hash[:])
}

func (s *Server) EnsurePlugins() (*pluginrt.Runtime, *extplugin.Manager) {
	s.RuntimeMu.Lock()
	defer s.RuntimeMu.Unlock()
	if s.PluginRT == nil {
		dir := strings.TrimSpace(s.DataDir)
		if dir == "" {
			dir = strings.TrimSpace(os.Getenv("PANEL_DATA_DIR"))
		}
		if dir == "" {
			dir = filepath.Join(os.TempDir(), "sub2api-panel-data")
		}
		s.DataDir = dir
		s.PluginRT = pluginrt.New(dir, all.Manifests(), nil)
	}
	if s.ExtPlugins == nil {
		s.ExtPlugins = extplugin.NewManager(s.DataDir, os.Getenv("PANEL_PLUGIN_MARKET"))
	}
	return s.PluginRT, s.ExtPlugins
}

func (s *Server) EnsurePlatforms() *platformcfg.Registry {
	s.RuntimeMu.Lock()
	defer s.RuntimeMu.Unlock()
	if s.Platforms == nil {
		dir := strings.TrimSpace(s.DataDir)
		if dir == "" {
			dir = strings.TrimSpace(os.Getenv("PANEL_DATA_DIR"))
		}
		if dir == "" {
			dir = filepath.Join(os.TempDir(), "sub2api-panel-data")
		}
		s.DataDir = dir
		s.Platforms = platformcfg.New(dir)
	}
	return s.Platforms
}

func (s *Server) PatrolVisibility() (enabled, homeVisible, userVisible, guestEnabled bool, retentionDays int) {
	rt, _ := s.EnsurePlugins()
	on, cfg := rt.ConfigFor(patrolplugin.PatrolPluginID)
	home, _ := cfg["home_visible"].(bool)
	userVis, _ := cfg["user_visible"].(bool)
	ret, _ := cfg["retention_days"].(int)
	if ret < 1 {
		ret = 30
	}
	guestOn, _ := rt.ConfigFor(patrolplugin.GuestPluginID)
	return on, on && home, on && userVis, guestOn, ret
}

func (s *Server) LMFPDService() *probelmfpd.Service {
	rt, _ := s.EnsurePlugins()
	svc, _ := rt.Service(probelmfpd.ServiceName).(*probelmfpd.Service)
	return svc
}

// StepUpEnabled reports whether mandatory TOTP step-up verification is active
// for the operator. On any lookup failure it returns true (fail-closed).
func (s *Server) StepUpEnabled(ctx context.Context, operatorID int64) bool {
	if s.Database == nil || operatorID <= 0 {
		return true
	}
	op, err := platform.LoadOperatorPrincipal(ctx, s.Database, operatorID)
	if err != nil {
		return true
	}
	return op.TOTPEnabled
}

// RequireOptionalStepUp is strictly fail-closed: sensitive console actions always
// require a valid console operator TOTP code, and any verification or lookup
// failure denies the request.
func (s *Server) RequireOptionalStepUp(r *http.Request, a SessionAuth, code string) error {
	return s.StepUp(r, a, code)
}

func (s *Server) StepUp(r *http.Request, a SessionAuth, code string) error {
	ctx, end := platform.StartFlow(r.Context(), "敏感操作二次验证", "operator_id", a.Operator.ID)
	defer end()
	if !platform.OTPPattern.MatchString(strings.TrimSpace(code)) {
		return platform.Fail(403, "totp_required")
	}
	return platform.VerifyOperatorTOTP(ctx, s.Database, s.EnsureSecretBox(), a.Operator.ID, code, time.Now())
}

func (s *Server) ResolveUserLabels(ctx context.Context, token string, ids []int64) map[int64]string {
	ctx, end := platform.StartFlow(ctx, "查询优惠码使用记录", "user_count", len(ids))
	defer end()
	out := make(map[int64]string, len(ids))
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return out
	}
	if s.OfficialDB != nil {
		if rows, err := s.OfficialDB.OfficialUser.Query().Where(officialuser.IDIn(unique...)).All(ctx); err == nil {
			for _, u := range rows {
				label := u.Email
				if label == "" {
					label = u.Username
				}
				if label != "" {
					out[u.ID] = label
				}
			}
		}
	}
	if token == "" || len(unique) > 25 {
		return out
	}
	for _, id := range unique {
		if out[id] != "" {
			continue
		}
		row, err := platform.Upstream[struct {
			Email    string `json:"email"`
			Username string `json:"username"`
		}](ctx, s.Upstream, "GET", fmt.Sprintf("/admin/users/%d", id), token, "", "", nil)
		if err == nil {
			if row.Email != "" {
				out[id] = row.Email
			} else if row.Username != "" {
				out[id] = row.Username
			}
		}
	}
	return out
}
