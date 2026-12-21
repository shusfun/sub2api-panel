package system

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"sub2api-panel/internal/center/sitecall"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/core"
)

const dmPath = "/admin/data-management"

var dmSlugPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func (h *handler) dataManagementRoutes(mux *http.ServeMux) {
	h.s.Route(mux, "GET /api"+dmPath+"/agent/health", false, h.dmAgentHealth)
	h.s.Route(mux, "GET /api"+dmPath+"/config", false, h.dmGetConfig)
	h.s.Route(mux, "PUT /api"+dmPath+"/config", false, h.dmUpdateConfig)
	h.s.Route(mux, "GET /api"+dmPath+"/sources/{source_type}/profiles", false, h.dmListSourceProfiles)
	h.s.Route(mux, "POST /api"+dmPath+"/sources/{source_type}/profiles", false, h.dmCreateSourceProfile)
	h.s.Route(mux, "PUT /api"+dmPath+"/sources/{source_type}/profiles/{profile_id}", false, h.dmUpdateSourceProfile)
	h.s.Route(mux, "DELETE /api"+dmPath+"/sources/{source_type}/profiles/{profile_id}", false, h.dmDeleteSourceProfile)
	h.s.Route(mux, "POST /api"+dmPath+"/sources/{source_type}/profiles/{profile_id}/activate", false, h.dmActivateSourceProfile)
	h.s.Route(mux, "POST /api"+dmPath+"/s3/test", false, h.dmTestS3)
	h.s.Route(mux, "GET /api"+dmPath+"/s3/profiles", false, h.dmListS3Profiles)
	h.s.Route(mux, "POST /api"+dmPath+"/s3/profiles", false, h.dmCreateS3Profile)
	h.s.Route(mux, "PUT /api"+dmPath+"/s3/profiles/{profile_id}", false, h.dmUpdateS3Profile)
	h.s.Route(mux, "DELETE /api"+dmPath+"/s3/profiles/{profile_id}", false, h.dmDeleteS3Profile)
	h.s.Route(mux, "POST /api"+dmPath+"/s3/profiles/{profile_id}/activate", false, h.dmActivateS3Profile)
	h.s.Route(mux, "POST /api"+dmPath+"/backups", false, h.dmCreateBackupJob)
	h.s.Route(mux, "GET /api"+dmPath+"/backups", false, h.dmListBackupJobs)
	h.s.Route(mux, "GET /api"+dmPath+"/backups/{job_id}", false, h.dmGetBackupJob)
}

func dmStepUpCode(r *http.Request, bodyCode string) string {
	if c := strings.TrimSpace(bodyCode); c != "" {
		return c
	}
	if r == nil {
		return ""
	}
	if c := strings.TrimSpace(r.Header.Get("X-TOTP-Code")); c != "" {
		return c
	}
	if r.URL != nil {
		return strings.TrimSpace(r.URL.Query().Get("totp"))
	}
	return ""
}

func validateDMSourceType(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v != "postgres" && v != "redis" {
		return "", platform.FailField("source_type", "仅支持 postgres 或 redis")
	}
	return v, nil
}

func validateDMSlug(field, raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if !dmSlugPattern.MatchString(v) {
		return "", platform.FailField(field, "标识仅允许字母、数字、连字符和下划线")
	}
	return v, nil
}

func newDMOpID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		if len(trimmed) < 8 || len(trimmed) > 128 || strings.ContainsAny(trimmed, " \t\r\n/\\") {
			return "", platform.FailField("operation_id", "幂等操作号格式不正确")
		}
		return trimmed, nil
	}
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", platform.Fail(http.StatusInternalServerError, "service_unavailable")
	}
	return "dm-" + hex.EncodeToString(buf[:]), nil
}

type dmPostgresInput struct {
	Host          string `json:"host"`
	Port          int32  `json:"port"`
	User          string `json:"user"`
	Password      string `json:"password,omitempty"`
	Database      string `json:"database"`
	SSLMode       string `json:"ssl_mode"`
	ContainerName string `json:"container_name"`
}

type dmRedisInput struct {
	Addr          string `json:"addr"`
	Username      string `json:"username"`
	Password      string `json:"password,omitempty"`
	DB            int32  `json:"db"`
	ContainerName string `json:"container_name"`
}

type dmS3Input struct {
	Enabled         bool   `json:"enabled"`
	Endpoint        string `json:"endpoint"`
	Region          string `json:"region"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	Prefix          string `json:"prefix"`
	ForcePathStyle  bool   `json:"force_path_style"`
	UseSSL          bool   `json:"use_ssl"`
}

type dmSourceConfigInput struct {
	Host          string `json:"host"`
	Port          int32  `json:"port"`
	User          string `json:"user"`
	Password      string `json:"password,omitempty"`
	Database      string `json:"database"`
	SSLMode       string `json:"ssl_mode"`
	Addr          string `json:"addr"`
	Username      string `json:"username"`
	DB            int32  `json:"db"`
	ContainerName string `json:"container_name"`
}

func (h *handler) dmAgentHealth(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.DataManagementAgentHealthView](h.s, r.Context(), siteID, "system.dm.agent.health", nil, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmGetConfig(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.DataManagementConfigView](h.s, r.Context(), siteID, "system.dm.config.get", nil, nil)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmUpdateConfig(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		SourceMode        string          `json:"source_mode"`
		RetentionDays     int32           `json:"retention_days"`
		KeepLast          int32           `json:"keep_last"`
		ActivePostgresID  string          `json:"active_postgres_profile_id"`
		ActiveRedisID     string          `json:"active_redis_profile_id"`
		ActiveS3ProfileID string          `json:"active_s3_profile_id"`
		Postgres          dmPostgresInput `json:"postgres"`
		Redis             dmRedisInput    `json:"redis"`
		S3                dmS3Input       `json:"s3"`
		TOTP              string          `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	if input.SourceMode != "" && input.SourceMode != "direct" && input.SourceMode != "docker_exec" {
		return platform.FailField("source_mode", "仅支持 direct 或 docker_exec")
	}
	if input.RetentionDays < 0 || input.RetentionDays > 36500 {
		return platform.FailField("retention_days", "保留天数须在 0 到 36500 之间")
	}
	if input.KeepLast < 0 || input.KeepLast > 10000 {
		return platform.FailField("keep_last", "保留份数须在 0 到 10000 之间")
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, input.TOTP)); err != nil {
		return err
	}
	payload := struct {
		SourceMode        string          `json:"source_mode"`
		RetentionDays     int32           `json:"retention_days"`
		KeepLast          int32           `json:"keep_last"`
		ActivePostgresID  string          `json:"active_postgres_profile_id,omitempty"`
		ActiveRedisID     string          `json:"active_redis_profile_id,omitempty"`
		ActiveS3ProfileID string          `json:"active_s3_profile_id,omitempty"`
		Postgres          dmPostgresInput `json:"postgres"`
		Redis             dmRedisInput    `json:"redis"`
		S3                dmS3Input       `json:"s3"`
	}{
		SourceMode:        input.SourceMode,
		RetentionDays:     input.RetentionDays,
		KeepLast:          input.KeepLast,
		ActivePostgresID:  strings.TrimSpace(input.ActivePostgresID),
		ActiveRedisID:     strings.TrimSpace(input.ActiveRedisID),
		ActiveS3ProfileID: strings.TrimSpace(input.ActiveS3ProfileID),
		Postgres:          input.Postgres,
		Redis:             input.Redis,
		S3:                input.S3,
	}
	data, err := siteMutateAs[sitecall.DataManagementConfigView](h.s, r.Context(), siteID, "system.dm.config.update", nil, nil, payload, "")
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmCreateBackupJob(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteWrite(r, a)
	if err != nil {
		return err
	}
	input, err := platform.DecodeBody[struct {
		BackupType  string `json:"backup_type"`
		UploadToS3  bool   `json:"upload_to_s3"`
		S3ProfileID string `json:"s3_profile_id"`
		PostgresID  string `json:"postgres_profile_id"`
		RedisID     string `json:"redis_profile_id"`
		OperationID string `json:"operation_id"`
		TOTP        string `json:"totp"`
	}](r)
	if err != nil {
		return err
	}
	if input.BackupType != "postgres" && input.BackupType != "redis" && input.BackupType != "full" {
		return platform.FailField("backup_type", "仅支持 postgres、redis 或 full")
	}
	opID, err := newDMOpID(input.OperationID)
	if err != nil {
		return err
	}
	if err := h.s.RequireOptionalStepUp(r, a, dmStepUpCode(r, input.TOTP)); err != nil {
		return err
	}
	payload := struct {
		BackupType     string `json:"backup_type"`
		UploadToS3     bool   `json:"upload_to_s3"`
		S3ProfileID    string `json:"s3_profile_id,omitempty"`
		PostgresID     string `json:"postgres_profile_id,omitempty"`
		RedisID        string `json:"redis_profile_id,omitempty"`
		IdempotencyKey string `json:"idempotency_key"`
	}{
		BackupType:     input.BackupType,
		UploadToS3:     input.UploadToS3,
		S3ProfileID:    strings.TrimSpace(input.S3ProfileID),
		PostgresID:     strings.TrimSpace(input.PostgresID),
		RedisID:        strings.TrimSpace(input.RedisID),
		IdempotencyKey: opID,
	}
	data, err := siteMutateAs[sitecall.DataManagementCreateJobView](
		h.s, r.Context(), siteID, "system.dm.backups.create", nil, nil, payload, opID,
	)
	return platform.Send(w, http.StatusAccepted, data, err)
}

func (h *handler) dmListBackupJobs(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	query := map[string][]string{}
	q := r.URL.Query()
	if raw := strings.TrimSpace(q.Get("page_size")); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > 100 {
			return platform.FailField("page_size", "每页条数须在 1 到 100 之间")
		}
		query["page_size"] = []string{strconv.Itoa(n)}
	}
	if tok := strings.TrimSpace(q.Get("page_token")); tok != "" {
		query["page_token"] = []string{tok}
	}
	if st := strings.TrimSpace(q.Get("status")); st != "" {
		switch st {
		case "queued", "running", "succeeded", "failed", "partial_succeeded":
			query["status"] = []string{st}
		default:
			return platform.FailField("status", "无效的作业状态")
		}
	}
	if bt := strings.TrimSpace(q.Get("backup_type")); bt != "" {
		switch bt {
		case "postgres", "redis", "full":
			query["backup_type"] = []string{bt}
		default:
			return platform.FailField("backup_type", "仅支持 postgres、redis 或 full")
		}
	}
	data, err := siteQueryAs[sitecall.DataManagementBackupJobsListView](
		h.s, r.Context(), siteID, "system.dm.backups.list", nil, query,
	)
	return platform.Send(w, http.StatusOK, data, err)
}

func (h *handler) dmGetBackupJob(w http.ResponseWriter, r *http.Request, a core.SessionAuth) error {
	siteID, err := h.resolveSiteRead(r, a)
	if err != nil {
		return err
	}
	jobID, err := validateDMSlug("job_id", r.PathValue("job_id"))
	if err != nil {
		return err
	}
	data, err := siteQueryAs[sitecall.DataManagementBackupJobView](
		h.s, r.Context(), siteID, "system.dm.backups.get",
		map[string]string{"job_id": jobID}, nil,
	)
	return platform.Send(w, http.StatusOK, data, err)
}
