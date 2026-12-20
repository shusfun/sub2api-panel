package gatehub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"sub2api-panel/ent"
	"sub2api-panel/ent/gatecommand"
	"sub2api-panel/ent/gatedevice"
	"sub2api-panel/ent/site"
	"sub2api-panel/internal/fleetproto"
)

var (
	// ErrNotFound indicates the requested site, device, or command does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrConflict indicates a unique constraint or state transition conflict.
	ErrConflict = errors.New("conflict")
)

// SiteRecord is gatehub's internal persistence view of a managed Sub2API site.
type SiteRecord struct {
	ID                  int64
	SiteKey             string
	Name                string
	Domain              string
	Region              string
	Tags                []string
	DeployMode          string
	Sub2APIVersion      string
	HealthStatus        string
	HealthError         string
	LastHealthAt        int64
	GatewayErrorRatePPM int64
	GatewayLatencyMS    int64
	ConfigDriftCount    int
	CreatedAt           int64
	UpdatedAt           int64
}

// DeviceRecord is gatehub's internal persistence view of a Gate device identity.
type DeviceRecord struct {
	DeviceID       string
	SiteKey        string
	Name           string
	PublicKey      string
	Status         string // active, revoked
	Version        string
	Arch           string
	Hostname       string
	CenterURL      string
	DeployMode     string
	Sub2APIVersion string
	LastDigest     string
	LastSeenAt     int64
	SelfUpdate     map[string]any
	RevokedAt      int64
	CreatedAt      int64
	UpdatedAt      int64
}

// CommandRecord is gatehub's internal persistence view of a signed command row.
// PayloadEnc holds the AES-256-GCM ciphertext while the command is non-terminal
// and is cleared to "" upon reaching any terminal status. PayloadSHA256 preserves
// the canonical plaintext SHA-256 digest permanently for idempotency and audit.
type CommandRecord struct {
	CommandID      string
	OpID           string
	DeviceID       string
	SiteKey        string
	Kind           fleetproto.CommandKind
	Version        int
	PayloadEnc     string
	PayloadSHA256  string
	KeyID          string
	Signature      string
	IssuedAt       int64
	ExpiresAt      int64
	Status         string
	Attempt        int
	LeaseTokenHash string
	LeaseUntil     int64
	Result         json.RawMessage
	ErrorCode      string
	ErrorMessage   string
	CreatedAt      int64
	UpdatedAt      int64
	CompletedAt    int64
}

// Store abstracts Ent persistence so gatehub unit tests can run deterministically
// without requiring SQLite or a live PostgreSQL instance.
type Store interface {
	CreateSiteAndDevice(ctx context.Context, s SiteRecord, d DeviceRecord) error
	GetSite(ctx context.Context, siteKey string) (*SiteRecord, error)
	UpdateSiteSnapshot(ctx context.Context, s SiteRecord) error

	GetDevice(ctx context.Context, deviceID string) (*DeviceRecord, error)
	ListActiveDevices(ctx context.Context) ([]DeviceRecord, error)
	UpdateDeviceSnapshot(ctx context.Context, d DeviceRecord) error
	UpdateDeviceLastSeenIfOlder(ctx context.Context, deviceID string, seenAt int64) (bool, error)
	RevokeDevice(ctx context.Context, deviceID string, revokedAt int64) error

	CreateCommand(ctx context.Context, cmd CommandRecord) (*CommandRecord, bool, error)
	GetCommand(ctx context.Context, commandID string) (*CommandRecord, error)
	ListLeaseableCommands(ctx context.Context, deviceID string, nowUnix int64, limit int) ([]CommandRecord, error)
	UpdateCommand(ctx context.Context, cmd CommandRecord) error
}

type entStore struct {
	db *ent.Client
}

// NewEntStore backs gatehub with the primary PostgreSQL Ent client.
func NewEntStore(db *ent.Client) Store {
	return &entStore{db: db}
}

func (s *entStore) CreateSiteAndDevice(ctx context.Context, sr SiteRecord, dr DeviceRecord) error {
	tx, err := s.db.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Site.Create().
		SetSiteKey(sr.SiteKey).
		SetName(sr.Name).
		SetDomain(sr.Domain).
		SetRegion(sr.Region).
		SetTags(sr.Tags).
		SetDeployMode(sr.DeployMode).
		SetSub2apiVersion(sr.Sub2APIVersion).
		SetHealthStatus(nonEmpty(sr.HealthStatus, "unknown")).
		SetHealthError(sr.HealthError).
		SetLastHealthAt(sr.LastHealthAt).
		SetGatewayErrorRatePpm(sr.GatewayErrorRatePPM).
		SetGatewayLatencyMs(sr.GatewayLatencyMS).
		SetConfigDriftCount(sr.ConfigDriftCount).
		SetCreatedAt(sr.CreatedAt).
		SetUpdatedAt(sr.UpdatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return ErrConflict
		}
		return err
	}

	_, err = tx.GateDevice.Create().
		SetDeviceID(dr.DeviceID).
		SetSiteKey(dr.SiteKey).
		SetName(dr.Name).
		SetPublicKey(dr.PublicKey).
		SetStatus(gatedevice.StatusActive).
		SetVersion(dr.Version).
		SetArch(dr.Arch).
		SetHostname(dr.Hostname).
		SetCenterURL(dr.CenterURL).
		SetDeployMode(dr.DeployMode).
		SetSub2apiVersion(dr.Sub2APIVersion).
		SetLastDigest(dr.LastDigest).
		SetLastSeenAt(dr.LastSeenAt).
		SetRevokedAt(0).
		SetCreatedAt(dr.CreatedAt).
		SetUpdatedAt(dr.UpdatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			return ErrConflict
		}
		return err
	}
	return tx.Commit()
}

func (s *entStore) GetSite(ctx context.Context, siteKey string) (*SiteRecord, error) {
	row, err := s.db.Site.Query().Where(site.SiteKeyEQ(siteKey)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toSiteRecord(row), nil
}

// GetSiteByID looks up a site by its numeric primary key.
func (s *entStore) GetSiteByID(ctx context.Context, siteID int64) (*SiteRecord, error) {
	if siteID <= 0 {
		return nil, ErrNotFound
	}
	row, err := s.db.Site.Query().Where(site.IDEQ(int(siteID))).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toSiteRecord(row), nil
}

// GetActiveDeviceBySiteKey returns the active Gate device paired with siteKey.
func (s *entStore) GetActiveDeviceBySiteKey(ctx context.Context, siteKey string) (*DeviceRecord, error) {
	row, err := s.db.GateDevice.Query().
		Where(
			gatedevice.SiteKeyEQ(siteKey),
			gatedevice.StatusEQ(gatedevice.StatusActive),
		).
		Order(ent.Desc(gatedevice.FieldLastSeenAt), ent.Desc(gatedevice.FieldUpdatedAt)).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDeviceRecord(row), nil
}

// ListActiveDevicesBySiteKey returns up to MaxPresenceBatch active Gate devices
// paired with siteKey, ordered most-recently-seen first.
func (s *entStore) ListActiveDevicesBySiteKey(ctx context.Context, siteKey string) ([]DeviceRecord, error) {
	if siteKey == "" {
		return nil, nil
	}
	rows, err := s.db.GateDevice.Query().
		Where(
			gatedevice.SiteKeyEQ(siteKey),
			gatedevice.StatusEQ(gatedevice.StatusActive),
		).
		Order(ent.Desc(gatedevice.FieldLastSeenAt), ent.Desc(gatedevice.FieldUpdatedAt)).
		Limit(MaxPresenceBatch).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, *toDeviceRecord(row))
	}
	return out, nil
}

func toSiteRecord(row *ent.Site) *SiteRecord {
	return &SiteRecord{
		ID:                  int64(row.ID),
		SiteKey:             row.SiteKey,
		Name:                row.Name,
		Domain:              row.Domain,
		Region:              row.Region,
		Tags:                append([]string(nil), row.Tags...),
		DeployMode:          row.DeployMode,
		Sub2APIVersion:      row.Sub2apiVersion,
		HealthStatus:        row.HealthStatus,
		HealthError:         row.HealthError,
		LastHealthAt:        row.LastHealthAt,
		GatewayErrorRatePPM: row.GatewayErrorRatePpm,
		GatewayLatencyMS:    row.GatewayLatencyMs,
		ConfigDriftCount:    row.ConfigDriftCount,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}
}

func (s *entStore) UpdateSiteSnapshot(ctx context.Context, sr SiteRecord) error {
	n, err := s.db.Site.Update().
		Where(site.SiteKeyEQ(sr.SiteKey)).
		SetDeployMode(sr.DeployMode).
		SetSub2apiVersion(sr.Sub2APIVersion).
		SetHealthStatus(nonEmpty(sr.HealthStatus, "unknown")).
		SetHealthError(sr.HealthError).
		SetLastHealthAt(sr.LastHealthAt).
		SetGatewayErrorRatePpm(sr.GatewayErrorRatePPM).
		SetGatewayLatencyMs(sr.GatewayLatencyMS).
		SetConfigDriftCount(sr.ConfigDriftCount).
		SetUpdatedAt(sr.UpdatedAt).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) GetDevice(ctx context.Context, deviceID string) (*DeviceRecord, error) {
	row, err := s.db.GateDevice.Query().Where(gatedevice.DeviceIDEQ(deviceID)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toDeviceRecord(row), nil
}

func (s *entStore) ListActiveDevices(ctx context.Context) ([]DeviceRecord, error) {
	rows, err := s.db.GateDevice.Query().
		Where(gatedevice.StatusEQ(gatedevice.StatusActive)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, *toDeviceRecord(row))
	}
	return out, nil
}

func (s *entStore) UpdateDeviceSnapshot(ctx context.Context, dr DeviceRecord) error {
	upd := s.db.GateDevice.Update().
		Where(gatedevice.DeviceIDEQ(dr.DeviceID)).
		SetVersion(dr.Version).
		SetArch(dr.Arch).
		SetHostname(dr.Hostname).
		SetCenterURL(dr.CenterURL).
		SetDeployMode(dr.DeployMode).
		SetSub2apiVersion(dr.Sub2APIVersion).
		SetLastDigest(dr.LastDigest).
		SetLastSeenAt(dr.LastSeenAt).
		SetUpdatedAt(dr.UpdatedAt)
	if dr.SelfUpdate == nil {
		upd.ClearSelfUpdate()
	} else {
		upd.SetSelfUpdate(dr.SelfUpdate)
	}
	n, err := upd.Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) UpdateDeviceLastSeenIfOlder(ctx context.Context, deviceID string, seenAt int64) (bool, error) {
	n, err := s.db.GateDevice.Update().
		Where(gatedevice.DeviceIDEQ(deviceID), gatedevice.LastSeenAtLT(seenAt)).
		SetLastSeenAt(seenAt).
		SetUpdatedAt(time.Now().Unix()).
		Save(ctx)
	return n > 0, err
}

func (s *entStore) RevokeDevice(ctx context.Context, deviceID string, revokedAt int64) error {
	n, err := s.db.GateDevice.Update().
		Where(gatedevice.DeviceIDEQ(deviceID)).
		SetStatus(gatedevice.StatusRevoked).
		SetRevokedAt(revokedAt).
		SetUpdatedAt(revokedAt).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *entStore) CreateCommand(ctx context.Context, cmd CommandRecord) (*CommandRecord, bool, error) {
	existing, err := s.db.GateCommand.Query().Where(gatecommand.OpIDEQ(cmd.OpID)).Only(ctx)
	if err == nil {
		rec := toCommandRecord(existing)
		return rec, false, nil
	}
	if !ent.IsNotFound(err) {
		return nil, false, err
	}
	created, err := s.db.GateCommand.Create().
		SetCommandID(cmd.CommandID).
		SetOpID(cmd.OpID).
		SetDeviceID(cmd.DeviceID).
		SetSiteKey(cmd.SiteKey).
		SetKind(string(cmd.Kind)).
		SetVersion(cmd.Version).
		SetPayload(cmd.PayloadEnc).
		SetPayloadSha256(cmd.PayloadSHA256).
		SetKeyID(cmd.KeyID).
		SetSignature(cmd.Signature).
		SetIssuedAt(cmd.IssuedAt).
		SetExpiresAt(cmd.ExpiresAt).
		SetStatus(gatecommand.Status(cmd.Status)).
		SetAttempt(cmd.Attempt).
		SetLeaseTokenHash(cmd.LeaseTokenHash).
		SetLeaseUntil(cmd.LeaseUntil).
		SetCreatedAt(cmd.CreatedAt).
		SetUpdatedAt(cmd.UpdatedAt).
		Save(ctx)
	if err != nil {
		if ent.IsConstraintError(err) {
			row, qerr := s.db.GateCommand.Query().Where(gatecommand.OpIDEQ(cmd.OpID)).Only(ctx)
			if qerr == nil {
				return toCommandRecord(row), false, nil
			}
			return nil, false, ErrConflict
		}
		return nil, false, err
	}
	return toCommandRecord(created), true, nil
}

func (s *entStore) GetCommand(ctx context.Context, commandID string) (*CommandRecord, error) {
	row, err := s.db.GateCommand.Query().Where(gatecommand.CommandIDEQ(commandID)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return toCommandRecord(row), nil
}

func (s *entStore) ListLeaseableCommands(ctx context.Context, deviceID string, nowUnix int64, limit int) ([]CommandRecord, error) {
	if limit <= 0 || limit > 32 {
		limit = 8
	}
	rows, err := s.db.GateCommand.Query().
		Where(
			gatecommand.DeviceIDEQ(deviceID),
			gatecommand.ExpiresAtGT(nowUnix),
			gatecommand.Or(
				gatecommand.StatusEQ(gatecommand.StatusPending),
				gatecommand.And(
					gatecommand.StatusIn(gatecommand.StatusLeased, gatecommand.StatusRunning),
					gatecommand.LeaseUntilLTE(nowUnix),
				),
			),
		).
		Order(ent.Asc(gatecommand.FieldCreatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CommandRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, *toCommandRecord(row))
	}
	return out, nil
}

func (s *entStore) UpdateCommand(ctx context.Context, cmd CommandRecord) error {
	upd := s.db.GateCommand.Update().
		Where(gatecommand.CommandIDEQ(cmd.CommandID)).
		SetStatus(gatecommand.Status(cmd.Status)).
		SetAttempt(cmd.Attempt).
		SetLeaseTokenHash(cmd.LeaseTokenHash).
		SetLeaseUntil(cmd.LeaseUntil).
		SetErrorCode(cmd.ErrorCode).
		SetErrorMessage(cmd.ErrorMessage).
		SetUpdatedAt(cmd.UpdatedAt).
		SetCompletedAt(cmd.CompletedAt)
	if len(cmd.Result) > 0 {
		upd.SetResult(cmd.Result)
	}
	if isTerminalCommandStatus(cmd.Status) {
		upd.SetPayload("")
	}
	n, err := upd.Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if cmd.Status != string(gatecommand.Status(cmd.Status)) {
		return fmt.Errorf("invalid status %q", cmd.Status)
	}
	return nil
}

func toDeviceRecord(row *ent.GateDevice) *DeviceRecord {
	return &DeviceRecord{
		DeviceID:       row.DeviceID,
		SiteKey:        row.SiteKey,
		Name:           row.Name,
		PublicKey:      row.PublicKey,
		Status:         string(row.Status),
		Version:        row.Version,
		Arch:           row.Arch,
		Hostname:       row.Hostname,
		CenterURL:      row.CenterURL,
		DeployMode:     row.DeployMode,
		Sub2APIVersion: row.Sub2apiVersion,
		LastDigest:     row.LastDigest,
		LastSeenAt:     row.LastSeenAt,
		SelfUpdate:     row.SelfUpdate,
		RevokedAt:      row.RevokedAt,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func toCommandRecord(row *ent.GateCommand) *CommandRecord {
	return &CommandRecord{
		CommandID:      row.CommandID,
		OpID:           row.OpID,
		DeviceID:       row.DeviceID,
		SiteKey:        row.SiteKey,
		Kind:           fleetproto.CommandKind(row.Kind),
		Version:        row.Version,
		PayloadEnc:     row.Payload,
		PayloadSHA256:  row.PayloadSha256,
		KeyID:          row.KeyID,
		Signature:      row.Signature,
		IssuedAt:       row.IssuedAt,
		ExpiresAt:      row.ExpiresAt,
		Status:         string(row.Status),
		Attempt:        row.Attempt,
		LeaseTokenHash: row.LeaseTokenHash,
		LeaseUntil:     row.LeaseUntil,
		Result:         row.Result,
		ErrorCode:      row.ErrorCode,
		ErrorMessage:   row.ErrorMessage,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
		CompletedAt:    row.CompletedAt,
	}
}

func nonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
