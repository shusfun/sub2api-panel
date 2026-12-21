package pool

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

type ProxyWire struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	Protocol         string     `json:"protocol"`
	Host             string     `json:"host"`
	Port             int        `json:"port"`
	Username         *string    `json:"username"`
	Password         *string    `json:"password"`
	Status           string     `json:"status"`
	AccountCount     int64      `json:"account_count"`
	Latency          *float64   `json:"latency_ms"`
	LatencyStatus    string     `json:"latency_status"`
	LatencyCheckedAt *time.Time `json:"latency_checked_at,omitempty"`
	IPAddress        string     `json:"ip_address"`
	Country          string     `json:"country"`
	CountryCode      string     `json:"country_code"`
	Region           string     `json:"region"`
	City             string     `json:"city"`
	QualityStatus    string     `json:"quality_status"`
	QualityScore     *float64   `json:"quality_score"`
	QualityGrade     string     `json:"quality_grade"`
	QualitySummary   string     `json:"quality_summary"`
	QualityChecked   int64      `json:"quality_checked"`
	Expires          *time.Time `json:"expires_at"`
	Fallback         string     `json:"fallback_mode"`
	BackupProxyID    *int64     `json:"backup_proxy_id"`
	ExpiryWarnDays   int        `json:"expiry_warn_days"`
	Created          time.Time  `json:"created_at"`
	Updated          time.Time  `json:"updated_at"`
}

type ProxyView struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	Protocol         string     `json:"protocol"`
	Host             string     `json:"host"`
	Port             int        `json:"port"`
	HasAuth          bool       `json:"has_auth"`
	Status           string     `json:"status"`
	AccountCount     int64      `json:"account_count"`
	Latency          *float64   `json:"latency_ms"`
	LatencyStatus    string     `json:"latency_status"`
	LatencyCheckedAt *time.Time `json:"latency_checked_at,omitempty"`
	IPAddress        string     `json:"ip_address"`
	Country          string     `json:"country"`
	CountryCode      string     `json:"country_code"`
	Region           string     `json:"region"`
	City             string     `json:"city"`
	QualityStatus    string     `json:"quality_status"`
	QualityScore     *float64   `json:"quality_score"`
	QualityGrade     string     `json:"quality_grade"`
	QualitySummary   string     `json:"quality_summary"`
	QualityChecked   int64      `json:"quality_checked"`
	Expires          *time.Time `json:"expires_at"`
	Fallback         string     `json:"fallback_mode"`
	BackupProxyID    *int64     `json:"backup_proxy_id"`
	ExpiryWarnDays   int        `json:"expiry_warn_days"`
	Created          time.Time  `json:"created_at"`
	Updated          time.Time  `json:"updated_at"`
}

func ProjectProxy(proxy ProxyWire) (ProxyView, error) {
	if proxy.ID < 1 || proxy.Name == "" || proxy.Host == "" || proxy.Port < 1 || proxy.Port > 65535 ||
		proxy.AccountCount < 0 || proxy.ExpiryWarnDays < 0 ||
		proxy.Protocol != "http" && proxy.Protocol != "https" && proxy.Protocol != "socks5" && proxy.Protocol != "socks5h" ||
		proxy.Status != "active" && proxy.Status != "inactive" && proxy.Status != "expired" {
		return ProxyView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return ProxyView{
		ID: proxy.ID, Name: proxy.Name, Protocol: proxy.Protocol, Host: proxy.Host, Port: proxy.Port,
		HasAuth: proxy.Username != nil && *proxy.Username != "" || proxy.Password != nil && *proxy.Password != "",
		Status:  proxy.Status, AccountCount: proxy.AccountCount, Latency: proxy.Latency, LatencyStatus: proxy.LatencyStatus, LatencyCheckedAt: proxy.LatencyCheckedAt,
		IPAddress: proxy.IPAddress, Country: proxy.Country, CountryCode: proxy.CountryCode, Region: proxy.Region, City: proxy.City,
		QualityStatus: proxy.QualityStatus, QualityScore: proxy.QualityScore, QualityGrade: proxy.QualityGrade,
		QualitySummary: proxy.QualitySummary, QualityChecked: proxy.QualityChecked, Expires: proxy.Expires,
		Fallback: proxy.Fallback, BackupProxyID: proxy.BackupProxyID, ExpiryWarnDays: proxy.ExpiryWarnDays,
		Created: proxy.Created, Updated: proxy.Updated,
	}, nil
}

func projectPoolProxy(proxy sitecall.PoolProxyView) (ProxyView, error) {
	if proxy.ID < 1 || proxy.Name == "" || proxy.Host == "" || proxy.Port < 1 || proxy.Port > 65535 ||
		proxy.AccountCount < 0 || proxy.ExpiryWarnDays < 0 ||
		proxy.Protocol != "http" && proxy.Protocol != "https" && proxy.Protocol != "socks5" && proxy.Protocol != "socks5h" ||
		proxy.Status != "active" && proxy.Status != "inactive" && proxy.Status != "expired" {
		return ProxyView{}, platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return ProxyView{
		ID: proxy.ID, Name: proxy.Name, Protocol: proxy.Protocol, Host: proxy.Host, Port: proxy.Port,
		HasAuth: proxy.HasAuth,
		Status:  proxy.Status, AccountCount: proxy.AccountCount, Latency: proxy.Latency, LatencyStatus: proxy.LatencyStatus, LatencyCheckedAt: proxy.LatencyCheckedAt,
		IPAddress: proxy.IPAddress, Country: proxy.Country, CountryCode: proxy.CountryCode, Region: proxy.Region, City: proxy.City,
		QualityStatus: proxy.QualityStatus, QualityScore: proxy.QualityScore, QualityGrade: proxy.QualityGrade,
		QualitySummary: proxy.QualitySummary, QualityChecked: proxy.QualityChecked, Expires: proxy.Expires,
		Fallback: proxy.Fallback, BackupProxyID: proxy.BackupProxyID, ExpiryWarnDays: proxy.ExpiryWarnDays,
		Created: proxy.Created, Updated: proxy.Updated,
	}, nil
}

type proxyInput struct {
	Name           string  `json:"name,omitempty"`
	Protocol       string  `json:"protocol,omitempty"`
	Host           string  `json:"host,omitempty"`
	Port           int     `json:"port,omitempty"`
	Username       *string `json:"username,omitempty"`
	Password       *string `json:"password,omitempty"`
	Status         string  `json:"status,omitempty"`
	Expires        *int64  `json:"expires_at,omitempty"`
	Fallback       string  `json:"fallback_mode,omitempty"`
	BackupProxyID  *int64  `json:"backup_proxy_id,omitempty"`
	ExpiryWarnDays *int    `json:"expiry_warn_days,omitempty"`
	ClearExpires   bool    `json:"clear_expires,omitempty"`
	ClearBackup    bool    `json:"clear_backup_proxy_id,omitempty"`
	ClearAuth      bool    `json:"clear_auth,omitempty"`
}

func (input proxyInput) valid(create bool) bool {
	if create && (strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Host) == "" || input.Port < 1 || input.Port > 65535 ||
		input.Protocol != "http" && input.Protocol != "https" && input.Protocol != "socks5" && input.Protocol != "socks5h") {
		return false
	}
	if input.Name != "" && (strings.TrimSpace(input.Name) == "" || len(input.Name) > 100) ||
		input.Host != "" && (strings.TrimSpace(input.Host) == "" || len(input.Host) > 255) || input.Port < 0 || input.Port > 65535 ||
		input.Protocol != "" && input.Protocol != "http" && input.Protocol != "https" && input.Protocol != "socks5" && input.Protocol != "socks5h" ||
		input.Status != "" && input.Status != "active" && input.Status != "inactive" ||
		input.Fallback != "" && input.Fallback != "none" && input.Fallback != "proxy" && input.Fallback != "direct" ||
		input.BackupProxyID != nil && *input.BackupProxyID < 1 || input.Expires != nil && *input.Expires < 0 ||
		input.ExpiryWarnDays != nil && *input.ExpiryWarnDays < 0 || input.Username != nil && len(*input.Username) > 255 || input.Password != nil && len(*input.Password) > 1024 {
		return false
	}
	return true
}

func (h *handler) registerProxyRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api/admin/proxies", false, h.adminProxies)
	h.s.Route(mux, "GET /api/admin/proxies/{id}", false, h.adminProxy)
	h.s.Route(mux, "POST /api/admin/proxies", false, h.createProxy)
	h.s.Route(mux, "PUT /api/admin/proxies/{id}", false, h.updateProxy)
	h.s.Route(mux, "DELETE /api/admin/proxies/{id}", false, h.deleteProxy)
	h.s.Route(mux, "POST /api/admin/proxies/{id}/test", false, h.testProxy)
	h.s.Route(mux, "POST /api/admin/proxies/{id}/quality-check", false, h.checkProxyQuality)
	h.s.Route(mux, "GET /api/admin/proxies/{id}/stats", false, h.proxyStats)
	h.s.Route(mux, "GET /api/admin/proxies/{id}/accounts", false, h.proxyAccounts)
	h.s.Route(mux, "POST /api/admin/proxies/batch-delete", false, h.batchDeleteProxies)
	h.s.Route(mux, "POST /api/admin/proxies/batch", false, h.batchCreateProxies)
	h.s.Route(mux, "POST /api/admin/proxies/import", false, h.importProxies)
	h.s.Route(mux, "GET /api/admin/proxies/export", false, h.exportProxies)
}

func (h *handler) adminProxies(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	page, params, err := platform.ListQuery(r, "search", "protocol", "status", "sort_by", "sort_order")
	if err != nil {
		return err
	}
	rows, err := siteQueryPage(h, r.Context(), siteID, "pool.proxies.list", page, params, projectPoolProxy)
	return platform.Send(w, http.StatusOK, rows, err)
}

func (h *handler) adminProxy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	proxy, err := siteQueryAs[sitecall.PoolProxyView](h, r.Context(), siteID, "pool.proxy.get", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if proxy.ID != id {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	view, err := projectPoolProxy(proxy)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) createProxy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[proxyInput](r)
	if err != nil || !input.valid(true) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	proxy, err := siteMutateAs[sitecall.PoolProxyView](h, r.Context(), siteID, "pool.proxy.create", nil, nil, input, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	view, err := projectPoolProxy(proxy)
	return platform.Send(w, http.StatusCreated, view, err)
}

func (h *handler) updateProxy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[proxyInput](r)
	if err != nil || !input.valid(false) {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	body := map[string]any{}
	if input.Name != "" {
		body["name"] = input.Name
	}
	if input.Protocol != "" {
		body["protocol"] = input.Protocol
	}
	if input.Host != "" {
		body["host"] = input.Host
	}
	if input.Port != 0 {
		body["port"] = input.Port
	}
	if input.Username != nil {
		body["username"] = *input.Username
	}
	if input.Password != nil {
		body["password"] = *input.Password
	}
	if input.Status != "" {
		body["status"] = input.Status
	}
	if input.Expires != nil {
		body["expires_at"] = *input.Expires
	} else if input.ClearExpires {
		body["expires_at"] = nil
	}
	if input.Fallback != "" {
		body["fallback_mode"] = input.Fallback
	}
	if input.BackupProxyID != nil {
		body["backup_proxy_id"] = *input.BackupProxyID
	} else if input.ClearBackup {
		body["backup_proxy_id"] = nil
	}
	if input.ExpiryWarnDays != nil {
		body["expiry_warn_days"] = *input.ExpiryWarnDays
	}
	if input.ClearAuth {
		body["username"] = ""
		body["password"] = ""
	}
	proxy, err := siteMutateAs[sitecall.PoolProxyView](h, r.Context(), siteID, "pool.proxy.update", idPathParams(id), nil, body, "", poolWriteTimeout)
	if err != nil {
		return err
	}
	if proxy.ID != id {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	view, err := projectPoolProxy(proxy)
	return platform.Send(w, http.StatusOK, view, err)
}

func (h *handler) deleteProxy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	_, err = siteMutateAs[sitecall.PoolEmptyResult](h, r.Context(), siteID, "pool.proxy.delete", idPathParams(id), nil, nil, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, struct{}{}, err)
}

func (h *handler) testProxy(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	result, err := siteMutateAs[sitecall.PoolProxyTestView](h, r.Context(), siteID, "pool.proxy.test", idPathParams(id), nil, nil, "", poolSyncTimeout)
	if err != nil {
		return err
	}
	if result.Latency != nil && *result.Latency < 0 {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, result, nil)
}

func (h *handler) checkProxyQuality(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	result, err := siteMutateAs[sitecall.PoolProxyQualityView](h, r.Context(), siteID, "pool.proxy.quality_check", idPathParams(id), nil, nil, "", poolSyncTimeout)
	if err != nil {
		return err
	}
	if result.ProxyID != id || result.Score < 0 || result.Score > 100 || result.Passed < 0 || result.Warnings < 0 || result.Failed < 0 {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, result, nil)
}

func (h *handler) proxyStats(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	result, err := siteQueryAs[sitecall.PoolProxyStatsView](h, r.Context(), siteID, "pool.proxy.stats", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	if result.Accounts < 0 || result.ActiveAccounts < 0 || result.Requests < 0 || result.SuccessRate < 0 || result.SuccessRate > 100 || result.Latency < 0 {
		return platform.Fail(http.StatusBadGateway, "invalid_upstream")
	}
	return platform.Send(w, http.StatusOK, result, nil)
}

func (h *handler) proxyAccounts(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	id, err := platform.PathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := siteQueryAs[[]sitecall.PoolProxyAccountView](h, r.Context(), siteID, "pool.proxy.accounts", idPathParams(id), nil, poolReadTimeout)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ID < 1 || row.Name == "" {
			return platform.Fail(http.StatusBadGateway, "invalid_upstream")
		}
	}
	return platform.Send(w, http.StatusOK, rows, nil)
}

func (h *handler) batchDeleteProxies(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		IDs []int64 `json:"ids"`
	}](r)
	if err != nil || len(input.IDs) == 0 || len(input.IDs) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, id := range input.IDs {
		if id < 1 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	result, err := siteMutateAs[sitecall.PoolProxyBatchDeleteView](h, r.Context(), siteID, "pool.proxies.batch_delete", nil, nil, input, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) batchCreateProxies(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		Proxies []proxyInput `json:"proxies"`
		TOTP    string       `json:"totp,omitempty"`
	}](r)
	if err != nil || len(input.Proxies) == 0 || len(input.Proxies) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	for _, proxy := range input.Proxies {
		if !proxy.valid(true) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	result, err := siteMutateAs[sitecall.PoolProxyBatchCreateView](h, r.Context(), siteID, "pool.proxies.batch_create", nil, nil, map[string]any{"proxies": input.Proxies}, "", poolWriteTimeout)
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) importProxies(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolWrite)
	if err != nil {
		return err
	}
	var input struct {
		Proxies []proxyInput `json:"proxies"`
		TOTP    string       `json:"totp,omitempty"`
	}
	if err := platform.DecodeBodyInto(r, &input); err != nil || len(input.Proxies) == 0 || len(input.Proxies) > 100 {
		return platform.Fail(http.StatusBadRequest, "invalid_input")
	}
	rows := make([]map[string]any, 0, len(input.Proxies))
	for _, proxy := range input.Proxies {
		if !proxy.valid(true) {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		status := proxy.Status
		if status == "" {
			status = "active"
		}
		row := map[string]any{
			"name":     strings.TrimSpace(proxy.Name),
			"protocol": proxy.Protocol,
			"host":     strings.TrimSpace(proxy.Host),
			"port":     proxy.Port,
			"status":   status,
		}
		if proxy.Username != nil && *proxy.Username != "" {
			row["username"] = *proxy.Username
		}
		if proxy.Password != nil && *proxy.Password != "" {
			row["password"] = *proxy.Password
		}
		if proxy.Expires != nil {
			row["expires_at"] = *proxy.Expires
		}
		if proxy.Fallback != "" {
			row["fallback_mode"] = proxy.Fallback
		}
		if proxy.ExpiryWarnDays != nil {
			row["expiry_warn_days"] = *proxy.ExpiryWarnDays
		}
		rows = append(rows, row)
	}
	if err := h.s.RequireOptionalStepUp(r, a, input.TOTP); err != nil {
		return err
	}
	payload := map[string]any{
		"data": map[string]any{
			"type":        "sub2api-data",
			"version":     1,
			"exported_at": time.Now().UTC().Format(time.RFC3339),
			"proxies":     rows,
			"accounts":    []any{},
		},
	}
	result, err := siteMutateAs[sitecall.PoolProxyImportView](h, r.Context(), siteID, "pool.proxies.data_import", nil, nil, payload, "", poolSyncTimeout)
	return platform.Send(w, http.StatusOK, result, err)
}

func (h *handler) exportProxies(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolvePoolSite(r, a.Operator, platform.ActionPoolRead)
	if err != nil {
		return err
	}
	query := url.Values{}
	if rawIDs := strings.TrimSpace(r.URL.Query().Get("ids")); rawIDs != "" {
		parts := strings.Split(rawIDs, ",")
		if len(parts) > 1000 {
			return platform.Fail(http.StatusBadRequest, "invalid_input")
		}
		cleanIDs := make([]string, 0, len(parts))
		for _, part := range parts {
			id, pErr := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if pErr != nil || id < 1 {
				return platform.Fail(http.StatusBadRequest, "invalid_input")
			}
			cleanIDs = append(cleanIDs, strconv.FormatInt(id, 10))
		}
		query.Set("ids", strings.Join(cleanIDs, ","))
	} else {
		_, params, qErr := platform.ListQuery(r, "search", "protocol", "status", "sort_by", "sort_order")
		if qErr != nil {
			return qErr
		}
		query = params
	}
	exported, err := siteQueryAs[sitecall.PoolProxyExportView](h, r.Context(), siteID, "pool.proxies.data_export", nil, query, poolReadTimeout)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return platform.Send(w, http.StatusOK, exported, nil)
}
