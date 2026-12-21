package sitecall

import (
	"encoding/json"
	"time"
)

// PoolChannelView holds an allowlisted channel record.
type PoolChannelView struct {
	ID                 int64                        `json:"id"`
	Name               string                       `json:"name"`
	Description        string                       `json:"description"`
	Status             string                       `json:"status"`
	BillingModelSource string                       `json:"billing_model_source"`
	RestrictModels     bool                         `json:"restrict_models"`
	GroupIDs           []int64                      `json:"group_ids"`
	ModelPricing       []PoolModelPricing           `json:"model_pricing"`
	ModelMapping       map[string]map[string]string `json:"model_mapping"`
	ApplyToAccountStat bool                         `json:"apply_pricing_to_account_stats"`
	CreatedAt          string                       `json:"created_at"`
	UpdatedAt          string                       `json:"updated_at"`
}

// PoolChannelModelPricingView holds default pricing lookup for one model.
type PoolChannelModelPricingView struct {
	Found           bool     `json:"found"`
	InputPrice      *float64 `json:"input_price,omitempty"`
	OutputPrice     *float64 `json:"output_price,omitempty"`
	CacheWritePrice *float64 `json:"cache_write_price,omitempty"`
	CacheReadPrice  *float64 `json:"cache_read_price,omitempty"`
}

// PoolMonitorSummaryView holds a public/admin channel monitor summary.
type PoolMonitorSummaryView struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Provider     string  `json:"provider"`
	GroupName    string  `json:"group_name"`
	PrimaryModel string  `json:"primary_model"`
	Status       string  `json:"primary_status"`
	Latency      *int    `json:"primary_latency_ms"`
	Uptime       float64 `json:"availability_7d"`
}

// PoolMonitorRuleView holds an admin channel monitor rule (masked api_key only).
type PoolMonitorRuleView struct {
	PoolMonitorSummaryView
	APIMode  string   `json:"api_mode"`
	Endpoint string   `json:"endpoint"`
	Key      string   `json:"api_key_masked"`
	Models   []string `json:"extra_models"`
	Enabled  bool     `json:"enabled"`
	Interval int      `json:"interval_seconds"`
	Jitter   int      `json:"jitter_seconds"`
	Check    string   `json:"check_mode"`
	Account  *int64   `json:"account_id"`
}

// PoolMonitorHealthItem holds a single matrix health record.
type PoolMonitorHealthItem struct {
	Platform string `json:"platform"`
	GroupID  *int64 `json:"group_id,omitempty"`
	Group    string `json:"group_name"`
	Health   struct {
		Overall string   `json:"overall"`
		Score   *float64 `json:"score"`
	} `json:"health"`
}

// PoolMonitorMatrixView wraps monitor v2 matrix items.
type PoolMonitorMatrixView struct {
	Items []PoolMonitorHealthItem `json:"items"`
}

// PoolMonitorPublicListView wraps public v1 monitor items.
type PoolMonitorPublicListView struct {
	Items []PoolMonitorSummaryView `json:"items"`
}

// PoolPublicSettingsView exposes only monitor feature flags from /settings/public.
type PoolPublicSettingsView struct {
	ChannelMonitor bool   `json:"channel_monitor_enabled"`
	MonitorMode    string `json:"channel_monitor_mode"`
}

// PoolProxyView holds a sanitized proxy record (never username/password!).
type PoolProxyView struct {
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

// PoolProxyTestView holds proxy test outcome.
type PoolProxyTestView struct {
	Success   bool   `json:"success"`
	Message   string `json:"message"`
	Latency   *int64 `json:"latency_ms,omitempty"`
	IPAddress string `json:"ip_address,omitempty"`
	City      string `json:"city,omitempty"`
	Region    string `json:"region,omitempty"`
	Country   string `json:"country,omitempty"`
	Code      string `json:"country_code,omitempty"`
}

// PoolProxyQualityView holds proxy quality check outcome.
type PoolProxyQualityView struct {
	ProxyID     int64   `json:"proxy_id"`
	Score       float64 `json:"score"`
	Grade       string  `json:"grade"`
	Summary     string  `json:"summary"`
	ExitIP      string  `json:"exit_ip,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"country_code,omitempty"`
	Passed      int     `json:"passed_count"`
	Warnings    int     `json:"warn_count"`
	Failed      int     `json:"failed_count"`
	Message     string  `json:"message,omitempty"`
}

// PoolProxyStatsView holds proxy stats.
type PoolProxyStatsView struct {
	Accounts       int64   `json:"total_accounts"`
	ActiveAccounts int64   `json:"active_accounts"`
	Requests       int64   `json:"total_requests"`
	SuccessRate    float64 `json:"success_rate"`
	Latency        float64 `json:"average_latency"`
}

// PoolProxyAccountView holds minimal account info bound to a proxy.
type PoolProxyAccountView struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Platform string  `json:"platform"`
	Type     string  `json:"type"`
	Notes    *string `json:"notes"`
}

// PoolProxyBatchDeleteView holds batch proxy deletion outcome.
type PoolProxyBatchDeleteView struct {
	Deleted []int64 `json:"deleted_ids"`
	Skipped []struct {
		ID     int64  `json:"id"`
		Reason string `json:"reason"`
	} `json:"skipped"`
}

// PoolProxyBatchCreateView holds batch proxy creation counts.
type PoolProxyBatchCreateView struct {
	Created int `json:"created"`
	Skipped int `json:"skipped"`
}

// PoolProxyExportRow holds sanitized proxy metadata for export (never username, password, or proxy_key).
type PoolProxyExportRow struct {
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	Host            string `json:"host"`
	Port            int    `json:"port"`
	HasAuth         bool   `json:"has_auth"`
	Status          string `json:"status"`
	ExpiresAt       *int64 `json:"expires_at,omitempty"`
	FallbackMode    string `json:"fallback_mode,omitempty"`
	BackupProxyName string `json:"backup_proxy_name,omitempty"`
	ExpiryWarnDays  int    `json:"expiry_warn_days,omitempty"`
}

// PoolProxyExportView is the allowlisted proxy data export bundle view.
type PoolProxyExportView struct {
	Type       string               `json:"type"`
	Version    int                  `json:"version"`
	ExportedAt string               `json:"exported_at"`
	Proxies    []PoolProxyExportRow `json:"proxies"`
}

// PoolProxyImportErrorView holds a redacted proxy import error entry.
type PoolProxyImportErrorView struct {
	Kind    string `json:"kind,omitempty"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
}

// PoolProxyImportView summarizes official proxies/data import counts.
type PoolProxyImportView struct {
	Created int                        `json:"proxy_created"`
	Reused  int                        `json:"proxy_reused"`
	Failed  int                        `json:"proxy_failed"`
	Errors  []PoolProxyImportErrorView `json:"errors,omitempty"`
}

// PoolPassthroughRuleView holds an allowlisted error passthrough rule.
type PoolPassthroughRuleView struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Enabled         bool     `json:"enabled"`
	Priority        int      `json:"priority"`
	ErrorCodes      []int    `json:"error_codes"`
	Keywords        []string `json:"keywords"`
	MatchMode       string   `json:"match_mode"`
	Platforms       []string `json:"platforms"`
	PassthroughCode bool     `json:"passthrough_code"`
	ResponseCode    *int     `json:"response_code"`
	PassthroughBody bool     `json:"passthrough_body"`
	CustomMessage   *string  `json:"custom_message"`
	SkipMonitoring  bool     `json:"skip_monitoring"`
	Description     *string  `json:"description"`
	UpdatedAt       string   `json:"updated_at"`
}

// PoolTLSProfileView holds an allowlisted TLS fingerprint profile.
type PoolTLSProfileView struct {
	ID                  int64    `json:"id"`
	Name                string   `json:"name"`
	Description         *string  `json:"description"`
	EnableGREASE        bool     `json:"enable_grease"`
	CipherSuites        []uint16 `json:"cipher_suites"`
	Curves              []uint16 `json:"curves"`
	PointFormats        []uint16 `json:"point_formats"`
	SignatureAlgorithms []uint16 `json:"signature_algorithms"`
	ALPNProtocols       []string `json:"alpn_protocols"`
	SupportedVersions   []uint16 `json:"supported_versions"`
	KeyShareGroups      []uint16 `json:"key_share_groups"`
	PSKModes            []uint16 `json:"psk_modes"`
	Extensions          []uint16 `json:"extensions"`
	UpdatedAt           string   `json:"updated_at"`
}

func registerPoolInfra(r *Registry) {
	// Channels & monitors
	r.MustRegister("pool.channels.list", mapData[PoolPage[PoolChannelView]])
	r.MustRegister("pool.channel.get", mapData[PoolChannelView])
	r.MustRegister("pool.channel.create", mapData[PoolChannelView])
	r.MustRegister("pool.channel.update", mapData[PoolChannelView])
	r.MustRegister("pool.channel.delete", mapPoolEmpty)
	r.MustRegister("pool.channel.model_pricing", mapData[PoolChannelModelPricingView])
	r.MustRegister("pool.channel.sync_models", mapData[PoolModelsListView])
	r.MustRegister("pool.monitor.rules.list", mapData[PoolPage[PoolMonitorSummaryView]])
	r.MustRegister("pool.monitor.rule.get", mapData[PoolMonitorRuleView])
	r.MustRegister("pool.monitor.rule.create", mapData[PoolMonitorRuleView])
	r.MustRegister("pool.monitor.rule.update", mapData[PoolMonitorRuleView])
	r.MustRegister("pool.monitor.rule.delete", mapPoolEmpty)
	r.MustRegister("pool.monitor.matrix", mapData[PoolMonitorMatrixView])
	r.MustRegister("pool.monitor.public", mapData[PoolMonitorPublicListView])
	r.MustRegister("pool.settings.public", mapData[PoolPublicSettingsView])

	// Proxies
	r.MustRegister("pool.proxies.list", mapPoolProxiesPage)
	r.MustRegister("pool.proxy.get", mapPoolProxy)
	r.MustRegister("pool.proxy.create", mapPoolProxy)
	r.MustRegister("pool.proxy.update", mapPoolProxy)
	r.MustRegister("pool.proxy.delete", mapPoolEmpty)
	r.MustRegister("pool.proxy.test", mapData[PoolProxyTestView])
	r.MustRegister("pool.proxy.quality_check", mapData[PoolProxyQualityView])
	r.MustRegister("pool.proxy.stats", mapData[PoolProxyStatsView])
	r.MustRegister("pool.proxy.accounts", mapData[[]PoolProxyAccountView])
	r.MustRegister("pool.proxies.batch_delete", mapData[PoolProxyBatchDeleteView])
	r.MustRegister("pool.proxies.batch_create", mapData[PoolProxyBatchCreateView])
	r.MustRegister("pool.proxies.data_export", mapPoolProxiesDataExport)
	r.MustRegister("pool.proxies.data_import", mapPoolProxiesDataImport)

	// Upstream rules & TLS profiles
	r.MustRegister("pool.passthrough.list", mapData[[]PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.get", mapData[PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.create", mapData[PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.update", mapData[PoolPassthroughRuleView])
	r.MustRegister("pool.passthrough.delete", mapPoolEmpty)
	r.MustRegister("pool.tls_profiles.list", mapData[[]PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.get", mapData[PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.create", mapData[PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.update", mapData[PoolTLSProfileView])
	r.MustRegister("pool.tls_profile.delete", mapPoolEmpty)
}

type officialProxyWire struct {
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

func convertOfficialProxy(p officialProxyWire) PoolProxyView {
	hasAuth := (p.Username != nil && *p.Username != "") || (p.Password != nil && *p.Password != "")
	return PoolProxyView{
		ID:               p.ID,
		Name:             p.Name,
		Protocol:         p.Protocol,
		Host:             p.Host,
		Port:             p.Port,
		HasAuth:          hasAuth,
		Status:           p.Status,
		AccountCount:     p.AccountCount,
		Latency:          p.Latency,
		LatencyStatus:    p.LatencyStatus,
		LatencyCheckedAt: p.LatencyCheckedAt,
		IPAddress:        p.IPAddress,
		Country:          p.Country,
		CountryCode:      p.CountryCode,
		Region:           p.Region,
		City:             p.City,
		QualityStatus:    p.QualityStatus,
		QualityScore:     p.QualityScore,
		QualityGrade:     p.QualityGrade,
		QualitySummary:   p.QualitySummary,
		QualityChecked:   p.QualityChecked,
		Expires:          p.Expires,
		Fallback:         p.Fallback,
		BackupProxyID:    p.BackupProxyID,
		ExpiryWarnDays:   p.ExpiryWarnDays,
		Created:          p.Created,
		Updated:          p.Updated,
	}
}

func mapPoolProxy(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[officialProxyWire](raw)
	if err != nil {
		return nil, err
	}
	return convertOfficialProxy(src), nil
}

func mapPoolProxiesPage(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[PoolPage[officialProxyWire]](raw)
	if err != nil {
		return nil, err
	}
	items := make([]PoolProxyView, 0, len(src.Items))
	for _, p := range src.Items {
		items = append(items, convertOfficialProxy(p))
	}
	return PoolPage[PoolProxyView]{Items: items, Pages: src.Pages, Total: src.Total}, nil
}

func mapPoolProxiesDataExport(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		ExportedAt string `json:"exported_at"`
		Proxies    []struct {
			Name            string  `json:"name"`
			Protocol        string  `json:"protocol"`
			Host            string  `json:"host"`
			Port            int     `json:"port"`
			Username        *string `json:"username"`
			Password        *string `json:"password"`
			Status          string  `json:"status"`
			ExpiresAt       *int64  `json:"expires_at"`
			FallbackMode    string  `json:"fallback_mode"`
			BackupProxyName string  `json:"backup_proxy_name"`
			ExpiryWarnDays  int     `json:"expiry_warn_days"`
		} `json:"proxies"`
	}](raw)
	if err != nil {
		return nil, err
	}
	rows := make([]PoolProxyExportRow, 0, len(src.Proxies))
	for _, p := range src.Proxies {
		if p.Host == "" || p.Port < 1 || p.Port > 65535 || p.ExpiryWarnDays < 0 ||
			(p.Protocol != "http" && p.Protocol != "https" && p.Protocol != "socks5" && p.Protocol != "socks5h") {
			return nil, ErrInvalidPayload
		}
		hasAuth := (p.Username != nil && *p.Username != "") || (p.Password != nil && *p.Password != "")
		status := p.Status
		if status != "active" && status != "inactive" && status != "expired" {
			status = "active"
		}
		rows = append(rows, PoolProxyExportRow{
			Name:            p.Name,
			Protocol:        p.Protocol,
			Host:            p.Host,
			Port:            p.Port,
			HasAuth:         hasAuth,
			Status:          status,
			ExpiresAt:       p.ExpiresAt,
			FallbackMode:    p.FallbackMode,
			BackupProxyName: p.BackupProxyName,
			ExpiryWarnDays:  p.ExpiryWarnDays,
		})
	}
	return PoolProxyExportView{
		Type:       "sub2api-data",
		Version:    1,
		ExportedAt: src.ExportedAt,
		Proxies:    rows,
	}, nil
}

func mapPoolProxiesDataImport(raw json.RawMessage) (any, error) {
	src, err := DecodeOfficialData[struct {
		Created int `json:"proxy_created"`
		Reused  int `json:"proxy_reused"`
		Failed  int `json:"proxy_failed"`
		Errors  []struct {
			Kind    string  `json:"kind"`
			Name    string  `json:"name"`
			Message *string `json:"message"`
		} `json:"errors"`
	}](raw)
	if err != nil {
		return nil, err
	}
	if src.Created < 0 || src.Reused < 0 || src.Failed < 0 {
		return nil, ErrInvalidPayload
	}
	errs := make([]PoolProxyImportErrorView, 0, len(src.Errors))
	for _, e := range src.Errors {
		code, _ := redactPoolError("", "", e.Message)
		if code == "" || code == "upstream_error" {
			code = "import_failed"
		}
		errs = append(errs, PoolProxyImportErrorView{
			Kind:    e.Kind,
			Name:    e.Name,
			Message: code,
		})
	}
	return PoolProxyImportView{
		Created: src.Created,
		Reused:  src.Reused,
		Failed:  src.Failed,
		Errors:  errs,
	}, nil
}
