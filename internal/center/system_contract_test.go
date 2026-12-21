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
	"sub2api-panel/ent/patrolpolicy"
	"sub2api-panel/ent/patrolrun"
	"sub2api-panel/ent/paymentday"
	"sub2api-panel/ent/probetemplate"
	"sub2api-panel/ent/runtimesetting"
	"sub2api-panel/ent/site"
	"sub2api-panel/ent/siteuser"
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

func (r *contractSQLRows) Columns() ([]string, error)              { return r.cols, nil }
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
			case site.FieldHealthError, site.FieldCollectorState, site.FieldCollectorReason, site.FieldSub2apiVersionSource:
				row[i] = ""
			case site.FieldTags:
				row[i] = `["prod"]`
			default:
				row[i] = int64(0)
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: site.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"payment_days"`):
		loc, _ := time.LoadLocation("Asia/Shanghai")
		today := d.now.In(loc).Format("2006-01-02")
		row := make([]any, len(paymentday.Columns))
		for i, col := range paymentday.Columns {
			switch col {
			case paymentday.FieldID:
				row[i] = int64(1)
			case paymentday.FieldSiteID:
				row[i] = int64(1)
			case paymentday.FieldDay:
				row[i] = today
			case paymentday.FieldAmountMicros:
				row[i] = int64(19_900_000)
			case paymentday.FieldBonusAmountMicros:
				row[i] = int64(2_000_000)
			case paymentday.FieldPayAmountMicros:
				row[i] = int64(17_900_000)
			case paymentday.FieldRefundAmountMicros:
				row[i] = int64(0)
			case paymentday.FieldOrderCount:
				row[i] = int64(1)
			case paymentday.FieldPaymentMethods:
				row[i] = `[{"type":"alipay","amount_micros":19900000,"bonus_amount_micros":2000000,"pay_amount_micros":17900000,"count":1}]`
			case paymentday.FieldTopUsers:
				row[i] = `[{"user_id":10,"amount_micros":19900000,"count":1}]`
			case paymentday.FieldUpdatedAt:
				row[i] = d.now.Unix()
			default:
				row[i] = int64(0)
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: paymentday.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"site_users"`):
		wherePart := ""
		if idx := strings.Index(query, "WHERE"); idx >= 0 {
			wherePart = query[idx:]
		}
		if strings.Contains(wherePart, `"deleted"`) {
			// Keep admin/users falling through to the live Gate mock in contract tests.
			if strings.Contains(query, `COUNT`) {
				*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(0)}}}}
			} else {
				*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{siteuser.FieldID}, data: nil}}
			}
			break
		}
		row := make([]any, len(siteuser.Columns))
		for i, col := range siteuser.Columns {
			switch col {
			case siteuser.FieldID:
				row[i] = int64(1)
			case siteuser.FieldSiteID:
				row[i] = int64(1)
			case siteuser.FieldUserID:
				row[i] = int64(10)
			case siteuser.FieldEmail:
				row[i] = "alice@example.com"
			case siteuser.FieldUsername, siteuser.FieldRole, siteuser.FieldStatus:
				row[i] = ""
			case siteuser.FieldDeleted:
				row[i] = false
			default:
				row[i] = int64(0)
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: siteuser.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"patrol_policies"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"patrol_policies"`):
		row := make([]any, len(patrolpolicy.Columns))
		for i, col := range patrolpolicy.Columns {
			switch col {
			case patrolpolicy.FieldID:
				row[i] = int64(201)
			case patrolpolicy.FieldSiteID:
				row[i] = int64(1)
			case patrolpolicy.FieldName:
				row[i] = "Alpha Main"
			case patrolpolicy.FieldTargetType:
				row[i] = "group"
			case patrolpolicy.FieldGroupID:
				row[i] = int64(8)
			case patrolpolicy.FieldGroupName:
				row[i] = "Example"
			case patrolpolicy.FieldPlatform:
				row[i] = "openai"
			case patrolpolicy.FieldRateMultiplier:
				row[i] = float64(1)
			case patrolpolicy.FieldEnabled, patrolpolicy.FieldPublicVisible, patrolpolicy.FieldActiveOnly:
				row[i] = true
			case patrolpolicy.FieldEngine:
				row[i] = "lmfpd"
			case patrolpolicy.FieldModel:
				row[i] = "gpt-5.4"
			case patrolpolicy.FieldProtocol:
				row[i] = "responses"
			case patrolpolicy.FieldInspectorPreset:
				row[i] = "fast"
			case patrolpolicy.FieldPatrolAPIKeyEnc:
				row[i] = ""
			case patrolpolicy.FieldWindowMinutes:
				row[i] = int64(15)
			case patrolpolicy.FieldMinActiveUsers:
				row[i] = int64(3)
			case patrolpolicy.FieldMinWindowRequests:
				row[i] = int64(15)
			case patrolpolicy.FieldPeakActiveUsers:
				row[i] = int64(15)
			case patrolpolicy.FieldIntervalMinutes:
				row[i] = int64(30)
			case patrolpolicy.FieldPeakIntervalMinutes:
				row[i] = int64(15)
			case patrolpolicy.FieldRecheckMinutes:
				row[i] = int64(5)
			case patrolpolicy.FieldDailyTokenLimit:
				row[i] = int64(300000)
			case patrolpolicy.FieldDailyBudgetCents:
				row[i] = int64(200)
			case patrolpolicy.FieldNextCheckAt, patrolpolicy.FieldUpdatedAt:
				row[i] = d.now.Unix()
			case patrolpolicy.FieldTemplateID:
				row[i] = nil
			case patrolpolicy.FieldAccountID:
				row[i] = int64(0)
			default:
				row[i] = ""
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: patrolpolicy.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"patrol_runs"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(0)}}}}
	case strings.Contains(query, `"patrol_runs"`):
		row := make([]any, len(patrolrun.Columns))
		for i, col := range patrolrun.Columns {
			switch col {
			case patrolrun.FieldID:
				row[i] = int64(501)
			case patrolrun.FieldSiteID:
				row[i] = int64(1)
			case patrolrun.FieldPolicyID:
				row[i] = int64(201)
			case patrolrun.FieldGroupID:
				row[i] = int64(8)
			case patrolrun.FieldGroupName:
				row[i] = "Example"
			case patrolrun.FieldTrigger:
				row[i] = "scheduled"
			case patrolrun.FieldVerdict:
				row[i] = "ok"
			case patrolrun.FieldEngine:
				row[i] = "lmfpd"
			case patrolrun.FieldModel:
				row[i] = "gpt-5.4"
			case patrolrun.FieldDurationMs:
				row[i] = int64(1200)
			case patrolrun.FieldInputTokens:
				row[i] = int64(100)
			case patrolrun.FieldOutputTokens:
				row[i] = int64(50)
			case patrolrun.FieldSummary:
				row[i] = "ok"
			case patrolrun.FieldCreatedAt:
				row[i] = d.now
			case patrolrun.FieldConfidence:
				row[i] = nil
			case patrolrun.FieldAccountID, patrolrun.FieldActiveUsers, patrolrun.FieldWindowRequests, patrolrun.FieldTtftMs, patrolrun.FieldReasoningTokens, patrolrun.FieldCachedTokens, patrolrun.FieldEstimatedMicros:
				row[i] = int64(0)
			default:
				row[i] = ""
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: patrolrun.Columns, data: [][]any{row}}}
	case strings.Contains(query, `"probe_templates"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(1)}}}}
	case strings.Contains(query, `"probe_templates"`):
		row := make([]any, len(probetemplate.Columns))
		for i, col := range probetemplate.Columns {
			switch col {
			case probetemplate.FieldID:
				row[i] = int64(1)
			case probetemplate.FieldName:
				row[i] = "Contract Probe"
			case probetemplate.FieldProtocol:
				row[i] = "chat_completions"
			case probetemplate.FieldUserPrompt:
				row[i] = "hello"
			case probetemplate.FieldStream:
				row[i] = true
			case probetemplate.FieldMaxTokens:
				row[i] = int64(1024)
			case probetemplate.FieldMatchKind:
				row[i] = "contains"
			case probetemplate.FieldExpected:
				row[i] = "ok"
			case probetemplate.FieldMinReasoningTokens, probetemplate.FieldMaxTtftMs:
				row[i] = int64(0)
			case probetemplate.FieldUpdatedAt:
				row[i] = d.now.Unix()
			default:
				row[i] = ""
			}
		}
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: probetemplate.Columns, data: [][]any{row}}}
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
	case strings.Contains(query, `"site_api_keys"`) && strings.Contains(query, `COUNT`):
		*out = entsql.Rows{ColumnScanner: &contractSQLRows{cols: []string{"count"}, data: [][]any{{int64(0)}}}}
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
func (m *contractGateStore) ListActiveDevicesBySiteKey(_ context.Context, siteKey string) ([]gatehub.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []gatehub.DeviceRecord
	for _, d := range m.devices {
		if d.SiteKey == siteKey && d.Status == "active" {
			out = append(out, d)
		}
	}
	return out, nil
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
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":10,"amount":20,"bonus_amount":2.5,"pay_amount":17.5,"currency":"CNY","payment_type":"alipay","order_type":"recharge","status":"COMPLETED","created_at":"2026-12-20T01:00:00Z","expires_at":"2026-12-20T02:00:00Z","paid_at":"2026-12-20T01:05:00Z","user_id":10,"user_email":"alice@example.com","refund_amount":0}],"total":1,"pages":1}}`)
	case endpointID == "redeem.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":7,"code":"SUB2-ABCD-EFGH-1234","type":"balance","value":10,"status":"unused","used_by":null,"created_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
	case endpointID == "subscriptions.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":3,"user_id":10,"group_id":2,"status":"active","expires_at":"2027-01-01T00:00:00Z","group":{"id":2,"name":"Pro","platform":"anthropic"}}],"total":1,"pages":1}}`)
	case endpointID == "affiliates.users":
		return json.RawMessage(`{"code":0,"data":{"items":[{"user_id":10,"email":"alice@example.com","username":"alice","aff_code":"ALICE88","aff_code_custom":true,"aff_rebate_rate_percent":10,"aff_count":2}],"total":1,"pages":1}}`)
	case endpointID == "affiliates.rebates":
		return json.RawMessage(`{"code":0,"data":{"items":[{"order_id":101,"out_trade_no":"ORD20261220001","inviter_id":10,"inviter_email":"alice@example.com","inviter_username":"alice","invitee_id":11,"invitee_email":"bob@example.com","invitee_username":"bob","order_amount":32.5,"pay_amount":32.5,"rebate_amount":3.25,"payment_type":"alipay","order_status":"paid","created_at":"2026-12-20T01:00:00Z"}],"total":1,"pages":1}}`)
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
	case endpointID == "subscriptions.progress":
		return json.RawMessage(`{"code":0,"data":{"id":3,"group_name":"Pro","expires_at":"2027-01-01T00:00:00Z","expires_in_days":12,"daily":{"limit_usd":10,"used_usd":2.5,"remaining_usd":7.5,"percentage":25,"window_start":"2026-12-20T00:00:00Z","resets_at":"2026-12-21T00:00:00Z","resets_in_seconds":3600}}}`)
	case endpointID == "pool.groups.live_capability":
		return json.RawMessage(`{"code":0,"data":{"supported":true}}`)
	case endpointID == "users.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":7,"email":"alice@example.com","username":"alice","role":"user","status":"active","balance":12.345678,"frozen_balance":1.25,"total_recharged":100,"concurrency":5,"current_concurrency":1,"rpm_limit":60,"allowed_groups":[2],"restrict_public_groups":true,"notes":"VIP","last_used_at":"2026-12-20T01:00:00Z","last_active_at":"2026-12-20T01:05:00Z","created_at":"2026-12-01T00:00:00Z","password_hash":"drop-me","totp_secret":"drop-me","access_token":"drop-me"}],"total":1,"pages":1}}`)
	case endpointID == "users.balance.history":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":1,"type":"admin_balance","value":50.25,"status":"used","notes":"topup","used_at":"2026-12-20T01:00:00Z","created_at":"2026-12-20T01:00:00Z"},{"id":2,"type":"admin_concurrency","value":5,"status":"used","notes":"conc","used_at":null,"created_at":"2026-12-20T01:05:00Z"}],"total":2,"pages":1}}`)
	case endpointID == "users.get":
		return json.RawMessage(`{"code":0,"data":{"id":7,"email":"alice@example.com","username":"alice","role":"user","status":"active","balance":12.345678,"frozen_balance":1.25,"total_recharged":100,"concurrency":5,"current_concurrency":1,"rpm_limit":60,"allowed_groups":[2],"restrict_public_groups":true,"notes":"VIP","last_used_at":"2026-12-20T01:00:00Z","last_active_at":"2026-12-20T01:05:00Z","created_at":"2026-12-01T00:00:00Z","password_hash":"drop-me","totp_secret":"drop-me","access_token":"drop-me"}}`)
	case endpointID == "groups.all":
		return json.RawMessage(`{"code":0,"data":[{"id":2,"name":"Pro Exclusive","platform":"anthropic","status":"active","is_exclusive":true},{"id":3,"name":"Public Std","platform":"openai","status":"active","is_exclusive":false}]}`)
	case endpointID == "users.keys.list":
		return json.RawMessage(`{"code":0,"data":{"items":[{"id":101,"name":"Primary Key","key":"sk-live-secret-1234567890","status":"active","group_id":2,"user_id":7,"ip_whitelist":["127.0.0.1"],"ip_blacklist":[],"quota":50,"quota_used":12.5,"expires_at":null,"last_used_at":"2026-12-20T01:00:00Z","last_used_ip":"127.0.0.1","current_concurrency":1,"rate_limit_5h":10,"rate_limit_1d":20,"rate_limit_7d":50,"usage_5h":1,"usage_1d":2,"usage_7d":5}],"total":1,"pages":1}}`)
	case endpointID == "users.rpm_status":
		return json.RawMessage(`{"code":0,"data":{"user_rpm_used":5,"user_rpm_limit":60,"per_group":[{"group_id":2,"group_name":"Pro","used":3,"limit":30,"source":"group"}]}}`)
	case endpointID == "observe.dashboard.user_breakdown":
		return json.RawMessage(`{"code":0,"data":{"start_date":"2026-12-01","end_date":"2026-12-20","users":[{"user_id":10,"email":"alice@example.com","requests":12,"input_tokens":1000,"output_tokens":200,"cache_tokens":50,"total_tokens":1250,"cost":1.2,"actual_cost":1.0,"account_cost":0.6}]}}`)
	case endpointID == "payment.dashboard":
		return json.RawMessage(`{"code":0,"data":{"pending_orders":2}}`)
	case endpointID == "payment.config.get":
		return json.RawMessage(`{"code":0,"data":{"enabled":true,"min_amount":1,"max_amount":1000,"daily_limit":5000,"order_timeout_minutes":30,"max_pending_orders":5,"enabled_payment_types":["stripe"],"balance_disabled":false,"balance_recharge_multiplier":1,"subscription_usd_to_cny_rate":7.2,"recharge_fee_rate":0,"load_balance_strategy":"round_robin","product_name_prefix":"","product_name_suffix":"","help_image_url":"","help_text":"","cancel_rate_limit_enabled":false,"cancel_rate_limit_max":5,"cancel_rate_limit_window":60,"cancel_rate_limit_unit":"minute","cancel_rate_limit_window_mode":"sliding","alipay_force_qrcode":false,"alipay_mobile_precreate_deep_link":false}}`)
	case endpointID == "payment.plans.list":
		return json.RawMessage(`{"code":0,"data":[{"id":1,"group_id":2,"name":"Pro Monthly","description":"Monthly","price":19.9,"currency":"USD","validity_days":30,"validity_unit":"day","features":"","product_name":"","for_sale":true,"sort_order":1}]}`)
	case endpointID == "payment.providers.list":
		return json.RawMessage(`{"code":0,"data":[{"id":1,"provider_key":"stripe","name":"Stripe Main","config":{"mode":"live","secretKey":"sk_drop"},"supported_types":["stripe"],"limits":"","enabled":true,"refund_enabled":true,"allow_user_refund":false,"sort_order":1,"payment_mode":"hosted"}]}`)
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
		"session_devices.json":                doReq(http.MethodGet, "/api/session/devices", nil),
		"settings_profile.json":               doReq(http.MethodGet, "/api/settings/profile", nil),
		"settings_totp.json":                  doReq(http.MethodGet, "/api/settings/totp", nil),
		"settings_totp_method.json":           doReq(http.MethodGet, "/api/settings/totp/verification-method", nil),
		"settings_totp_setup.json":            doReq(http.MethodPost, "/api/settings/totp/setup", map[string]string{"password": "contract-test-password-123"}),
		"admin_audit_logs.json":               doReq(http.MethodGet, "/api/admin/audit-logs", nil),
		"admin_audit_log_detail.json":         doReq(http.MethodGet, "/api/admin/audit-logs/101", nil),
		"admin_builtin_modules.json":          doReq(http.MethodGet, "/api/admin/builtin-modules", nil),
		"admin_ledger_settings.json":          doReq(http.MethodGet, "/api/admin/ledger/settings", nil),
		"admin_settings_sections.json":        doReq(http.MethodGet, "/api/admin/settings", nil),
		"admin_connection.json":               doReq(http.MethodGet, "/api/admin/settings-tools/connection", nil),
		"admin_system_version.json":           doReq(http.MethodGet, "/api/admin/settings-tools/system?site_key=site-alpha", nil),
		"admin_mail_templates.json":           doReq(http.MethodGet, "/api/admin/settings-tools/mail/templates?site_key=site-alpha", nil),
		"admin_mail_template.json":            doReq(http.MethodGet, "/api/admin/settings-tools/mail/templates/verify/zh?site_key=site-alpha", nil),
		"admin_legacy_key.json":               doReq(http.MethodGet, "/api/admin/settings-tools/admin-key?site_key=site-alpha", nil),
		"admin_access_keys.json":              doReq(http.MethodGet, "/api/admin/settings-tools/access-keys?site_key=site-alpha", nil),
		"admin_backups.json":                  doReq(http.MethodGet, "/api/admin/backups?site_key=site-alpha", nil),
		"admin_backups_s3.json":               doReq(http.MethodGet, "/api/admin/backups/s3-config?site_key=site-alpha", nil),
		"admin_backups_schedule.json":         doReq(http.MethodGet, "/api/admin/backups/schedule?site_key=site-alpha", nil),
		"admin_image_storage.json":            doReq(http.MethodGet, "/api/admin/backups/image-storage?site_key=site-alpha", nil),
		"admin_announcements.json":            doReq(http.MethodGet, "/api/admin/announcements?site_key=site-alpha", nil),
		"admin_risk_config.json":              doReq(http.MethodGet, "/api/admin/risk-control/config?site_key=site-alpha", nil),
		"admin_risk_logs.json":                doReq(http.MethodGet, "/api/admin/risk-control/logs?site_key=site-alpha", nil),
		"admin_payment_orders.json":           doReq(http.MethodGet, "/api/admin/payment/orders?site_key=site-alpha", nil),
		"admin_accounts.json":                 doReq(http.MethodGet, "/api/admin/accounts?site_key=site-alpha", nil),
		"admin_accounts_batch_create.json":    doReq(http.MethodPost, "/api/admin/accounts/batch?site_key=site-alpha", map[string]any{"accounts": []map[string]any{{"name": "Claude Batch", "platform": "anthropic", "type": "apikey", "credentials": map[string]any{"api_key": "sk-contract-1"}}}}),
		"admin_groups.json":                   doReq(http.MethodGet, "/api/admin/groups?site_key=site-alpha", nil),
		"admin_proxies.json":                  doReq(http.MethodGet, "/api/admin/proxies?site_key=site-alpha", nil),
		"admin_proxies_export.json":           doReq(http.MethodGet, "/api/admin/proxies/export?site_key=site-alpha", nil),
		"admin_proxies_import.json":           doReq(http.MethodPost, "/api/admin/proxies/import?site_key=site-alpha", map[string]any{"proxies": []map[string]any{{"name": "SG Exit", "protocol": "socks5", "host": "proxy.example.com", "port": 1080}}}),
		"admin_channels.json":                 doReq(http.MethodGet, "/api/admin/channels?site_key=site-alpha", nil),
		"admin_passthrough_rules.json":        doReq(http.MethodGet, "/api/admin/error-passthrough-rules?site_key=site-alpha", nil),
		"admin_channel_monitors.json":         doReq(http.MethodGet, "/api/admin/channel-monitors?site_key=site-alpha", nil),
		"admin_redeem_codes.json":             doReq(http.MethodGet, "/api/admin/redeem-codes?site_key=site-alpha", nil),
		"admin_subscriptions.json":            doReq(http.MethodGet, "/api/admin/subscriptions?site_key=site-alpha", nil),
		"admin_affiliates_users.json":         doReq(http.MethodGet, "/api/admin/affiliates/users?site_key=site-alpha", nil),
		"admin_affiliates_rebates.json":       doReq(http.MethodGet, "/api/admin/affiliates/rebates?site_key=site-alpha", nil),
		"admin_usage.json":                    doReq(http.MethodGet, "/api/admin/usage?site_key=site-alpha", nil),
		"admin_usage_summary.json":            doReq(http.MethodGet, "/api/admin/usage/summary?site_key=site-alpha", nil),
		"admin_subscription_progress.json":    doReq(http.MethodGet, "/api/admin/subscriptions/3/progress?site_key=site-alpha", nil),
		"admin_group_live_capability.json":    doReq(http.MethodGet, "/api/admin/groups/live-capability?site_key=site-alpha", nil),
		"admin_users.json":                    doReq(http.MethodGet, "/api/admin/users?site_key=site-alpha", nil),
		"admin_user_detail.json":              doReq(http.MethodGet, "/api/admin/users/7?site_key=site-alpha", nil),
		"admin_user_balance_history.json":     doReq(http.MethodGet, "/api/admin/users/7/balance-history?site_key=site-alpha", nil),
		"admin_user_keys.json":                doReq(http.MethodGet, "/api/admin/users/7/keys?site_key=site-alpha", nil),
		"admin_user_rpm_status.json":          doReq(http.MethodGet, "/api/admin/users/7/rpm-status?site_key=site-alpha", nil),
		"admin_dashboard_user_breakdown.json": doReq(http.MethodGet, "/api/admin/dashboard/user-breakdown?site_key=site-alpha", nil),
		"admin_payment_dashboard.json":        doReq(http.MethodGet, "/api/admin/payment/dashboard?site_key=site-alpha", nil),
		"admin_payment_config.json":           doReq(http.MethodGet, "/api/admin/payment/config?site_key=site-alpha", nil),
		"admin_payment_plans.json":            doReq(http.MethodGet, "/api/admin/payment/plans?site_key=site-alpha", nil),
		"admin_payment_providers.json":        doReq(http.MethodGet, "/api/admin/payment/providers?site_key=site-alpha", nil),
		"patrol_board.json":                   doReq(http.MethodGet, "/api/patrol?site_key=site-alpha", nil),
		"patrol_policies.json":                doReq(http.MethodGet, "/api/admin/patrol/policies?site_key=site-alpha", nil),
		"patrol_run_detail.json":              doReq(http.MethodGet, "/api/patrol/runs/501?site_key=site-alpha", nil),
		"patrol_templates.json":               doReq(http.MethodGet, "/api/admin/patrol/templates?site_key=site-alpha", nil),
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
		"/api/patrol?site_id=1",
		"/api/admin/patrol/policies?site_id=1",
		"/api/admin/patrol/policies?site=1",
		"/api/patrol/runs/501?site_id=1",
		"/api/admin/patrol/templates?site_id=1",
		"/api/admin/risk-control/logs?site_id=1",
		"/api/admin/subscriptions/3/progress?site_id=1",
		"/api/admin/groups/live-capability?site_id=1",
		"/api/admin/users/7?site=1",
		"/api/admin/users/7?site_id=1",
		"/api/admin/users/7/keys?site_id=1",
		"/api/admin/users/7/rpm-status?site_id=1",
		"/api/admin/dashboard/user-breakdown?site_id=1",
		"/api/admin/payment/dashboard?site_id=1",
		"/api/admin/payment/config?site_id=1",
		"/api/admin/payment/plans?site_id=1",
		"/api/admin/payment/providers?site_id=1",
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
