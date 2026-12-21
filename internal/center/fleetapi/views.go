package fleetapi

import "encoding/json"

// OverviewView is the whitelisted payload returned by GET /api/fleet/overview.
type OverviewView struct {
	Period             string           `json:"period"`
	Revenue            RevenueView      `json:"revenue"`
	CostMicros         int64            `json:"cost_micros"`
	SelfCostMicros     int64            `json:"self_cost_micros"`
	ProfitMicros       int64            `json:"profit_micros"`
	MarginPct          *float64         `json:"margin_pct"`
	DeltaPct           *float64         `json:"delta_pct"`
	InflatedCostMicros int64            `json:"inflated_cost_micros"`
	MismatchAccounts   int              `json:"mismatch_accounts"`
	UnsyncedAccounts   int              `json:"unsynced_accounts"`
	Requests           int64            `json:"requests"`
	ErrorRatePct       *float64         `json:"error_rate_pct"`
	Sites              SiteCountsView   `json:"sites"`
	Trend              []TrendPointView `json:"trend"`
	Payers             []PayerView      `json:"payers"`
}

// RevenueView breaks down period revenue in micro-USD by API key purpose.
type RevenueView struct {
	UsersMicros      int64 `json:"users_micros"`
	DownstreamMicros int64 `json:"downstream_micros"`
	SelfMicros       int64 `json:"self_micros"`
}

// SiteCountsView summarizes site health counts inside the active scope.
type SiteCountsView struct {
	Total      int `json:"total"`
	GateOnline int `json:"gate_online"`
	Attention  int `json:"attention"`
}

// TrendPointView represents one daily revenue/cost point in micro-USD.
type TrendPointView struct {
	Date          string `json:"date"`
	RevenueMicros int64  `json:"revenue_micros"`
	CostMicros    int64  `json:"cost_micros"`
}

// PayerView represents a top revenue-contributing user or downstream reseller.
type PayerView struct {
	Kind         string  `json:"kind"`
	Name         string  `json:"name"`
	SiteKey      *string `json:"site_key"`
	KeyCount     int     `json:"key_count"`
	ActualMicros int64   `json:"actual_micros"`
	ProfitMicros int64   `json:"profit_micros"`
}

// TodosView is returned by GET /api/fleet/todos.
type TodosView struct {
	Items []TodoItemView `json:"items"`
}

// TodoItemView describes one actionable operator alert ordered by severity.
type TodoItemView struct {
	ID       string            `json:"id"`
	Severity string            `json:"severity"`
	Title    string            `json:"title"`
	Detail   string            `json:"detail"`
	Sites    []TodoSiteRefView `json:"sites"`
	Action   TodoActionView    `json:"action"`
}

// TodoSiteRefView identifies an impacted site in a todo item.
type TodoSiteRefView struct {
	SiteKey string `json:"site_key"`
	Name    string `json:"name"`
}

// TodoActionView provides the frontend navigation target for a todo item.
type TodoActionView struct {
	Label  string            `json:"label"`
	Page   string            `json:"page"`
	Params map[string]string `json:"params"`
}

// SitesListView is returned by GET /api/fleet/sites.
type SitesListView struct {
	Items []SiteSummaryView `json:"items"`
}

// SiteSummaryView represents one managed site in list and overview responses.
type SiteSummaryView struct {
	SiteKey       string   `json:"site_key"`
	Name          string   `json:"name"`
	Domain        string   `json:"domain"`
	Region        string   `json:"region"`
	Tags          []string `json:"tags"`
	Deploy        string   `json:"deploy"`
	Version       string   `json:"version"`
	VersionSource string   `json:"version_source"`
	// UpgradeAvailable is true when a newer stable release exists, false when
	// current is known to be up to date, and null when remote/current version is unknown.
	UpgradeAvailable   *bool                `json:"upgrade_available"`
	Supported          bool                 `json:"supported"`
	Health             string               `json:"health"`
	Issue              *string              `json:"issue"`
	Gate               SiteGateSummaryView  `json:"gate"`
	TodayRevenueMicros *int64               `json:"today_revenue_micros"`
	Revenue7dMicros    int64                `json:"revenue_7d_micros"`
	Profit7dMicros     int64                `json:"profit_7d_micros"`
	Requests7d         int64                `json:"requests_7d"`
	ErrorRatePct       *float64             `json:"error_rate_pct"`
	DriftCount         int                  `json:"drift_count"`
	Trend7d            []SiteTrendPointView `json:"trend_7d"`
}

// SiteGateSummaryView holds Gate liveness fields for site list rows.
type SiteGateSummaryView struct {
	Online              bool     `json:"online"`
	LastSeen            *string  `json:"last_seen"`
	MissingCapabilities []string `json:"missing_capabilities"`
}

// SiteTrendPointView holds one day's revenue/cost point for a site sparkline.
type SiteTrendPointView struct {
	RevenueMicros int64 `json:"revenue_micros"`
	CostMicros    int64 `json:"cost_micros"`
}

// SiteDetailView is returned by GET /api/fleet/sites/{site_key} and PATCH /api/fleet/sites/{site_key}.
type SiteDetailView struct {
	SiteKey       string   `json:"site_key"`
	Name          string   `json:"name"`
	Domain        string   `json:"domain"`
	Region        string   `json:"region"`
	Tags          []string `json:"tags"`
	Deploy        string   `json:"deploy"`
	Version       string   `json:"version"`
	VersionSource string   `json:"version_source"`
	// UpgradeAvailable is true when a newer stable release exists, false when
	// current is known to be up to date, and null when remote/current version is unknown.
	UpgradeAvailable   *bool                    `json:"upgrade_available"`
	Supported          bool                     `json:"supported"`
	Health             string                   `json:"health"`
	Issue              *string                  `json:"issue"`
	Gate               SiteGateDetailView       `json:"gate"`
	TodayRevenueMicros *int64                   `json:"today_revenue_micros"`
	Revenue7dMicros    int64                    `json:"revenue_7d_micros"`
	Profit7dMicros     int64                    `json:"profit_7d_micros"`
	Requests7d         int64                    `json:"requests_7d"`
	ErrorRatePct       *float64                 `json:"error_rate_pct"`
	DriftCount         int                      `json:"drift_count"`
	Trend7d            []SiteTrendPointView     `json:"trend_7d"`
	Drift              []SiteDriftItemView      `json:"drift"`
	AccountsSummary    []SiteAccountSummaryView `json:"accounts_summary"`
}

// SiteGateDetailView expands Gate status for the site detail page.
type SiteGateDetailView struct {
	Online              bool         `json:"online"`
	LastSeen            *string      `json:"last_seen"`
	Version             string       `json:"version"`
	MissingCapabilities []string     `json:"missing_capabilities"`
	CollectorState      string       `json:"collector_state"`
	CollectorReason     string       `json:"collector_reason"`
	DBCursorAt          *string      `json:"db_cursor_at"`
	UsageCursor         int64        `json:"usage_cursor"`
	ExitProbe           *string      `json:"exit_probe"`
	Host                SiteHostView `json:"host"`
}

// SiteHostView carries optional host telemetry sampled by Gate.
type SiteHostView struct {
	CPUPct  *float64 `json:"cpu_pct"`
	MemPct  *float64 `json:"mem_pct"`
	DiskPct *float64 `json:"disk_pct"`
}

// SiteDriftItemView represents a single config field deviating from its template.
type SiteDriftItemView struct {
	Field         string `json:"field"`
	TemplateValue string `json:"template_value"`
	ActualValue   string `json:"actual_value"`
}

// SiteAccountSummaryView lists sanitized account rate status on a site detail view.
type SiteAccountSummaryView struct {
	SiteKey            string `json:"site_key"`
	AccountID          string `json:"account_id"`
	Name               string `json:"name"`
	Official           bool   `json:"official"`
	RateMicros         int64  `json:"rate_micros"`
	UpstreamRateMicros *int64 `json:"upstream_rate_micros"`
}

// PairingResultView is returned by POST /api/fleet/sites/pairing.
type PairingResultView struct {
	Command   string `json:"command"`
	ExpiresAt string `json:"expires_at"`
}

// SuppliersListView is returned by GET /api/fleet/suppliers.
type SuppliersListView struct {
	Items []SupplierView `json:"items"`
}

// SupplierView aggregates cross-site supplier cost, runway, and health.
type SupplierView struct {
	Host             string   `json:"host"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	SiteCount        int      `json:"site_count"`
	BalanceMicros    *int64   `json:"balance_micros"`
	RunwayDays       *int     `json:"runway_days"`
	Cost7dMicros     int64    `json:"cost_7d_micros"`
	CostSharePct     *float64 `json:"cost_share_pct"`
	DailyCost7dMicro []int64  `json:"daily_cost_7d_micros"`
	RateLabel        string   `json:"rate_label"`
	Mismatch         bool     `json:"mismatch"`
	PatrolOKPct      *float64 `json:"patrol_ok_pct"`
	Window5hPct      *float64 `json:"window_5h_pct"`
}

// AccountsListView is returned by GET /api/fleet/accounts.
type AccountsListView struct {
	Items []AccountSummaryView `json:"items"`
}

// AccountSummaryView represents one upstream account row without credentials.
type AccountSummaryView struct {
	SiteKey               string   `json:"site_key"`
	SiteName              string   `json:"site_name"`
	AccountID             string   `json:"account_id"`
	Name                  string   `json:"name"`
	Official              bool     `json:"official"`
	Platform              string   `json:"platform"`
	GroupName             string   `json:"group_name"`
	Status                string   `json:"status"`
	StatusText            string   `json:"status_text"`
	RateMicros            int64    `json:"rate_micros"`
	UpstreamRateMicros    *int64   `json:"upstream_rate_micros"`
	EffectiveRateMicros   *int64   `json:"effective_rate_micros"`
	TodayCostMicros       int64    `json:"today_cost_micros"`
	TodayCostSyncedMicros int64    `json:"today_cost_synced_micros"`
	TodayRequests         int64    `json:"today_requests"`
	HourlyRequests        []int64  `json:"hourly_requests"`
	BalanceMicros         *int64   `json:"balance_micros"`
	Window5hPct           *float64 `json:"window_5h_pct"`
	Priority              int      `json:"priority"`
	Schedulable           bool     `json:"schedulable"`
}

// AccountDetailView is returned by GET /api/fleet/accounts/{site_key}/{account_id}.
type AccountDetailView struct {
	Overview     AccountSummaryView      `json:"overview"`
	Access       AccountAccessView       `json:"access"`
	ModelCompare AccountModelCompareView `json:"model_compare"`
	Dispatch     AccountDispatchView     `json:"dispatch"`
	HealthTests  []AccountHealthTestView `json:"health_tests"`
	Ledger       AccountLedgerView       `json:"ledger"`
}

// AccountAccessView exposes non-secret upstream connection metadata only.
type AccountAccessView struct {
	Platform     string  `json:"platform"`
	AccountType  string  `json:"account_type"`
	Official     bool    `json:"official"`
	UpstreamHost *string `json:"upstream_host"`
}

// AccountModelCompareView summarizes local vs upstream rate alignment.
type AccountModelCompareView struct {
	RateMicros          int64  `json:"rate_micros"`
	UpstreamRateMicros  *int64 `json:"upstream_rate_micros"`
	EffectiveRateMicros *int64 `json:"effective_rate_micros"`
	RateSyncEnabled     bool   `json:"rate_sync_enabled"`
	Mismatch            bool   `json:"mismatch"`
}

// AccountDispatchView exposes scheduling priority and concurrency fields.
type AccountDispatchView struct {
	Priority    int      `json:"priority"`
	Concurrency int      `json:"concurrency"`
	Schedulable bool     `json:"schedulable"`
	Groups      []string `json:"groups"`
}

// AccountHealthTestView summarizes one probe or health check observation.
type AccountHealthTestView struct {
	CheckedAt string `json:"checked_at"`
	Status    string `json:"status"`
	LatencyMS *int64 `json:"latency_ms"`
}

// AccountLedgerView exposes wallet balance and 7-day spend projections.
type AccountLedgerView struct {
	BalanceMicros  *int64 `json:"balance_micros"`
	MonthlyFeeMicr *int64 `json:"monthly_fee_micros"`
	Cost7dMicros   int64  `json:"cost_7d_micros"`
	RunwayDays     *int   `json:"runway_days"`
}

// GroupsListView is returned by GET /api/fleet/groups.
type GroupsListView struct {
	Items []GroupView `json:"items"`
}

// GroupView represents a site group snapshot with capacity and revenue metrics.
type GroupView struct {
	SiteKey            string  `json:"site_key"`
	SiteName           string  `json:"site_name"`
	GroupID            string  `json:"group_id"`
	Name               string  `json:"name"`
	Platform           string  `json:"platform"`
	RateMicros         int64   `json:"rate_micros"`
	AccountCount       int     `json:"account_count"`
	Health             string  `json:"health"`
	TodayRevenueMicros *int64  `json:"today_revenue_micros"`
	Concurrency        int     `json:"concurrency"`
	ConcurrencyCap     int     `json:"concurrency_cap"`
	HourlyConcurrency  []int64 `json:"hourly_concurrency"`
	TemplateDrift      bool    `json:"template_drift"`
}

// UsersListView is returned by GET /api/fleet/users.
type UsersListView struct {
	Items []UserView `json:"items"`
	Total int        `json:"total"`
	More  bool       `json:"more"`
	Pages int        `json:"pages"`
}

// UserView represents either a single-site user or a cross-site merged email row.
type UserView struct {
	SiteKey       *string `json:"site_key"`
	SiteName      *string `json:"site_name"`
	SiteCount     int     `json:"site_count"`
	UserID        *string `json:"user_id"`
	Email         string  `json:"email"`
	Purpose       string  `json:"purpose"`
	BalanceMicros int64   `json:"balance_micros"`
	// Spend7dMicros sums 7-day actual charges across all keys owned by the user, including self-use keys.
	Spend7dMicros int64 `json:"spend_7d_micros"`
	// Profit7dMicros matches Overview / fleetstore.ComputeProfit: self-use keys count cost only (zero revenue).
	Profit7dMicros   *int64  `json:"profit_7d_micros"`
	DailySpend7dMicr []int64 `json:"daily_spend_7d_micros"`
	LastUsedAt       *string `json:"last_used_at"`
	KeyCount         int     `json:"key_count"`
	Status           string  `json:"status"`
}

// UserKeysListView is returned by GET /api/fleet/users/{site_key}/{user_id}/keys.
type UserKeysListView struct {
	Items []UserKeyView `json:"items"`
}

// UserKeyView represents a sanitized API key owned by a user without plaintext secrets.
type UserKeyView struct {
	SiteKey        string  `json:"site_key"`
	KeyID          string  `json:"key_id"`
	Name           string  `json:"name"`
	Prefix         string  `json:"prefix"`
	Mask           string  `json:"mask"`
	Status         string  `json:"status"`
	Purpose        string  `json:"purpose"`
	DownstreamName string  `json:"downstream_name"`
	UpdatedAt      *string `json:"updated_at"`
}

// CommandQueuedView is returned when a write action enqueues a Gate command.
type CommandQueuedView struct {
	CommandID string `json:"command_id"`
}

// JobQueuedView is returned by POST /api/fleet/users/actions.
type JobQueuedView struct {
	JobID string `json:"job_id"`
}

// KeyPurposeView is returned by PUT /api/fleet/keys/{site_key}/{key_id}/purpose.
type KeyPurposeView struct {
	SiteKey        string `json:"site_key"`
	KeyID          string `json:"key_id"`
	Purpose        string `json:"purpose"`
	DownstreamName string `json:"downstream_name"`
}

// CommandStatusView is returned by GET /api/fleet/commands/{id}.
type CommandStatusView struct {
	ID        string          `json:"id"`
	SiteKey   string          `json:"site_key"`
	Kind      string          `json:"kind"`
	Status    string          `json:"status"`
	Result    json.RawMessage `json:"result"`
	Error     *string         `json:"error"`
	UpdatedAt string          `json:"updated_at"`
}
