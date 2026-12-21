// Package fleetapi serves the authenticated /api/fleet console read and write
// endpoints backed exclusively by center database snapshots and signed Gate
// command dispatch.
package fleetapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"math"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate/collect/compat"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

// Config configures the fleetapi HTTP handler.
type Config struct {
	Server          *core.Server
	Repo            Repository
	Commands        CommandHub
	Presence        PresenceReader
	LatestReleaseFn func() (string, bool)
	NowFn           func() time.Time
	// VerifyTOTP optionally overrides TOTP verification for isolated unit tests.
	VerifyTOTP func(ctx context.Context, operatorID int64, code string, now time.Time) error
	// RecordAudit optionally overrides audit recording for isolated unit tests.
	RecordAudit func(r *http.Request, op platform.OperatorPrincipal, target core.AuditTarget, reqErr error)
	// AuthFn optionally overrides session + principal loading for isolated unit tests.
	AuthFn func(w http.ResponseWriter, r *http.Request) (core.SessionAuth, error)
}

// Handler serves /api/fleet routes.
type Handler struct {
	s               *core.Server
	repo            Repository
	commands        CommandHub
	presence        PresenceReader
	latestReleaseFn func() (string, bool)
	nowFn           func() time.Time
	verifyTOTP      func(ctx context.Context, operatorID int64, code string, now time.Time) error
	recordAudit     func(r *http.Request, op platform.OperatorPrincipal, target core.AuditTarget, reqErr error)
	authFn          func(w http.ResponseWriter, r *http.Request) (core.SessionAuth, error)
}

// RegisterRoutes mounts all /api/fleet routes onto mux.
func RegisterRoutes(mux *http.ServeMux, cfg Config) *Handler {
	h := NewHandler(cfg)
	if mux == nil || h == nil {
		return h
	}
	h.mount(mux, "GET /api/fleet/overview", h.getOverview)
	h.mount(mux, "GET /api/fleet/todos", h.getTodos)
	h.mount(mux, "GET /api/fleet/sites", h.getSites)
	h.mount(mux, "POST /api/fleet/sites/pairing", h.createPairing)
	h.mount(mux, "GET /api/fleet/sites/{site_key}", h.getSiteDetail)
	h.mount(mux, "PATCH /api/fleet/sites/{site_key}", h.patchSite)
	h.mount(mux, "GET /api/fleet/suppliers", h.getSuppliers)
	h.mount(mux, "GET /api/fleet/accounts", h.getAccounts)
	h.mount(mux, "GET /api/fleet/accounts/{site_key}/{account_id}", h.getAccountDetail)
	h.mount(mux, "POST /api/fleet/accounts/{site_key}/{account_id}/actions", h.postAccountAction)
	h.mount(mux, "GET /api/fleet/groups", h.getGroups)
	h.mount(mux, "GET /api/fleet/users", h.getUsers)
	h.mount(mux, "GET /api/fleet/users/{site_key}/{user_id}/keys", h.getUserKeys)
	h.mount(mux, "POST /api/fleet/users/actions", h.postUserActions)
	h.mount(mux, "PUT /api/fleet/keys/{site_key}/{key_id}/purpose", h.putKeyPurpose)
	h.mount(mux, "GET /api/fleet/commands/{id}", h.getCommand)
	return h
}

// NewHandler constructs a fleetapi Handler.
func NewHandler(cfg Config) *Handler {
	nowFn := cfg.NowFn
	if nowFn == nil {
		nowFn = time.Now
	}
	h := &Handler{
		s:               cfg.Server,
		repo:            cfg.Repo,
		commands:        cfg.Commands,
		presence:        cfg.Presence,
		latestReleaseFn: cfg.LatestReleaseFn,
		nowFn:           nowFn,
		verifyTOTP:      cfg.VerifyTOTP,
		recordAudit:     cfg.RecordAudit,
		authFn:          cfg.AuthFn,
	}
	if h.verifyTOTP == nil && cfg.Server != nil {
		h.verifyTOTP = cfg.Server.VerifyOptionalOperatorStepUp
	}
	if h.recordAudit == nil && cfg.Server != nil {
		h.recordAudit = cfg.Server.AuditRequest
	}
	return h
}

func (h *Handler) mount(mux *http.ServeMux, pattern string, fn core.Task) {
	if h.authFn == nil && h.s != nil {
		h.s.Route(mux, pattern, false, fn)
		return
	}
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		r, end := platform.TraceRequest(r, w, pattern)
		defer end()
		if h.s != nil && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != h.s.Origin {
			platform.WriteError(w, r, platform.Fail(http.StatusForbidden, "csrf_rejected"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, platform.MaxBody)
		if h.authFn == nil {
			platform.WriteError(w, r, platform.Fail(http.StatusUnauthorized, "sign_in_required"))
			return
		}
		a, err := h.authFn(w, r)
		if err != nil {
			platform.WriteError(w, r, err)
			return
		}
		if err := fn(w, r, a); err != nil {
			platform.WriteError(w, r, platform.TranslateUpstream(err))
		}
	})
}

func (h *Handler) audit(r *http.Request, op platform.OperatorPrincipal, target core.AuditTarget, err error) {
	if h.recordAudit != nil {
		h.recordAudit(r, op, target, err)
	}
}

func (h *Handler) requireStepUp(r *http.Request, op platform.OperatorPrincipal, code string) error {
	if h.verifyTOTP == nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	if err := h.verifyTOTP(r.Context(), op.ID, strings.TrimSpace(code), h.nowFn()); err != nil {
		return platform.Fail(http.StatusForbidden, "totp_required")
	}
	return nil
}

func (h *Handler) loc() *time.Location {
	if h.s != nil {
		return h.s.UsageZone()
	}
	loc, _ := time.LoadLocation(fleetstore.DefaultTimezone)
	if loc == nil {
		return time.UTC
	}
	return loc
}

func (h *Handler) latestRelease() (string, bool) {
	if h.latestReleaseFn == nil {
		return "", false
	}
	ver, ok := h.latestReleaseFn()
	if !ok {
		return "", false
	}
	ver = strings.TrimSpace(ver)
	if ver == "" {
		return "", false
	}
	return ver, true
}

type siteScope struct {
	sites    []SiteRow
	siteIDs  []int64
	siteByID map[int64]SiteRow
	siteKeys []string
	allSites bool
}

// resolveSiteByKey validates site_key syntax (400), looks up the site record (404),
// and checks operator permission for action (403).
func (h *Handler) resolveSiteByKey(ctx context.Context, op platform.OperatorPrincipal, action, rawSiteKey string) (*SiteRow, error) {
	siteKey, err := platform.ParseFleetID(rawSiteKey)
	if err != nil {
		return nil, err
	}
	if h.repo == nil {
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	row, err := h.repo.GetSiteByKey(ctx, siteKey)
	if err != nil {
		if err == ErrNotFound {
			return nil, platform.Fail(http.StatusNotFound, "not_found")
		}
		return nil, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	if !platform.Can(op, action, row.ID) {
		return nil, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	return row, nil
}

// resolveScope enforces operator site permissions for action and applies optional
// site=<site_key> or tag=<name> filters. Invalid site returns 400, unknown 404, unauthorized 403.
func (h *Handler) resolveScope(r *http.Request, op platform.OperatorPrincipal, action string) (siteScope, error) {
	if h.repo == nil {
		return siteScope{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}
	q := r.URL.Query()
	var filterSiteID int64
	if q.Has("site") {
		row, err := h.resolveSiteByKey(r.Context(), op, action, q.Get("site"))
		if err != nil {
			return siteScope{}, err
		}
		filterSiteID = row.ID
	}
	allSites, allowedIDs := platform.AllowedSiteIDs(op, action)
	if !allSites && len(allowedIDs) == 0 {
		return siteScope{}, platform.Fail(http.StatusForbidden, "not_allowed")
	}
	allowedSet := make(map[int64]bool, len(allowedIDs))
	for _, id := range allowedIDs {
		allowedSet[id] = true
	}
	filterTag := strings.TrimSpace(q.Get("tag"))
	if len(filterTag) > 64 {
		return siteScope{}, platform.Fail(http.StatusBadRequest, "invalid_input")
	}

	allRows, err := h.repo.ListSites(r.Context())
	if err != nil {
		return siteScope{}, platform.Fail(http.StatusServiceUnavailable, "service_unavailable")
	}

	out := siteScope{
		siteByID: make(map[int64]SiteRow),
		allSites: allSites && filterSiteID == 0 && filterTag == "",
	}
	for _, s := range allRows {
		if !allSites && !allowedSet[s.ID] {
			continue
		}
		if filterSiteID > 0 && s.ID != filterSiteID {
			continue
		}
		if filterTag != "" && !slices.Contains(s.Tags, filterTag) {
			continue
		}
		out.sites = append(out.sites, s)
		out.siteIDs = append(out.siteIDs, s.ID)
		out.siteByID[s.ID] = s
		if s.SiteKey != "" {
			out.siteKeys = append(out.siteKeys, s.SiteKey)
		}
	}
	if out.siteIDs == nil {
		out.siteIDs = []int64{}
	}
	return out, nil
}

type periodRange struct {
	name      string
	startDay  string
	endDay    string
	prevStart string
	prevEnd   string
	days      []string
}

func (h *Handler) resolvePeriod(raw string) (periodRange, error) {
	p := strings.TrimSpace(strings.ToLower(raw))
	if p == "" {
		p = "7d"
	}
	now := h.nowFn().In(h.loc())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, h.loc())
	var start time.Time
	var spanDays int
	switch p {
	case "today":
		start = today
		spanDays = 1
	case "7d":
		start = today.AddDate(0, 0, -6)
		spanDays = 7
	case "30d":
		start = today.AddDate(0, 0, -29)
		spanDays = 30
	case "month":
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, h.loc())
		spanDays = today.Day()
	default:
		return periodRange{}, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	days := make([]string, 0, spanDays)
	for d := start; !d.After(today); d = d.AddDate(0, 0, 1) {
		days = append(days, d.Format("2006-01-02"))
	}
	prevEnd := start.AddDate(0, 0, -1)
	prevStart := prevEnd.AddDate(0, 0, -(len(days) - 1))
	return periodRange{
		name:      p,
		startDay:  start.Format("2006-01-02"),
		endDay:    today.Format("2006-01-02"),
		prevStart: prevStart.Format("2006-01-02"),
		prevEnd:   prevEnd.Format("2006-01-02"),
		days:      days,
	}, nil
}

func (h *Handler) lastNDays(n int) []string {
	now := h.nowFn().In(h.loc())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, h.loc())
	start := today.AddDate(0, 0, -(n - 1))
	days := make([]string, 0, n)
	for i := 0; i < n; i++ {
		days = append(days, start.AddDate(0, 0, i).Format("2006-01-02"))
	}
	return days
}

func (h *Handler) todayUTCHourWindow() (startHour int64, endHour int64) {
	now := h.nowFn().In(h.loc())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, h.loc())
	next := today.AddDate(0, 0, 1)
	return today.UTC().Unix(), next.UTC().Unix()
}

type resolvedDevice struct {
	row        GateDeviceRow
	online     bool
	lastSeenAt int64
}

// resolveDeviceStates combines active DB device records with real-time presence
// from gatehub KV. Online state comes strictly from PresenceReader (false when
// unavailable); DB LastSeenAt (written by CheckpointOfflineGates) is only used
// as a display fallback for offline "last online" timestamps.
func (h *Handler) resolveDeviceStates(ctx context.Context, devices []GateDeviceRow) map[string]resolvedDevice {
	out := make(map[string]resolvedDevice, len(devices))
	if len(devices) == 0 {
		return out
	}
	ids := make([]string, 0, len(devices))
	for _, d := range devices {
		if d.Status == "active" && d.DeviceID != "" {
			ids = append(ids, d.DeviceID)
		}
	}
	var pres map[string]GatePresence
	if h.presence != nil && len(ids) > 0 {
		pres = h.presence.Presence(ctx, ids)
	}
	for _, d := range devices {
		if d.Status != "active" {
			continue
		}
		p := pres[d.DeviceID]
		lastSeen := d.LastSeenAt
		if p.LastSeenAt > lastSeen {
			lastSeen = p.LastSeenAt
		}
		cand := resolvedDevice{
			row:        d,
			online:     p.Online,
			lastSeenAt: lastSeen,
		}
		prev, exists := out[d.SiteKey]
		if !exists || (cand.online && !prev.online) || (cand.online == prev.online && cand.lastSeenAt > prev.lastSeenAt) {
			out[d.SiteKey] = cand
		}
	}
	return out
}

func isVersionSupported(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	_, err := compat.Check(trimmed)
	return err == nil
}

// upgradeAvailability compares current against latest when latestKnown is true.
// It returns nil (serialized as JSON null) when the latest release is unknown or
// either version is empty/unparseable.
func upgradeAvailability(current, latest string, latestKnown bool) *bool {
	if !latestKnown {
		return nil
	}
	if strings.TrimSpace(current) == "" || strings.TrimSpace(latest) == "" {
		return nil
	}
	curVer, err := compat.ParseVersion(current)
	if err != nil {
		return nil
	}
	latVer, err := compat.ParseVersion(latest)
	if err != nil {
		return nil
	}
	avail := curVer.Compare(latVer) < 0
	return &avail
}

func isBadHealth(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "bad", "error", "down", "incompatible", "unhealthy", "critical":
		return true
	default:
		return false
	}
}

func normalizeSiteHealth(s SiteRow, gateOnline bool) (health string, issue *string) {
	if !gateOnline {
		msg := "Gate 离线"
		return "offline", &msg
	}
	if isBadHealth(s.HealthStatus) {
		msg := s.HealthError
		if strings.TrimSpace(msg) == "" {
			msg = "站点健康异常"
		}
		return "bad", &msg
	}
	if strings.EqualFold(s.HealthStatus, "warn") || strings.EqualFold(s.HealthStatus, "degraded") || s.ConfigDriftCount > 0 {
		msg := s.HealthError
		if strings.TrimSpace(msg) == "" && s.ConfigDriftCount > 0 {
			msg = "配置存在偏差"
		} else if strings.TrimSpace(msg) == "" {
			msg = "站点存在警告"
		}
		return "warn", &msg
	}
	return "ok", nil
}

// resolveTodayRevenue enforces one unified rule for /sites and /supply/groups:
// return the summed amount when today's rows exist; when today has no traffic,
// return 0 only if Gate is online and collector is active, otherwise nil ("未知").
func resolveTodayRevenue(s SiteRow, gateOnline, hasToday bool, sum int64) *int64 {
	if hasToday {
		v := sum
		return &v
	}
	if gateOnline && s.CollectorState == fleetproto.CollectorStateActive {
		zero := int64(0)
		return &zero
	}
	return nil
}

func roundPct(num, den int64) *float64 {
	if den <= 0 {
		return nil
	}
	v := math.Round((float64(num)*10000)/float64(den)) / 100
	return &v
}

func computeDeltaPct(current, previous int64) *float64 {
	if previous <= 0 {
		return nil
	}
	v := math.Round((float64(current-previous)*10000)/float64(previous)) / 100
	return &v
}

// computeScaledCostMicros returns round(costMicros * targetRate / localRate) using big.Int.
func computeScaledCostMicros(costMicros, localRate, targetRate int64) int64 {
	if costMicros == 0 || localRate <= 0 {
		return costMicros
	}
	if targetRate == localRate {
		return costMicros
	}
	num := new(big.Int).Mul(big.NewInt(costMicros), big.NewInt(targetRate))
	den := big.NewInt(localRate)
	neg := num.Sign() < 0
	if neg {
		num.Neg(num)
	}
	half := new(big.Int).Quo(den, big.NewInt(2))
	num.Add(num, half)
	quot := new(big.Int).Quo(num, den)
	if neg {
		quot.Neg(quot)
	}
	if !quot.IsInt64() {
		if neg {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return quot.Int64()
}

func isRateMismatch(a fleetstore.SiteAccountRecord) bool {
	return a.UpstreamRateMicros != nil && *a.UpstreamRateMicros != a.RateMicros
}

func isDefaultRateUnsynced(a fleetstore.SiteAccountRecord) bool {
	return a.UpstreamRateMicros == nil && a.RateMicros == fleetstore.MicroScale
}

// effectiveOfficialRateMicros computes monthly_fee_micros * 1e6 / month_std_micros.
func effectiveOfficialRateMicros(monthlyFeeMicros *int64, monthStdMicros int64) *int64 {
	if monthlyFeeMicros == nil || *monthlyFeeMicros <= 0 || monthStdMicros <= 0 {
		return nil
	}
	num := new(big.Int).Mul(big.NewInt(*monthlyFeeMicros), big.NewInt(fleetstore.MicroScale))
	quot := new(big.Int).Quo(num, big.NewInt(monthStdMicros))
	if !quot.IsInt64() {
		return nil
	}
	v := quot.Int64()
	return &v
}

// isOfficialEffectiveRateDeviated reports |eff - local| / local > 20% using exact integers.
func isOfficialEffectiveRateDeviated(localRate int64, effRate *int64) bool {
	if effRate == nil || localRate <= 0 {
		return false
	}
	diff := *effRate - localRate
	if diff < 0 {
		diff = -diff
	}
	return diff*5 > localRate
}

func randomID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func formatUnixRFC3339Ptr(ts int64) *string {
	if ts <= 0 {
		return nil
	}
	s := time.Unix(ts, 0).UTC().Format(time.RFC3339)
	return &s
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func formatRateLabel(rateMicros int64) string {
	f := float64(rateMicros) / float64(fleetstore.MicroScale)
	return "×" + strconv.FormatFloat(math.Round(f*10000)/10000, 'f', -1, 64)
}
