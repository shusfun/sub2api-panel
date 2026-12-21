package sitecall

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

func init() {
	RegisterDataManagement(DefaultRegistry())
}

// DataManagementAgentHealthView is the sanitized view for "system.dm.agent.health".
// Host socket_path is strictly stripped.
type DataManagementAgentHealthView struct {
	Enabled       bool   `json:"enabled"`
	Status        string `json:"status"`
	ReasonCode    string `json:"reason_code,omitempty"`
	Version       string `json:"version,omitempty"`
	UptimeSeconds *int64 `json:"uptime_seconds,omitempty"`
}

// DataManagementPostgresView strips plaintext password.
type DataManagementPostgresView struct {
	Host               string `json:"host"`
	Port               int32  `json:"port"`
	User               string `json:"user"`
	PasswordConfigured bool   `json:"password_configured"`
	Database           string `json:"database"`
	SSLMode            string `json:"ssl_mode"`
	ContainerName      string `json:"container_name"`
}

// DataManagementRedisView strips plaintext password.
type DataManagementRedisView struct {
	Addr               string `json:"addr"`
	Username           string `json:"username"`
	PasswordConfigured bool   `json:"password_configured"`
	DB                 int32  `json:"db"`
	ContainerName      string `json:"container_name"`
}

// DataManagementS3View strips plaintext secret_access_key.
type DataManagementS3View struct {
	Enabled                   bool   `json:"enabled"`
	Endpoint                  string `json:"endpoint"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	AccessKeyID               string `json:"access_key_id"`
	SecretAccessKeyConfigured bool   `json:"secret_access_key_configured"`
	Prefix                    string `json:"prefix"`
	ForcePathStyle            bool   `json:"force_path_style"`
	UseSSL                    bool   `json:"use_ssl"`
}

// DataManagementConfigView strips host paths (backup_root, sqlite_path) and credentials.
type DataManagementConfigView struct {
	SourceMode        string                     `json:"source_mode"`
	RetentionDays     int32                      `json:"retention_days"`
	KeepLast          int32                      `json:"keep_last"`
	ActivePostgresID  string                     `json:"active_postgres_profile_id"`
	ActiveRedisID     string                     `json:"active_redis_profile_id"`
	ActiveS3ProfileID string                     `json:"active_s3_profile_id"`
	Postgres          DataManagementPostgresView `json:"postgres"`
	Redis             DataManagementRedisView    `json:"redis"`
	S3                DataManagementS3View       `json:"s3"`
}

// DataManagementSourceConfigView strips plaintext password.
type DataManagementSourceConfigView struct {
	Host          string `json:"host"`
	Port          int32  `json:"port"`
	User          string `json:"user"`
	Database      string `json:"database"`
	SSLMode       string `json:"ssl_mode"`
	Addr          string `json:"addr"`
	Username      string `json:"username"`
	DB            int32  `json:"db"`
	ContainerName string `json:"container_name"`
}

// DataManagementSourceProfileView is the sanitized view for source profiles.
type DataManagementSourceProfileView struct {
	SourceType         string                         `json:"source_type"`
	ProfileID          string                         `json:"profile_id"`
	Name               string                         `json:"name"`
	IsActive           bool                           `json:"is_active"`
	PasswordConfigured bool                           `json:"password_configured"`
	Config             DataManagementSourceConfigView `json:"config"`
	CreatedAt          string                         `json:"created_at,omitempty"`
	UpdatedAt          string                         `json:"updated_at,omitempty"`
}

// DataManagementSourceProfilesListView wraps source profiles list.
type DataManagementSourceProfilesListView struct {
	Items []DataManagementSourceProfileView `json:"items"`
}

// DataManagementS3ProfileView is the sanitized view for S3 profiles.
type DataManagementS3ProfileView struct {
	ProfileID                 string               `json:"profile_id"`
	Name                      string               `json:"name"`
	IsActive                  bool                 `json:"is_active"`
	SecretAccessKeyConfigured bool                 `json:"secret_access_key_configured"`
	S3                        DataManagementS3View `json:"s3"`
	CreatedAt                 string               `json:"created_at,omitempty"`
	UpdatedAt                 string               `json:"updated_at,omitempty"`
}

// DataManagementS3ProfilesListView wraps S3 profiles list.
type DataManagementS3ProfilesListView struct {
	Items []DataManagementS3ProfileView `json:"items"`
}

// DataManagementDeletedView acknowledges profile deletion.
type DataManagementDeletedView struct {
	Deleted bool `json:"deleted"`
}

// DataManagementTestS3View reports sanitized S3 connectivity check result.
type DataManagementTestS3View struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// DataManagementArtifactView replaces host artifact.local_path with basename file_name only.
type DataManagementArtifactView struct {
	FileName  string `json:"file_name,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256,omitempty"`
}

// DataManagementS3ObjectView holds non-secret S3 object metadata.
type DataManagementS3ObjectView struct {
	Bucket string `json:"bucket,omitempty"`
	Key    string `json:"key,omitempty"`
	ETag   string `json:"etag,omitempty"`
}

// DataManagementBackupJobView strips local_path, idempotency_key, and raw host errors.
type DataManagementBackupJobView struct {
	JobID        string                      `json:"job_id"`
	BackupType   string                      `json:"backup_type"`
	Status       string                      `json:"status"`
	TriggeredBy  string                      `json:"triggered_by"`
	S3ProfileID  string                      `json:"s3_profile_id,omitempty"`
	PostgresID   string                      `json:"postgres_profile_id,omitempty"`
	RedisID      string                      `json:"redis_profile_id,omitempty"`
	StartedAt    string                      `json:"started_at,omitempty"`
	FinishedAt   string                      `json:"finished_at,omitempty"`
	ErrorSummary string                      `json:"error_summary,omitempty"`
	Artifact     *DataManagementArtifactView `json:"artifact,omitempty"`
	S3           *DataManagementS3ObjectView `json:"s3,omitempty"`
}

// DataManagementBackupJobsListView wraps paginated backup jobs.
type DataManagementBackupJobsListView struct {
	Items         []DataManagementBackupJobView `json:"items"`
	NextPageToken string                        `json:"next_page_token,omitempty"`
}

// DataManagementCreateJobView is returned by POST /backups.
type DataManagementCreateJobView struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

var (
	reWinPath    = regexp.MustCompile(`[A-Za-z]:\\[^\s'":;,)\]]+`)
	reUnixPath   = regexp.MustCompile(`(?m)(^|[\s'":=(])/(?:[A-Za-z0-9._-]+/)+[A-Za-z0-9._-]+`)
	reSecretKV   = regexp.MustCompile(`(?i)\b(password|passwd|secret|secret_access_key|access_key|token|api_key)\s*[:=]\s*[^\s,;]+`)
	reMultiSpace = regexp.MustCompile(`\s+`)
)

func sanitizeDMText(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = reSecretKV.ReplaceAllString(s, "$1=[redacted]")
	s = reWinPath.ReplaceAllString(s, "[path]")
	s = reUnixPath.ReplaceAllString(s, "$1[path]")
	s = reMultiSpace.ReplaceAllString(s, " ")
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes])
	}
	return s
}

func safeDMBaseName(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if s == "" {
		return ""
	}
	base := path.Base(s)
	if base == "" || base == "." || base == "/" || base == ".." {
		return ""
	}
	return base
}

func normalizeDMReasonCode(enabled bool, raw string) string {
	if enabled {
		return ""
	}
	switch strings.TrimSpace(raw) {
	case "DATA_MANAGEMENT_DEPRECATED",
		"DATA_MANAGEMENT_AGENT_SOCKET_MISSING",
		"DATA_MANAGEMENT_AGENT_UNAVAILABLE":
		return strings.TrimSpace(raw)
	case "":
		return "DATA_MANAGEMENT_AGENT_UNAVAILABLE"
	default:
		return "DATA_MANAGEMENT_AGENT_UNAVAILABLE"
	}
}

type dmS3Wire struct {
	Enabled                   bool   `json:"enabled"`
	Endpoint                  string `json:"endpoint"`
	Region                    string `json:"region"`
	Bucket                    string `json:"bucket"`
	AccessKeyID               string `json:"access_key_id"`
	SecretAccessKey           string `json:"secret_access_key"`
	SecretAccessKeyConfigured bool   `json:"secret_access_key_configured"`
	Prefix                    string `json:"prefix"`
	ForcePathStyle            bool   `json:"force_path_style"`
	UseSSL                    bool   `json:"use_ssl"`
}

func (w dmS3Wire) toView(extraConfigured bool) DataManagementS3View {
	return DataManagementS3View{
		Enabled:                   w.Enabled,
		Endpoint:                  w.Endpoint,
		Region:                    w.Region,
		Bucket:                    w.Bucket,
		AccessKeyID:               w.AccessKeyID,
		SecretAccessKeyConfigured: w.SecretAccessKeyConfigured || extraConfigured || strings.TrimSpace(w.SecretAccessKey) != "",
		Prefix:                    w.Prefix,
		ForcePathStyle:            w.ForcePathStyle,
		UseSSL:                    w.UseSSL,
	}
}

type dmSourceProfileWire struct {
	SourceType         string `json:"source_type"`
	ProfileID          string `json:"profile_id"`
	Name               string `json:"name"`
	IsActive           bool   `json:"is_active"`
	PasswordConfigured bool   `json:"password_configured"`
	Config             struct {
		Host          string `json:"host"`
		Port          int32  `json:"port"`
		User          string `json:"user"`
		Password      string `json:"password"`
		Database      string `json:"database"`
		SSLMode       string `json:"ssl_mode"`
		Addr          string `json:"addr"`
		Username      string `json:"username"`
		DB            int32  `json:"db"`
		ContainerName string `json:"container_name"`
	} `json:"config"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (w dmSourceProfileWire) toView() DataManagementSourceProfileView {
	return DataManagementSourceProfileView{
		SourceType:         w.SourceType,
		ProfileID:          w.ProfileID,
		Name:               w.Name,
		IsActive:           w.IsActive,
		PasswordConfigured: w.PasswordConfigured || strings.TrimSpace(w.Config.Password) != "",
		Config: DataManagementSourceConfigView{
			Host:          w.Config.Host,
			Port:          w.Config.Port,
			User:          w.Config.User,
			Database:      w.Config.Database,
			SSLMode:       w.Config.SSLMode,
			Addr:          w.Config.Addr,
			Username:      w.Config.Username,
			DB:            w.Config.DB,
			ContainerName: w.Config.ContainerName,
		},
		CreatedAt: w.CreatedAt,
		UpdatedAt: w.UpdatedAt,
	}
}

type dmS3ProfileWire struct {
	ProfileID                 string   `json:"profile_id"`
	Name                      string   `json:"name"`
	IsActive                  bool     `json:"is_active"`
	SecretAccessKeyConfigured bool     `json:"secret_access_key_configured"`
	S3                        dmS3Wire `json:"s3"`
	CreatedAt                 string   `json:"created_at"`
	UpdatedAt                 string   `json:"updated_at"`
}

func (w dmS3ProfileWire) toView() DataManagementS3ProfileView {
	s3 := w.S3.toView(w.SecretAccessKeyConfigured)
	return DataManagementS3ProfileView{
		ProfileID:                 w.ProfileID,
		Name:                      w.Name,
		IsActive:                  w.IsActive,
		SecretAccessKeyConfigured: s3.SecretAccessKeyConfigured,
		S3:                        s3,
		CreatedAt:                 w.CreatedAt,
		UpdatedAt:                 w.UpdatedAt,
	}
}

type dmBackupJobWire struct {
	JobID        string `json:"job_id"`
	BackupType   string `json:"backup_type"`
	Status       string `json:"status"`
	TriggeredBy  string `json:"triggered_by"`
	S3ProfileID  string `json:"s3_profile_id"`
	PostgresID   string `json:"postgres_profile_id"`
	RedisID      string `json:"redis_profile_id"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at"`
	ErrorMessage string `json:"error_message"`
	Artifact     *struct {
		LocalPath string `json:"local_path"`
		SizeBytes int64  `json:"size_bytes"`
		SHA256    string `json:"sha256"`
	} `json:"artifact"`
	S3 *DataManagementS3ObjectView `json:"s3"`
}

func (w dmBackupJobWire) toView() DataManagementBackupJobView {
	out := DataManagementBackupJobView{
		JobID:        w.JobID,
		BackupType:   w.BackupType,
		Status:       w.Status,
		TriggeredBy:  w.TriggeredBy,
		S3ProfileID:  w.S3ProfileID,
		PostgresID:   w.PostgresID,
		RedisID:      w.RedisID,
		StartedAt:    w.StartedAt,
		FinishedAt:   w.FinishedAt,
		ErrorSummary: sanitizeDMText(w.ErrorMessage, 200),
	}
	if w.Artifact != nil {
		fname := safeDMBaseName(w.Artifact.LocalPath)
		if fname != "" || w.Artifact.SizeBytes > 0 || w.Artifact.SHA256 != "" {
			out.Artifact = &DataManagementArtifactView{
				FileName:  fname,
				SizeBytes: w.Artifact.SizeBytes,
				SHA256:    w.Artifact.SHA256,
			}
		}
	}
	if w.S3 != nil && (w.S3.Bucket != "" || w.S3.Key != "" || w.S3.ETag != "") {
		out.S3 = &DataManagementS3ObjectView{
			Bucket: w.S3.Bucket,
			Key:    w.S3.Key,
			ETag:   w.S3.ETag,
		}
	}
	return out
}

type dmConfigWire struct {
	SourceMode        string `json:"source_mode"`
	RetentionDays     int32  `json:"retention_days"`
	KeepLast          int32  `json:"keep_last"`
	ActivePostgresID  string `json:"active_postgres_profile_id"`
	ActiveRedisID     string `json:"active_redis_profile_id"`
	ActiveS3ProfileID string `json:"active_s3_profile_id"`
	Postgres          struct {
		Host               string `json:"host"`
		Port               int32  `json:"port"`
		User               string `json:"user"`
		Password           string `json:"password"`
		PasswordConfigured bool   `json:"password_configured"`
		Database           string `json:"database"`
		SSLMode            string `json:"ssl_mode"`
		ContainerName      string `json:"container_name"`
	} `json:"postgres"`
	Redis struct {
		Addr               string `json:"addr"`
		Username           string `json:"username"`
		Password           string `json:"password"`
		PasswordConfigured bool   `json:"password_configured"`
		DB                 int32  `json:"db"`
		ContainerName      string `json:"container_name"`
	} `json:"redis"`
	S3 dmS3Wire `json:"s3"`
}

func mapDMConfig(raw json.RawMessage) (any, error) {
	wire, err := DecodeOfficialData[dmConfigWire](raw)
	if err != nil {
		return nil, err
	}
	return DataManagementConfigView{
		SourceMode:        wire.SourceMode,
		RetentionDays:     wire.RetentionDays,
		KeepLast:          wire.KeepLast,
		ActivePostgresID:  wire.ActivePostgresID,
		ActiveRedisID:     wire.ActiveRedisID,
		ActiveS3ProfileID: wire.ActiveS3ProfileID,
		Postgres: DataManagementPostgresView{
			Host:               wire.Postgres.Host,
			Port:               wire.Postgres.Port,
			User:               wire.Postgres.User,
			PasswordConfigured: wire.Postgres.PasswordConfigured || strings.TrimSpace(wire.Postgres.Password) != "",
			Database:           wire.Postgres.Database,
			SSLMode:            wire.Postgres.SSLMode,
			ContainerName:      wire.Postgres.ContainerName,
		},
		Redis: DataManagementRedisView{
			Addr:               wire.Redis.Addr,
			Username:           wire.Redis.Username,
			PasswordConfigured: wire.Redis.PasswordConfigured || strings.TrimSpace(wire.Redis.Password) != "",
			DB:                 wire.Redis.DB,
			ContainerName:      wire.Redis.ContainerName,
		},
		S3: wire.S3.toView(false),
	}, nil
}

// RegisterDataManagement registers strict response mappers for all 17
// /api/v1/admin/data-management/* endpoints.
func RegisterDataManagement(r *Registry) {
	r.MustRegister("system.dm.agent.health", func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[struct {
			Enabled bool   `json:"enabled"`
			Reason  string `json:"reason"`
			Agent   *struct {
				Status        string `json:"status"`
				Version       string `json:"version"`
				UptimeSeconds int64  `json:"uptime_seconds"`
			} `json:"agent"`
		}](raw)
		if err != nil {
			return nil, err
		}
		out := DataManagementAgentHealthView{
			Enabled:    wire.Enabled,
			Status:     "unavailable",
			ReasonCode: normalizeDMReasonCode(wire.Enabled, wire.Reason),
		}
		if wire.Enabled {
			out.Status = "healthy"
		}
		if wire.Agent != nil {
			if st := strings.TrimSpace(wire.Agent.Status); st != "" {
				out.Status = st
			}
			out.Version = strings.TrimSpace(wire.Agent.Version)
			uptime := wire.Agent.UptimeSeconds
			if uptime < 0 {
				uptime = 0
			}
			out.UptimeSeconds = &uptime
		}
		return out, nil
	})

	r.MustRegister("system.dm.config.get", mapDMConfig)
	r.MustRegister("system.dm.config.update", mapDMConfig)

	r.MustRegister("system.dm.sources.list", func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[struct {
			Items []dmSourceProfileWire `json:"items"`
		}](raw)
		if err != nil {
			return nil, err
		}
		items := make([]DataManagementSourceProfileView, 0, len(wire.Items))
		for _, item := range wire.Items {
			items = append(items, item.toView())
		}
		return DataManagementSourceProfilesListView{Items: items}, nil
	})
	mapSourceOne := func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[dmSourceProfileWire](raw)
		if err != nil {
			return nil, err
		}
		return wire.toView(), nil
	}
	r.MustRegister("system.dm.sources.create", mapSourceOne)
	r.MustRegister("system.dm.sources.update", mapSourceOne)
	r.MustRegister("system.dm.sources.delete", func(raw json.RawMessage) (any, error) {
		if _, err := DecodeOfficialData[json.RawMessage](raw); err != nil {
			return nil, err
		}
		return DataManagementDeletedView{Deleted: true}, nil
	})
	r.MustRegister("system.dm.sources.activate", mapSourceOne)

	r.MustRegister("system.dm.s3.test", func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[DataManagementTestS3View](raw)
		if err != nil {
			return nil, err
		}
		wire.Message = sanitizeDMText(wire.Message, 200)
		return wire, nil
	})
	r.MustRegister("system.dm.s3.list", func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[struct {
			Items []dmS3ProfileWire `json:"items"`
		}](raw)
		if err != nil {
			return nil, err
		}
		items := make([]DataManagementS3ProfileView, 0, len(wire.Items))
		for _, item := range wire.Items {
			items = append(items, item.toView())
		}
		return DataManagementS3ProfilesListView{Items: items}, nil
	})
	mapS3One := func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[dmS3ProfileWire](raw)
		if err != nil {
			return nil, err
		}
		return wire.toView(), nil
	}
	r.MustRegister("system.dm.s3.create", mapS3One)
	r.MustRegister("system.dm.s3.update", mapS3One)
	r.MustRegister("system.dm.s3.delete", func(raw json.RawMessage) (any, error) {
		if _, err := DecodeOfficialData[json.RawMessage](raw); err != nil {
			return nil, err
		}
		return DataManagementDeletedView{Deleted: true}, nil
	})
	r.MustRegister("system.dm.s3.activate", mapS3One)

	r.MustRegister("system.dm.backups.create", func(raw json.RawMessage) (any, error) {
		return DecodeOfficialData[DataManagementCreateJobView](raw)
	})
	r.MustRegister("system.dm.backups.list", func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[struct {
			Items         []dmBackupJobWire `json:"items"`
			NextPageToken string            `json:"next_page_token"`
		}](raw)
		if err != nil {
			return nil, err
		}
		items := make([]DataManagementBackupJobView, 0, len(wire.Items))
		for _, item := range wire.Items {
			items = append(items, item.toView())
		}
		return DataManagementBackupJobsListView{
			Items:         items,
			NextPageToken: wire.NextPageToken,
		}, nil
	})
	r.MustRegister("system.dm.backups.get", func(raw json.RawMessage) (any, error) {
		wire, err := DecodeOfficialData[dmBackupJobWire](raw)
		if err != nil {
			return nil, err
		}
		return wire.toView(), nil
	})
}
