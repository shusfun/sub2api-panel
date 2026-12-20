package center_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"sub2api-panel/ent"
	"sub2api-panel/ent/auditevent"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/operator"
	"sub2api-panel/ent/operatorsitegrant"
	"sub2api-panel/ent/runtimesetting"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/usagehour"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/auth"
	"sub2api-panel/internal/server/billing"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/observe"
	"sub2api-panel/internal/server/pool"
	"sub2api-panel/internal/server/system"
	"sub2api-panel/internal/server/users"
)

type contractSQLRows struct {
	cols []string
	data [][]any
	idx  int
}

func (r *contractSQLRows) Columns() ([]string, error)            { return r.cols, nil }
func (r *contractSQLRows) ColumnTypes() ([]*sql.ColumnType, error) { return nil, nil }
func (r *contractSQLRows) NextResultSet() bool                     { return false }
func (r *contractSQLRows) Close() error                            { return nil }
func (r *contractSQLRows) Next() bool {
	if r.idx >= len(r.data) {
		return false
	}
	r.idx++
	return true
}
func (r *contractSQLRows) Err() error { return nil }
func (r *contractSQLRows) Scan(dest ...any) error {
	row := r.data[r.idx-1]
	for i := range dest {
		val := row[i]
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(val); err != nil {
				return err
			}
			continue
		}
		if val == nil {
			continue
		}
		target := reflect.ValueOf(dest[i]).Elem()
		rv := reflect.ValueOf(val)
		if target.Kind() == reflect.Ptr {
			ptr := reflect.New(target.Type().Elem())
			if rv.Type().AssignableTo(target.Type().Elem()) {
				ptr.Elem().Set(rv)
			} else if rv.Type().ConvertibleTo(target.Type().Elem()) {
				ptr.Elem().Set(rv.Convert(target.Type().Elem()))
			}
			target.Set(ptr)
			continue
		}
		if rv.Type().AssignableTo(target.Type()) {
			target.Set(rv)
		} else if rv.Type().ConvertibleTo(target.Type()) {
			target.Set(rv.Convert(target.Type()))
		}
	}
	return nil
}

type contractSQLDriver struct {
	now          time.Time
	passwordHash string
	ledgerJSON   string
}

func (d *contractSQLDriver) Close() error    { return nil }
func (d *contractSQLDriver) Dialect() string { return dialect.Postgres }
func (d *contractSQLDriver) Tx(context.Context) (dialect.Tx, error) {
	return nil, errors.New("no tx")
}
func (d *contractSQLDriver) Exec(context.Context, string, any, any) error { return nil }

func (d *contractSQLDriver) Query(_ context.Context, query string, _, v any) error {
	out, ok := v.(*entsql.Rows)
	if !ok {
		return nil
	}
	switch {
	case strings.Contains(query, `"operators"`):
		rows := [][]any{{
			int64(1), "owner@panel.test", "站长", d.passwordHash, "", false, int64(0), int64(0),
			`[]`, platform.OperatorStatusActive, platform.RoleOwner, d.now.Unix(), d.now.Unix(), d.now.Add(-time.Hour).Unix(),
		}}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: operator.Columns, data: rows}}
	case strings.Contains(query, `"operator_site_grants"`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: operatorsitegrant.Columns, data: nil}}
	case strings.Contains(query, `"audit_events"`) && strings.HasPrefix(strings.TrimSpace(query), "INSERT"):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{auditevent.FieldID}, data: [][]any{{int64(102)}}}}
	case strings.Contains(query, `"audit_events"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"audit_events"`):
		rows := [][]any{{
			int64(101), int64(1), "owner@panel.test", platform.RoleOwner, "key.purpose",
			int64(1), "api_key", "site-alpha/2", "success", int64(200),
			"req_contract_01", "127.0.0.1", http.MethodPut, "/api/fleet/keys/site-alpha/2/purpose",
			"", d.now.Unix(),
		}}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: auditevent.Columns, data: rows}}
	case strings.Contains(query, `"sites"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"sites"`):
		row := make([]any, len(site.Columns))
		for i, col := range site.Columns {
			switch col {
			case site.FieldID:
				row[i] = int64(1)
			case site.FieldSiteKey:
				row[i] = "site-alpha"
			case site.FieldName:
				row[i] = "Alpha"
			case site.FieldDomain:
				row[i] = "alpha.example.com"
			case site.FieldRegion:
				row[i] = "sg"
			case site.FieldDeployMode:
				row[i] = "docker"
			case site.FieldSub2apiVersion:
				row[i] = "0.2.25"
			case site.FieldHealthStatus:
				row[i] = "healthy"
			case site.FieldTags:
				row[i] = `["prod"]`
			default:
				row[i] = int64(0)
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: site.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"gate_devices"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"gate_devices"`):
		row := make([]any, len(gatedevice.Columns))
		for i, col := range gatedevice.Columns {
			switch col {
			case gatedevice.FieldID:
				row[i] = int64(1)
			case gatedevice.FieldDeviceID:
				row[i] = "dev-alpha"
			case gatedevice.FieldSiteKey:
				row[i] = "site-alpha"
			case gatedevice.FieldStatus:
				row[i] = "active"
			case gatedevice.FieldLastSeenAt:
				row[i] = d.now.Unix()
			default:
				row[i] = ""
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: gatedevice.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"runtime_settings"`):
		rows := [][]any{{int64(1), billing.LedgerSettingsKey, d.ledgerJSON, d.now.Unix()}}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: runtimesetting.Columns, data: rows}}
	case strings.Contains(query, `"usage_hours"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"usage_hours"`):
		row := make([]any, len(usagehour.Columns))
		for i, col := range usagehour.Columns {
			switch col {
			case usagehour.FieldID:
				row[i] = int64(1)
			case usagehour.FieldSiteID:
				row[i] = int64(1)
			case usagehour.FieldHour:
				row[i] = d.now.Truncate(time.Hour).Unix()
			case usagehour.FieldGroupID:
				row[i] = int64(2)
			case usagehour.FieldAccountID:
				row[i] = int64(5)
			case usagehour.FieldModel:
				row[i] = "gpt-5"
			case usagehour.FieldRequests:
				row[i] = int64(10)
			case usagehour.FieldInputTokens:
				row[i] = int64(1200)
			case usagehour.FieldOutputTokens:
				row[i] = int64(300)
			case usagehour.FieldActualMicros:
				row[i] = int64(500000)
			case usagehour.FieldSealed:
				row[i] = false
			default:
				row[i] = int64(0)
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: usagehour.Columns, data: [][]any{row}}}
	default:
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: nil, data: nil}}
	}
	return nil
}

type contractGateStore struct {
	mu       sync.Mutex
	nextID   int64
	sites    map[string]gatehub.SiteRecord
	siteByID map[int64]string
	devices  map[string]gatehub.DeviceRecord
	commands map[string]gatehub.CommandRecord
	opIndex  map[string]string
}

func newContractGateStore() *contractGateStore {
	return &contractGateStore{
		nextID:   1,
		sites:    map[string]gatehub.SiteRecord{},
		siteByID: map[int64]string{},
		devices:  map[string]gatehub.DeviceRecord{},
		commands: map[string]gatehub.CommandRecord{},
		opIndex:  map[string]string{},
	}
}

func (m *contractGateStore) CreateSiteAndDevice(_ context.Context, s gatehub.SiteRecord, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.ID == 0 {
		s.ID = m.nextID
		m.nextID++
	}
	m.sites[s.SiteKey] = s
	m.siteByID[s.ID] = s.SiteKey
	m.devices[d.DeviceID] = d
	return nil
}
func (m *contractGateStore) GetSite(_ context.Context, siteKey string) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sites[siteKey]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := s
	return &cp, nil
}
func (m *contractGateStore) GetSiteByID(_ context.Context, siteID int64) (*gatehub.SiteRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key, ok := m.siteByID[siteID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	s := m.sites[key]
	cp := s
	return &cp, nil
}
func (m *contractGateStore) UpdateSiteSnapshot(_ context.Context, s gatehub.SiteRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sites[s.SiteKey] = s
	return nil
}
func (m *contractGateStore) GetDevice(_ context.Context, deviceID string) (*gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := d
	return &cp, nil
}
func (m *contractGateStore) GetActiveDeviceBySiteKey(_ context.Context, siteKey string) (*gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.devices {
		if d.SiteKey == siteKey && d.Status == "active" {
			cp := d
			return &cp, nil
		}
	}
	return nil, gatehub.ErrNotFound
}
func (m *contractGateStore) ListActiveDevices(_ context.Context) ([]gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]gatehub.DeviceRecord, 0, len(m.devices))
	for _, d := range m.devices {
		if d.Status == "active" {
			out = append(out, d)
		}
	}
	return out, nil
}
func (m *contractGateStore) UpdateDeviceSnapshot(_ context.Context, d gatehub.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.devices[d.DeviceID] = d
	return nil
}
func (m *contractGateStore) UpdateDeviceLastSeenIfOlder(_ context.Context, deviceID string, seenAt int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok || d.LastSeenAt >= seenAt {
		return false, nil
	}
	d.LastSeenAt = seenAt
	m.devices[deviceID] = d
	return true, nil
}
func (m *contractGateStore) RevokeDevice(_ context.Context, deviceID string, revokedAt int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.devices[deviceID]
	if !ok {
		return gatehub.ErrNotFound
	}
	d.Status = "revoked"
	d.RevokedAt = revokedAt
	m.devices[deviceID] = d
	return nil
}
func (m *contractGateStore) CreateCommand(_ context.Context, cmd gatehub.CommandRecord) (*gatehub.CommandRecord, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.opIndex[cmd.OpID]; ok {
		ex := m.commands[id]
		return &ex, false, nil
	}
	m.commands[cmd.CommandID] = cmd
	m.opIndex[cmd.OpID] = cmd.CommandID
	cp := cmd
	return &cp, true, nil
}
func (m *contractGateStore) GetCommand(_ context.Context, commandID string) (*gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.commands[commandID]
	if !ok {
		return nil, gatehub.ErrNotFound
	}
	cp := c
	return &cp, nil
}
func (m *contractGateStore) ListLeaseableCommands(_ context.Context, deviceID string, nowUnix int64, limit int) ([]gatehub.CommandRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.CommandRecord
	for _, c := range m.commands {
		if c.DeviceID == deviceID && c.ExpiresAt > nowUnix && c.Status == fleetproto.CommandStatusPending {
			out = append(out, c)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}
func (m *contractGateStore) UpdateCommand(_ context.Context, cmd gatehub.CommandRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.commands[cmd.CommandID] = cmd
	return nil
}

func contractUpstreamPayload(endpointID string) json.RawMessage {
	switch {
	case strings.HasPrefix(endpointID, "system.settings."):
		return json.RawMessage(`{"code":0,"data":{"site_name":"Alpha","registration_enabled":true}}`)
	case endpointID == "system.mail.templates.list":
		return json.RawMessage(`{"code":0,"data":{"events":[{"value":"verify","label":"验证码","category":"auth"}],"locales":["zh"],"templates":[{"event":"verify","locale":"zh","subject":"验证码"}]}}`)
	case endpointID == "system.mail.templates.get":
		return json.RawMessage(`{"code":0,"data":{"subject":"验证码","html":"<p>{{code}}</p>","placeholders":["code"]}}`)
	case endpointID == "system.admin_key.get":
		return json.RawMessage(`{"code":0,"data":{"exists":true,"masked_key":"sk-adm••••1234"}}`)
	case endpointID == "system.access_keys.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":"ak_1","key_prefix":"ak_••••1111","revoked_at":null,"name":"Ops Key","description":"ci","enabled":true,"expires_at":null,"allowed_ips":["127.0.0.1"],"policy":{"full_access":false,"rules":[],"global_permissions":["settings.read"]}}],"permissions":[{"id":"settings.read","label":"读取设置","category":"system","scope":"global"}]}}`)
	case endpointID == "system.check_updates":
		return json.RawMessage(`{"code":0,"data":{"current_version":"0.2.23","latest_version":"0.2.25","has_update":true,"build_type":"release"}}`)
	case endpointID == "system.backups.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":"abcdef01","status":"completed","file_name":"backup.sql.zst","size_bytes":1024,"started_at":"2026-12-20T01:00:00Z","expires_at":"2027-01-03T01:00:00Z","progress":"","restore_status":""}]}}`)
	case endpointID == "system.backups.s3.get":
		return json.RawMessage(`{"code":0,"data":{"endpoint":"https://s3.example.com","region":"us-east-1","bucket":"bkt","access_key_id":"AK","prefix":"bak/","force_path_style":false}}`)
	case endpointID == "system.backups.schedule.get":
		return json.RawMessage(`{"code":0,"data":{"enabled":true,"cron_expr":"0 2 * * *","retain_days":14,"retain_count":10,"monthly_archive":{"enabled":true,"days":[1],"include_month_end":false,"retain_count":3}}}`)
	case endpointID == "system.backups.image_storage.get":
		return json.RawMessage(`{"code":0,"data":{"config":{"enabled":true,"reuse_backup_s3":false,"bucket":"img","prefix":"p/","public_base_url":"https://img.example.com","presign_expiry_hours":24,"max_download_bytes":1048576,"endpoint":"https://s3.example.com","region":"us-east-1","access_key_id":"AK","force_path_style":false},"secret_configured":true}}`)
	case endpointID == "system.announcements.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":1,"title":"维护通知","status":"active","notify_mode":"silent","starts_at":"2026-12-20T00:00:00Z","ends_at":null}],"total":1,"pages":1}}`)
	case endpointID == "system.risk.config.get":
		return json.RawMessage(`{"code":0,"data":{"enabled":true,"engine":"openai","mode":"observe","model":"omni-moderation-latest","sample_rate":100,"all_groups":true,"group_ids":[],"auto_ban_enabled":false,"ban_threshold":3,"api_key_configured":true,"base_url":"https://api.openai.com","timeout_ms":5000,"record_non_hits":false,"block_status":403,"block_message":"blocked","hit_retention_days":30,"non_hit_retention_days":7,"openai":{"base_url":"https://api.openai.com","model":"omni-moderation-latest","api_key_configured":true,"timeout_ms":5000}}}`)
	case endpointID == "system.risk.logs.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":1,"user_id":10,"user_email":"alice@example.com","request_id":"req_1","model":"gpt-5","group_name":"default","action":"observe","flagged":false,"highest_category":"","highest_score":0,"auto_banned":false,"user_status":"active","created_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "payment.orders.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":10,"amount":20,"pay_amount":20,"currency":"USD","payment_type":"alipay","order_type":"recharge","status":"COMPLETED","created_at":"2026-12-20T01:00:00Z","expires_at":"2026-12-20T02:00:00Z","paid_at":"2026-12-20T01:05:00Z","user_id":10,"user_email":"alice@example.com","refund_amount":0}],"total":1,"pages":1}}`)
	case endpointID == "redeem.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":7,"code":"SUB2-ABCD-EFGH-1234","type":"balance","value":10,"status":"unused","used_by":null,"created_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "subscriptions.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":3,"user_id":10,"group_id":2,"status":"active","expires_at":"2027-01-01T00:00:00Z","group":{"id":2,"name":"Pro","platform":"anthropic"}}],"total":1,"pages":1}}`)
	case endpointID == "affiliates.users":
		return json.RawMessage(`{"code":0,"data":{"items":[{"user_id":10,"email":"alice@example.com","username":"alice","aff_code":"ALICE88","aff_code_custom":true,"aff_rebate_rate_percent":10,"aff_count":2}],"total":1,"pages":1}}`)
	case endpointID == "pool.accounts.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":5,"name":"Claude Primary","platform":"anthropic","type":"apikey","status":"active","schedulable":true,"priority":1,"rate_multiplier":1,"concurrency":5,"current_concurrency":1,"created_at":"2026-12-20T01:00:00Z","updated_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "pool.groups.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":2,"name":"Pro","platform":"anthropic","rate_multiplier":1,"status":"active","subscription_type":"standard","created_at":"2026-12-20T01:00:00Z","updated_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "pool.account.batch_create":
		return json.RawMessage(`{"code":0,"data":{"success":1,"failed":0,"results":[{"name":"Claude Batch","id":15,"success":true}]}}`)
	case endpointID == "pool.proxies.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":4,"name":"SG Exit","protocol":"socks5","host":"proxy.example.com","port":1080,"status":"active","account_count":2,"expiry_warn_days":7,"created_at":"2026-12-20T01:00:00Z","updated_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "pool.proxies.data_export":
		return json.RawMessage(`{"code":0,"data":{"exported_at":"2026-12-20T01:00:00Z","proxies":[{"proxy_key":"socks5://u:p@proxy.example.com:1080","name":"SG Exit","protocol":"socks5","host":"proxy.example.com","port":1080,"username":"u","password":"p","status":"active","expiry_warn_days":7}]}}`)
	case endpointID == "pool.proxies.data_import":
		return json.RawMessage(`{"code":0,"data":{"proxy_created":1,"proxy_reused":0,"proxy_failed":0}}`)
	case endpointID == "pool.channels.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":6,"name":"Default Pricing","description":"main","status":"active","billing_model_source":"requested","restrict_models":false,"group_ids":[2],"model_pricing":[],"model_mapping":{},"apply_pricing_to_account_stats":false,"created_at":"2026-12-20T01:00:00Z","updated_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "pool.passthrough.list":
		return json.RawMessage(`{"code":0,"data":[{"id":8,"name":"429 Pass","enabled":true,"priority":10,"error_codes":[429],"keywords":["rate_limit"],"match_mode":"any","platforms":["openai"],"passthrough_code":true,"response_code":null,"passthrough_body":true,"custom_message":null,"skip_monitoring":false,"description":"pass 429","updated_at":"2026-12-20T01:00:00Z"}]}`)
	case endpointID == "pool.monitor.rules.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":9,"name":"GPT Probe","provider":"openai","primary_model":"gpt-5"}],"total":1,"pages":1}}`)
	default:
		return json.RawMessage(`{"code":0,"data":{}}`)
	}
}

func startContractGateResponder(t *testing.T, hub *gatehub.Hub, store *contractGateStore, now time.Time) (int64, func()) {
	t.Helper()
	mux := http.NewServeMux()
	gatehub.RegisterRoutes(mux, hub)
	srv := httptest.NewServer(mux)

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := hub.CreatePairToken(context.Background(), "Alpha", "alpha.example.com", "sg", nil)
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, bearer string, body any) *http.Response {
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, doErr := http.DefaultClient.Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		return resp
	}
	resp := post("/api/v1/gate/pair", "", fleetproto.PairRequest{Token: tok, PublicKey: base64.StdEncoding.EncodeToString(pub)})
	var pr fleetproto.PairResult
	_ = json.NewDecoder(resp.Body).Decode(&pr)
	resp.Body.Close()

	resp = post("/api/v1/gate/challenge", "", fleetproto.ChallengeRequest{DeviceID: pr.DeviceID})
	var ch fleetproto.ChallengeResponse
	_ = json.NewDecoder(resp.Body).Decode(&ch)
	resp.Body.Close()

	resp = post("/api/v1/gate/auth", "", fleetproto.AuthRequest{
		DeviceID:  pr.DeviceID,
		Challenge: ch.Challenge,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(ch.Challenge))),
	})
	var ar fleetproto.AuthResponse
	_ = json.NewDecoder(resp.Body).Decode(&ar)
	resp.Body.Close()

	hb := fleetproto.Heartbeat{
		Protocol: fleetproto.HeartbeatProtocol,
		Full:     true,
		Version:  "1.0.0",
		Arch:     "amd64",
		Health:   &fleetproto.HealthSnapshot{Status: "healthy", ObservedAt: now},
	}
	hb.Digest, _ = fleetproto.HeartbeatDigest(hb)
	post("/api/v1/gate/heartbeat", ar.Token, hb).Body.Close()

	sr, err := store.GetSite(context.Background(), pr.SiteKey)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			reqRaw, _ := json.Marshal(fleetproto.PollRequest{Protocol: fleetproto.ProtocolVersion, Concurrency: 4})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/gate/poll", bytes.NewReader(reqRaw))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+ar.Token)
			pollResp, pErr := http.DefaultClient.Do(req)
			if pErr != nil {
				return
			}
			var prsp fleetproto.PollResponse
			_ = json.NewDecoder(pollResp.Body).Decode(&prsp)
			pollResp.Body.Close()
			for _, cmd := range prsp.Commands {
				var params fleetproto.SiteCallParams
				_ = json.Unmarshal(cmd.Payload, &params)
				resRaw, _ := json.Marshal(fleetproto.CommandResultRequest{
					Attempt:    cmd.Attempt,
					LeaseToken: cmd.LeaseToken,
					OK:         true,
					Result:     contractUpstreamPayload(params.EndpointID),
					FinishedAt: now.Unix(),
				})
				rreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/gate/commands/"+cmd.CommandID+"/result", bytes.NewReader(resRaw))
				rreq.Header.Set("Content-Type", "application/json")
				rreq.Header.Set("Authorization", "Bearer "+ar.Token)
				rresp, rErr := http.DefaultClient.Do(rreq)
				if rErr == nil {
					rresp.Body.Close()
				}
			}
		}
	}()

	return sr.ID, func() {
		cancel()
		srv.Close()
		<-done
	}
}

func TestSystemContractFixtures(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	passHash, err := platform.HashPassword("contract-test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	ledgerRaw, _ := json.Marshal(billing.DefaultLedgerSettings())
	db := ent.NewClient(ent.Driver(&contractSQLDriver{
		now:          now,
		passwordHash: passHash,
		ledgerJSON:   string(ledgerRaw),
	}))
	sessions := platform.NewSessions()
	sessID, sess, err := sessions.Create(context.Background(), now, 1, platform.SessionMeta{
		IP:          "127.0.0.1",
		UserAgent:   "ContractTest/1.0",
		DeviceLabel: "Contract Browser",
	})
	if err != nil {
		t.Fatal(err)
	}

	gStore := newContractGateStore()
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:            gStore,
		DataDir:          t.TempDir(),
		Version:          "contract",
		PollWait:         2 * time.Second,
		CallPollInterval: 10 * time.Millisecond,
		NowFn:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	_, stopGate := startContractGateResponder(t, hub, gStore, now)
	defer stopGate()

	srv := &core.Server{
		Origin:    "https://panel.test",
		Secret:    "contract-test-secret",
		Database:  db,
		Sessions:  sessions,
		GateHub:   hub,
		SiteCalls: sitecall.DefaultRegistry(),
		DataDir:   t.TempDir(),
	}
	mux := http.NewServeMux()
	auth.RegisterRoutes(mux, srv)
	system.RegisterRoutes(mux, srv)
	billing.RegisterRoutes(mux, srv)
	observe.RegisterRoutes(mux, srv)
	pool.RegisterRoutes(mux, srv)
	users.RegisterRoutes(mux, srv)

	cookie := &http.Cookie{Name: platform.CookieName, Value: sessID}
	doReq := func(method, target string, body any) []byte {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, target, &buf)
		req.AddCookie(cookie)
		req.Header.Set("Origin", "https://panel.test")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", sess.CSRFToken())
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s returned %d: %s", method, target, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}

	fixtures := map[string][]byte{
		"session_devices.json":         doReq(http.MethodGet, "/api/session/devices", nil),
		"settings_profile.json":        doReq(http.MethodGet, "/api/settings/profile", nil),
		"settings_totp.json":           doReq(http.MethodGet, "/api/settings/totp", nil),
		"settings_totp_method.json":    doReq(http.MethodGet, "/api/settings/totp/verification-method", nil),
		"settings_totp_setup.json":     doReq(http.MethodPost, "/api/settings/totp/setup", map[string]string{"password": "contract-test-password-123"}),
		"admin_audit_logs.json":        doReq(http.MethodGet, "/api/admin/audit-logs", nil),
		"admin_audit_log_detail.json":  doReq(http.MethodGet, "/api/admin/audit-logs/101", nil),
		"admin_plugins.json":           doReq(http.MethodGet, "/api/admin/plugins", nil),
		"admin_ledger_settings.json":   doReq(http.MethodGet, "/api/admin/ledger/settings", nil),
		"admin_settings_sections.json": doReq(http.MethodGet, "/api/admin/settings", nil),
		"admin_connection.json":        doReq(http.MethodGet, "/api/admin/settings-tools/connection", nil),
		"admin_system_version.json":    doReq(http.MethodGet, "/api/admin/settings-tools/system?site_key=site-alpha", nil),
		"admin_mail_templates.json":    doReq(http.MethodGet, "/api/admin/settings-tools/mail/templates?site_key=site-alpha", nil),
		"admin_mail_template.json":     doReq(http.MethodGet, "/api/admin/settings-tools/mail/templates/verify/zh?site_key=site-alpha", nil),
		"admin_legacy_key.json":        doReq(http.MethodGet, "/api/admin/settings-tools/admin-key?site_key=site-alpha", nil),
		"admin_access_keys.json":       doReq(http.MethodGet, "/api/admin/settings-tools/access-keys?site_key=site-alpha", nil),
		"admin_backups.json":           doReq(http.MethodGet, "/api/admin/backups?site_key=site-alpha", nil),
		"admin_backups_s3.json":        doReq(http.MethodGet, "/api/admin/backups/s3-config?site_key=site-alpha", nil),
		"admin_backups_schedule.json":  doReq(http.MethodGet, "/api/admin/backups/schedule?site_key=site-alpha", nil),
		"admin_image_storage.json":     doReq(http.MethodGet, "/api/admin/backups/image-storage?site_key=site-alpha", nil),
		"admin_announcements.json":     doReq(http.MethodGet, "/api/admin/announcements?site_key=site-alpha", nil),
		"admin_risk_config.json":       doReq(http.MethodGet, "/api/admin/risk-control/config?site_key=site-alpha", nil),
		"admin_risk_logs.json":         doReq(http.MethodGet, "/api/admin/risk-control/logs?site_key=site-alpha", nil),
		"admin_payment_orders.json":    doReq(http.MethodGet, "/api/admin/payment/orders?site_key=site-alpha", nil),
		"admin_accounts.json":              doReq(http.MethodGet, "/api/admin/accounts?site_key=site-alpha", nil),
		"admin_accounts_batch_create.json": doReq(http.MethodPost, "/api/admin/accounts/batch?site_key=site-alpha", map[string]any{"accounts": []map[string]any{{"name": "Claude Batch", "platform": "anthropic", "type": "apikey", "credentials": map[string]any{"api_key": "sk-contract-1"}}}}),
		"admin_groups.json":                doReq(http.MethodGet, "/api/admin/groups?site_key=site-alpha", nil),
		"admin_proxies.json":               doReq(http.MethodGet, "/api/admin/proxies?site_key=site-alpha", nil),
		"admin_proxies_export.json":        doReq(http.MethodGet, "/api/admin/proxies/export?site_key=site-alpha", nil),
		"admin_proxies_import.json":        doReq(http.MethodPost, "/api/admin/proxies/import?site_key=site-alpha", map[string]any{"proxies": []map[string]any{{"name": "SG Exit", "protocol": "socks5", "host": "proxy.example.com", "port": 1080}}}),
		"admin_channels.json":          doReq(http.MethodGet, "/api/admin/channels?site_key=site-alpha", nil),
		"admin_passthrough_rules.json": doReq(http.MethodGet, "/api/admin/error-passthrough-rules?site_key=site-alpha", nil),
		"admin_channel_monitors.json":  doReq(http.MethodGet, "/api/admin/channel-monitors?site_key=site-alpha", nil),
		"admin_redeem_codes.json":      doReq(http.MethodGet, "/api/admin/redeem-codes?site_key=site-alpha", nil),
		"admin_subscriptions.json":     doReq(http.MethodGet, "/api/admin/subscriptions?site_key=site-alpha", nil),
		"admin_affiliates_users.json":  doReq(http.MethodGet, "/api/admin/affiliates/users?site_key=site-alpha", nil),
		"admin_usage.json":             doReq(http.MethodGet, "/api/admin/usage?site_key=site-alpha", nil),
	}

	for _, sec := range system.SettingCatalog {
		fixtures["admin_setting_section_"+sec.ID+".json"] = doReq(http.MethodGet, "/api/admin/settings/"+sec.ID+"?site_key=site-alpha", nil)
	}

	// Verify legacy numeric site / site_id query parameters are strictly rejected with 400.
	legacyTargets := []string{
		"/api/admin/settings/general?site=1",
		"/api/admin/settings/general?site_id=1",
		"/api/admin/payment/orders?site=1",
		"/api/admin/payment/orders?site_id=1",
		"/api/admin/accounts?site=1",
		"/api/admin/accounts?site_id=1",
		"/api/admin/groups?site=1",
		"/api/admin/groups?site_id=1",
		"/api/admin/proxies?site=1",
		"/api/admin/proxies?site_id=1",
		"/api/admin/channels?site=1",
		"/api/admin/channels?site_id=1",
		"/api/admin/error-passthrough-rules?site=1",
		"/api/admin/error-passthrough-rules?site_id=1",
		"/api/admin/channel-monitors?site=1",
		"/api/admin/channel-monitors?site_id=1",
		"/api/admin/redeem-codes?site=1",
		"/api/admin/redeem-codes?site_id=1",
		"/api/admin/subscriptions?site=1",
		"/api/admin/subscriptions?site_id=1",
		"/api/admin/affiliates/users?site=1",
		"/api/admin/affiliates/users?site_id=1",
		"/api/admin/usage?site=1",
		"/api/admin/usage?site_id=1",
		"/api/admin/backups?site_id=1",
		"/api/admin/announcements?site_id=1",
		"/api/admin/risk-control/logs?site_id=1",
	}
	for _, target := range legacyTargets {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.AddCookie(cookie)
		req.Header.Set("Origin", "https://panel.test")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for legacy param %s, got %d: %s", target, rec.Code, rec.Body.String())
		}
	}

	outDir := strings.TrimSpace(os.Getenv("CONTRACT_OUT_DIR"))
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, raw := range fixtures {
			if err := os.WriteFile(filepath.Join(outDir, name), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}
