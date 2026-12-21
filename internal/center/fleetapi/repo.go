package fleetapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/fleetproto"
)

// ErrNotFound indicates a requested center record does not exist.
var ErrNotFound = errors.New("fleetapi: not found")

// SiteRow is the internal center projection of a managed site.
type SiteRow struct {
	ID                   int64
	SiteKey              string
	Name                 string
	Domain               string
	Region               string
	Tags                 []string
	DeployMode           string
	Sub2APIVersion       string
	Sub2APIVersionSource string
	HealthStatus         string
	HealthError          string
	CollectorState       string
	CollectorReason      string
	UsageCursor          int64
	DBCursorAt           int64
	LastHealthAt         int64
	GatewayErrorRatePPM  int64
	GatewayLatencyMS     int64
	ConfigDriftCount     int
	UpdatedAt            int64
}

// GateDeviceRow is the internal center projection of a paired Gate device.
type GateDeviceRow struct {
	DeviceID            string
	SiteKey             string
	Status              string
	Version             string
	MissingCapabilities []string
	LastSeenAt          int64
}

// CommandRow is the internal center projection of a Gate command row.
type CommandRow struct {
	CommandID    string
	DeviceID     string
	SiteKey      string
	Kind         string
	Status       string
	Result       json.RawMessage
	ErrorCode    string
	ErrorMessage string
	UpdatedAt    int64
}

// SiteMetaPatch updates operator-owned site metadata in the center database.
type SiteMetaPatch struct {
	Name   *string
	Region *string
	Tags   *[]string
}

// Repository defines center-side DB access for fleetapi.
// Center reads only center tables and writes only operator-owned metadata
// (sites name/region/tags and key_purposes). Site mutations go through CommandHub.
type Repository interface {
	ListSites(ctx context.Context) ([]SiteRow, error)
	GetSite(ctx context.Context, siteID int64) (*SiteRow, error)
	GetSiteByKey(ctx context.Context, siteKey string) (*SiteRow, error)
	UpdateSiteMeta(ctx context.Context, siteID int64, patch SiteMetaPatch, nowUnix int64) (*SiteRow, error)

	ListGateDevices(ctx context.Context, siteKeys []string) ([]GateDeviceRow, error)
	GetCommand(ctx context.Context, commandID string) (*CommandRow, error)

	// ListAccounts returns only non-deleted site accounts (status != "deleted") for catalog/list reads.
	ListAccounts(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAccountRecord, error)
	// ListAccountsIncludingDeleted returns all site accounts including tombstones (status == "deleted")
	// strictly for historical usage attribution.
	ListAccountsIncludingDeleted(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAccountRecord, error)
	GetAccount(ctx context.Context, siteID, accountID int64) (*fleetstore.SiteAccountRecord, error)
	// ListGroups returns only non-deleted site groups (status != "deleted").
	ListGroups(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteGroupRecord, error)
	ListAccountGroups(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAccountGroupRecord, error)
	// ListUsers returns only non-deleted site users (deleted == false) for catalog/list reads.
	ListUsers(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteUserRecord, error)
	// ListUsersIncludingDeleted returns all site users including soft-deleted tombstones
	// strictly for historical usage attribution.
	ListUsersIncludingDeleted(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteUserRecord, error)
	// ListAPIKeys returns only non-deleted API keys (status != "deleted") for catalog/list reads.
	ListAPIKeys(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAPIKeyRecord, error)
	// ListAPIKeysIncludingDeleted returns all API keys including tombstones (status == "deleted")
	// strictly for historical usage attribution.
	ListAPIKeysIncludingDeleted(ctx context.Context, siteIDs []int64) ([]fleetstore.SiteAPIKeyRecord, error)
	// ListUserAPIKeys returns only non-deleted API keys (status != "deleted") owned by a user.
	ListUserAPIKeys(ctx context.Context, siteID, userID int64) ([]fleetstore.SiteAPIKeyRecord, error)
	ListKeyPurposeRecords(ctx context.Context, siteIDs []int64) ([]fleetstore.KeyPurposeRecord, error)
	UpsertKeyPurpose(ctx context.Context, rec fleetstore.KeyPurposeRecord, nowUnix int64) error
	ListSuppliers(ctx context.Context) ([]fleetstore.SupplierRecord, error)

	ListUsageDays(ctx context.Context, siteIDs []int64, startDay, endDay, dimension string) ([]fleetstore.UsageDayRecord, error)
	ListUsageHours(ctx context.Context, siteIDs []int64, startHour, endHour int64) ([]fleetstore.UsageHourRecord, error)
	ListUsageKeyHours(ctx context.Context, siteIDs []int64, startHour, endHour int64) ([]fleetstore.UsageKeyHourRecord, error)
}

// GatePresence reports real-time Gate liveness read from gatehub KV observations.
type GatePresence struct {
	Online     bool
	LastSeenAt int64
}

// PresenceReader batch-reads real-time Gate presence keyed by device_id.
type PresenceReader interface {
	Presence(ctx context.Context, deviceIDs []string) map[string]GatePresence
}

// CommandHub abstracts Gate pairing token creation and signed command enqueueing.
type CommandHub interface {
	CreatePairToken(ctx context.Context, siteName, domain, region string, tags []string) (string, error)
	EnqueueCommand(ctx context.Context, deviceID, opID string, kind fleetproto.CommandKind, payload any, ttl time.Duration) (*gatehub.CommandRecord, bool, error)
}

// GateHubAdapter adapts *gatehub.Hub to CommandHub and PresenceReader without modifying gatehub.
type GateHubAdapter struct {
	hub *gatehub.Hub
}

// NewGateHubAdapter wraps a gatehub.Hub for fleetapi command dispatch and presence reads.
func NewGateHubAdapter(hub *gatehub.Hub) *GateHubAdapter {
	if hub == nil {
		return nil
	}
	return &GateHubAdapter{hub: hub}
}

func (a *GateHubAdapter) CreatePairToken(ctx context.Context, siteName, domain, region string, tags []string) (string, error) {
	return a.hub.CreatePairToken(ctx, siteName, domain, region, tags)
}

func (a *GateHubAdapter) EnqueueCommand(ctx context.Context, deviceID, opID string, kind fleetproto.CommandKind, payload any, ttl time.Duration) (*gatehub.CommandRecord, bool, error) {
	return a.hub.EnqueueCommand(ctx, deviceID, opID, kind, payload, ttl)
}

func (a *GateHubAdapter) Presence(ctx context.Context, deviceIDs []string) map[string]GatePresence {
	if a == nil || a.hub == nil {
		return map[string]GatePresence{}
	}
	raw := a.hub.Presence(ctx, deviceIDs)
	out := make(map[string]GatePresence, len(raw))
	for id, p := range raw {
		out[id] = GatePresence{Online: p.Online, LastSeenAt: p.LastSeenAt}
	}
	return out
}
