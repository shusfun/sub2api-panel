package system

import (
	"net/http"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

var buildVersion atomic.Value

func init() {
	buildVersion.Store("dev")
}

// SetBuildVersion configures the panel version reported by system tools.
func SetBuildVersion(v string) {
	if v != "" {
		buildVersion.Store(v)
	}
}

func currentBuildVersion() string {
	if v, ok := buildVersion.Load().(string); ok && v != "" {
		return v
	}
	return "dev"
}

// 站点设置里不属于「字段读写」的操作：邮件测试与模板、管理密钥状态、面板连接。
func (h *handler) adminSettingToolRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "POST /api/admin/settings-tools/mail/test-connection", false, h.testMailConnection)
	h.s.Route(mux, "POST /api/admin/settings-tools/mail/send-test", false, h.sendTestMail)
	h.s.Route(mux, "GET /api/admin/settings-tools/mail/templates", false, h.mailTemplates)
	h.s.Route(mux, "GET /api/admin/settings-tools/mail/templates/{event}/{locale}", false, h.mailTemplate)
	h.s.Route(mux, "PUT /api/admin/settings-tools/mail/templates/{event}/{locale}", false, h.saveMailTemplate)
	h.s.Route(mux, "POST /api/admin/settings-tools/mail/templates/{event}/{locale}/preview", false, h.previewMailTemplate)
	h.s.Route(mux, "POST /api/admin/settings-tools/mail/templates/{event}/{locale}/restore", false, h.restoreMailTemplate)

	h.s.Route(mux, "GET /api/admin/settings-tools/system", false, h.systemVersions)
	h.s.Route(mux, "POST /api/admin/settings-tools/system/{action}", false, h.officialSystemAction)
	h.s.Route(mux, "GET /api/admin/settings-tools/panel-update", false, h.panelUpdateStatus)
	h.s.Route(mux, "GET /api/admin/settings-tools/panel-update/release", false, h.panelUpdateCheck)
	h.s.Route(mux, "POST /api/admin/settings-tools/panel-update", false, h.panelUpdateSubmit)
	h.s.Route(mux, "GET /api/admin/settings-tools/admin-key", false, h.adminKeyStatus)
	h.s.Route(mux, "POST /api/admin/settings-tools/admin-key/rotate", false, h.changeLegacyAdminKey)
	h.s.Route(mux, "DELETE /api/admin/settings-tools/admin-key", false, h.changeLegacyAdminKey)
	h.s.Route(mux, "GET /api/admin/settings-tools/access-keys", false, h.scopedAdminKeys)
	h.s.Route(mux, "POST /api/admin/settings-tools/access-keys", false, h.scopedAdminKeys)
	h.s.Route(mux, "PUT /api/admin/settings-tools/access-keys/{id}", false, h.scopedAdminKeys)
	h.s.Route(mux, "DELETE /api/admin/settings-tools/access-keys/{id}", false, h.scopedAdminKeys)
	h.s.Route(mux, "POST /api/admin/settings-tools/access-keys/{id}/{action}", false, h.scopedAdminKeys)
	h.s.Route(mux, "DELETE /api/admin/settings-tools/access-keys/{id}/{action}", false, h.scopedAdminKeys)
	h.s.Route(mux, "GET /api/admin/settings-tools/connection", false, h.connectionInfo)
}

type mailProbe struct {
	Email    string `json:"email,omitempty"`
	Host     string `json:"smtp_host,omitempty"`
	Port     int    `json:"smtp_port,omitempty"`
	Username string `json:"smtp_username,omitempty"`
	Password string `json:"smtp_password,omitempty"`
	From     string `json:"smtp_from_email,omitempty"`
	FromName string `json:"smtp_from_name,omitempty"`
	TLS      *bool  `json:"smtp_use_tls,omitempty"`
}

func readMailProbe(r *http.Request, needEmail bool) (mailProbe, error) {
	input, err := platform.DecodeBody[mailProbe](r)
	if err != nil || len(input.Host) > 255 || input.Port < 0 || input.Port > 65535 || len(input.Username) > 255 ||
		len(input.Password) > 1024 || len(input.From) > 320 || len(input.FromName) > 200 ||
		needEmail != (input.Email != "") || needEmail && !platform.ValidEmail(input.Email) {
		return input, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	return input, nil
}

func (h *handler) testMailConnection(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := readMailProbe(r, false)
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.mail.test_smtp", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) sendTestMail(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := readMailProbe(r, true)
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.mail.send_test", nil, nil, input, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

var templateEventPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var templateLocalePattern = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)

func templateParams(r *http.Request) (map[string]string, error) {
	event, locale := r.PathValue("event"), r.PathValue("locale")
	if !templateEventPattern.MatchString(event) || !templateLocalePattern.MatchString(locale) {
		return nil, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	return map[string]string{"event": event, "locale": locale}, nil
}

func (h *handler) mailTemplates(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.MailTemplatesListView](h.s, r.Context(), siteID, "system.mail.templates.list", nil, nil)
	if err == nil && (len(data.Events) > 200 || len(data.Locales) > 20 || len(data.Templates) > 4000) {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) mailTemplate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	params, err := templateParams(r)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.MailTemplateView](h.s, r.Context(), siteID, "system.mail.templates.get", params, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

type mailTemplateInput struct {
	Subject string `json:"subject"`
	HTML    string `json:"html"`
}

func readMailTemplate(r *http.Request) (mailTemplateInput, error) {
	input, err := platform.DecodeBody[mailTemplateInput](r)
	if err != nil || strings.TrimSpace(input.Subject) == "" || len(input.Subject) > 500 || input.HTML == "" || len(input.HTML) > settingLongLimit {
		return input, platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	return input, nil
}

func (h *handler) saveMailTemplate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	params, err := templateParams(r)
	if err != nil {
		return err
	}
	input, err := readMailTemplate(r)
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.mail.templates.save", params, nil, input, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) previewMailTemplate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	params, err := templateParams(r)
	if err != nil {
		return err
	}
	input, err := readMailTemplate(r)
	if err != nil {
		return err
	}
	data, err := siteMutateAs[sitecall.MailTemplatePreviewView](h.s, r.Context(), siteID, "system.mail.templates.preview", nil, nil, struct {
		Event   string `json:"event"`
		Locale  string `json:"locale"`
		Subject string `json:"subject"`
		HTML    string `json:"html"`
	}{params["event"], params["locale"], input.Subject, input.HTML}, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) restoreMailTemplate(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	params, err := templateParams(r)
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.mail.templates.restore", params, nil, struct{}{}, "")
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) adminKeyStatus(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	legacy, err := siteQueryAs[sitecall.AdminKeyStatusView](h.s, r.Context(), siteID, "system.admin_key.get", nil, nil)
	if err != nil {
		return err
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Legacy bool   `json:"legacy_exists"`
		Masked string `json:"legacy_masked"`
	}{legacy.Exists, legacy.Masked})
	return nil
}

func (h *handler) changeLegacyAdminKey(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		TOTP string `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	if r.Method == http.MethodDelete {
		_, err := siteMutateAs[sitecall.AckView](h.s, r.Context(), siteID, "system.admin_key.delete", nil, nil, nil, "")
		return platform.Send(w, http.StatusOK, struct{}{}, err)
	}
	result, err := siteMutateAs[sitecall.PlainKeyView](h.s, r.Context(), siteID, "system.admin_key.rotate", nil, nil, nil, "")
	if err == nil && result.Key == "" {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	w.Header().Set("Cache-Control", "no-store")
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) connectionInfo(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if !platform.CanAny(a.Operator, platform.ActionSiteRead) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	totalSites := 0
	onlineGates := 0
	if h.s.Database != nil {
		if n, err := h.s.Database.Site.Query().Count(r.Context()); err == nil {
			totalSites = n
		}
		cutoff := time.Now().Add(-fleetproto.OfflineAfter).Unix()
		if n, err := h.s.Database.GateDevice.Query().
			Where(gatedevice.StatusEQ(gatedevice.StatusActive), gatedevice.LastSeenAtGTE(cutoff)).
			Count(r.Context()); err == nil {
			onlineGates = n
		}
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Mode        string `json:"mode"`
		Origin      string `json:"origin"`
		SitesTotal  int    `json:"sites_total"`
		GatesOnline int    `json:"gates_online"`
	}{
		Mode:        "center",
		Origin:      h.s.Origin,
		SitesTotal:  totalSites,
		GatesOnline: onlineGates,
	})
	return nil
}

func (h *handler) systemVersions(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	if !platform.CanAny(a.Operator, platform.ActionSiteRead) {
		return platform.Fail(http.StatusForbidden, "not_allowed")
	}
	var upstream *sitecall.SystemVersionCheckView
	if r.URL.Query().Has("site_key") || r.URL.Query().Has("site") || r.URL.Query().Has("site_id") {
		siteID, err := h.resolveSiteRead(r, a)
		if err != nil {
			return err
		}
		if data, qErr := siteQueryAs[sitecall.SystemVersionCheckView](h.s, r.Context(), siteID, "system.check_updates", nil, nil); qErr == nil {
			upstream = &data
		}
	} else if siteID, err := h.resolveSiteRead(r, a); err == nil {
		if data, qErr := siteQueryAs[sitecall.SystemVersionCheckView](h.s, r.Context(), siteID, "system.check_updates", nil, nil); qErr == nil {
			upstream = &data
		}
	}
	platform.WriteJSON(w, http.StatusOK, struct {
		Panel    string                           `json:"panel_version"`
		Commit   string                           `json:"panel_commit"`
		Upstream *sitecall.SystemVersionCheckView `json:"upstream,omitempty"`
	}{currentBuildVersion(), platform.BuildCommit(), upstream})
	return nil
}

func (h *handler) officialSystemAction(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	action := r.PathValue("action")
	switch action {
	case "update", "rollback", "restart":
	default:
		return platform.Fail(http.StatusNotFound, "not_found")
	}
	input, err := platform.DecodeBody[struct {
		TOTP string `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	result, err := siteMutateAs[sitecall.SystemActionResultView](h.s, r.Context(), siteID, "system.action."+action, nil, nil, struct{}{}, "")
	return platform.Send(w, http.StatusOK, result, err)
}
