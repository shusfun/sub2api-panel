package testkit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const dmUpstreamPath = "/admin/data-management"

type mockDataManagementState struct {
	config         map[string]any
	sourceProfiles map[string][]map[string]any
	s3Profiles     []map[string]any
	jobs           []map[string]any
	jobSeq         int
}

func (f *fixture) ensurePreviewDM() *mockDataManagementState {
	if f.previewDM != nil {
		return f.previewDM
	}
	now := time.Now().UTC()
	f.previewDM = &mockDataManagementState{
		config: map[string]any{
			"source_mode":                "direct",
			"backup_root":                "/var/lib/sub2api/backups",
			"sqlite_path":                "/var/lib/sub2api/legacy.db",
			"retention_days":             14,
			"keep_last":                  10,
			"active_postgres_profile_id": "pg-primary",
			"active_redis_profile_id":    "redis-primary",
			"active_s3_profile_id":       "s3-primary",
			"postgres": map[string]any{
				"host":                "127.0.0.1",
				"port":                5432,
				"user":                "sub2api",
				"password":            "leak-pg-password",
				"password_configured": true,
				"database":            "sub2api",
				"ssl_mode":            "disable",
				"container_name":      "",
			},
			"redis": map[string]any{
				"addr":                "127.0.0.1:6379",
				"username":            "",
				"password":            "leak-redis-password",
				"password_configured": true,
				"db":                  0,
				"container_name":      "",
			},
			"s3": map[string]any{
				"enabled":                      true,
				"endpoint":                     "https://s3.example.test",
				"region":                       "us-east-1",
				"bucket":                       "sub2api-dm-backups",
				"access_key_id":                "AKIADMEXAMPLE",
				"secret_access_key":            "leak-s3-secret",
				"secret_access_key_configured": true,
				"prefix":                       "dm/",
				"force_path_style":             true,
				"use_ssl":                      true,
			},
		},
		sourceProfiles: map[string][]map[string]any{
			"postgres": {
				{
					"source_type":         "postgres",
					"profile_id":          "pg-primary",
					"name":                "主库 PostgreSQL",
					"is_active":           true,
					"password_configured": true,
					"config": map[string]any{
						"host":           "127.0.0.1",
						"port":           5432,
						"user":           "sub2api",
						"password":       "leak-pg-profile-password",
						"database":       "sub2api",
						"ssl_mode":       "disable",
						"addr":           "",
						"username":       "",
						"db":             0,
						"container_name": "",
					},
					"created_at": now.Add(-48 * time.Hour).Format(time.RFC3339),
					"updated_at": now.Add(-2 * time.Hour).Format(time.RFC3339),
				},
			},
			"redis": {
				{
					"source_type":         "redis",
					"profile_id":          "redis-primary",
					"name":                "主缓存 Redis",
					"is_active":           true,
					"password_configured": true,
					"config": map[string]any{
						"host":           "",
						"port":           0,
						"user":           "",
						"password":       "leak-redis-profile-password",
						"database":       "",
						"ssl_mode":       "",
						"addr":           "127.0.0.1:6379",
						"username":       "",
						"db":             0,
						"container_name": "",
					},
					"created_at": now.Add(-48 * time.Hour).Format(time.RFC3339),
					"updated_at": now.Add(-3 * time.Hour).Format(time.RFC3339),
				},
			},
		},
		s3Profiles: []map[string]any{
			{
				"profile_id":                   "s3-primary",
				"name":                         "默认对象存储",
				"is_active":                    true,
				"secret_access_key_configured": true,
				"s3": map[string]any{
					"enabled":                      true,
					"endpoint":                     "https://s3.example.test",
					"region":                       "us-east-1",
					"bucket":                       "sub2api-dm-backups",
					"access_key_id":                "AKIADMEXAMPLE",
					"secret_access_key":            "leak-s3-profile-secret",
					"secret_access_key_configured": true,
					"prefix":                       "dm/",
					"force_path_style":             true,
					"use_ssl":                      true,
				},
				"created_at": now.Add(-48 * time.Hour).Format(time.RFC3339),
				"updated_at": now.Add(-1 * time.Hour).Format(time.RFC3339),
			},
		},
		jobs: []map[string]any{
			{
				"job_id":              "job-20261221-01",
				"backup_type":         "full",
				"status":              "succeeded",
				"triggered_by":        "admin:1",
				"idempotency_key":     "leak-idempotency-key",
				"upload_to_s3":        true,
				"s3_profile_id":       "s3-primary",
				"postgres_profile_id": "pg-primary",
				"redis_profile_id":    "redis-primary",
				"started_at":          now.Add(-90 * time.Minute).Format(time.RFC3339),
				"finished_at":         now.Add(-87 * time.Minute).Format(time.RFC3339),
				"artifact": map[string]any{
					"local_path": "/var/lib/sub2api/backups/full-20261221-01.tar.gz.enc",
					"size_bytes": 68157440,
					"sha256":     "deadbeef0123456789abcdef0123456789abcdef0123456789abcdef01234567",
				},
				"s3": map[string]any{
					"bucket": "sub2api-dm-backups",
					"key":    "dm/full-20261221-01.tar.gz.enc",
					"etag":   "\"etag-demo-1\"",
				},
			},
			{
				"job_id":              "job-20261220-02",
				"backup_type":         "redis",
				"status":              "failed",
				"triggered_by":        "admin:1",
				"redis_profile_id":    "redis-primary",
				"started_at":          now.Add(-24 * time.Hour).Format(time.RFC3339),
				"finished_at":         now.Add(-24*time.Hour + 2*time.Minute).Format(time.RFC3339),
				"error_message":       "failed reading /var/lib/redis/dump.rdb password=topsecret",
			},
		},
		jobSeq: 2,
	}
	return f.previewDM
}

func (f *fixture) servePreviewDataManagement(w http.ResponseWriter, r *http.Request, path string) bool {
	if path != dmUpstreamPath && !strings.HasPrefix(path, dmUpstreamPath+"/") {
		return false
	}
	siteKey := strings.TrimSpace(r.Header.Get("X-Preview-Site-Key"))
	agentDisabled := siteKey == "site-sg-02"
	rest := strings.TrimPrefix(path, dmUpstreamPath)

	if rest == "/agent/health" && r.Method == http.MethodGet {
		if agentDisabled {
			officialSuccess(w, map[string]any{
				"enabled":     false,
				"reason":      "DATA_MANAGEMENT_DEPRECATED",
				"socket_path": "/tmp/sub2api-datamanagement.sock",
			})
			return true
		}
		officialSuccess(w, map[string]any{
			"enabled":     true,
			"reason":      "",
			"socket_path": "/tmp/sub2api-datamanagement.sock",
			"agent": map[string]any{
				"status":         "healthy",
				"version":        "1.4.2",
				"uptime_seconds": 86420,
			},
		})
		return true
	}

	if agentDisabled {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":"DATA_MANAGEMENT_DEPRECATED","message":"data management agent is unavailable"}`))
		return true
	}

	f.previewMu.Lock()
	defer f.previewMu.Unlock()
	dm := f.ensurePreviewDM()

	switch {
	case rest == "/config" && r.Method == http.MethodGet:
		officialSuccess(w, dm.config)
		return true
	case rest == "/config" && r.Method == http.MethodPut:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		for _, k := range []string{"source_mode", "retention_days", "keep_last", "active_postgres_profile_id", "active_redis_profile_id", "active_s3_profile_id"} {
			if v, ok := in[k]; ok {
				dm.config[k] = v
			}
		}
		officialSuccess(w, dm.config)
		return true
	case strings.HasPrefix(rest, "/sources/"):
		return f.servePreviewDMSources(w, r, dm, strings.TrimPrefix(rest, "/sources/"))
	case rest == "/s3/test" && r.Method == http.MethodPost:
		officialSuccess(w, map[string]any{"ok": true, "message": "S3 bucket reachable"})
		return true
	case rest == "/s3/profiles" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{"items": dm.s3Profiles})
		return true
	case rest == "/s3/profiles" && r.Method == http.MethodPost:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		id := fmt.Sprint(in["profile_id"])
		setActive, _ := in["set_active"].(bool)
		if setActive {
			for _, p := range dm.s3Profiles {
				p["is_active"] = false
			}
			dm.config["active_s3_profile_id"] = id
		}
		prof := map[string]any{
			"profile_id":                   id,
			"name":                         in["name"],
			"is_active":                    setActive,
			"secret_access_key_configured": fmt.Sprint(in["secret_access_key"]) != "",
			"s3": map[string]any{
				"enabled":                      in["enabled"],
				"endpoint":                     in["endpoint"],
				"region":                       in["region"],
				"bucket":                       in["bucket"],
				"access_key_id":                in["access_key_id"],
				"secret_access_key_configured": fmt.Sprint(in["secret_access_key"]) != "",
				"prefix":                       in["prefix"],
				"force_path_style":             in["force_path_style"],
				"use_ssl":                      in["use_ssl"],
			},
			"created_at": time.Now().UTC().Format(time.RFC3339),
			"updated_at": time.Now().UTC().Format(time.RFC3339),
		}
		dm.s3Profiles = append(dm.s3Profiles, prof)
		officialSuccess(w, prof)
		return true
	case strings.HasPrefix(rest, "/s3/profiles/"):
		tail := strings.TrimPrefix(rest, "/s3/profiles/")
		profileID, action, _ := strings.Cut(tail, "/")
		idx := slices.IndexFunc(dm.s3Profiles, func(p map[string]any) bool { return p["profile_id"] == profileID })
		if idx < 0 {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		switch {
		case action == "" && r.Method == http.MethodPut:
			var in map[string]any
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			dm.s3Profiles[idx]["name"] = in["name"]
			dm.s3Profiles[idx]["updated_at"] = time.Now().UTC().Format(time.RFC3339)
			officialSuccess(w, dm.s3Profiles[idx])
		case action == "" && r.Method == http.MethodDelete:
			dm.s3Profiles = slices.Delete(dm.s3Profiles, idx, idx+1)
			officialSuccess(w, map[string]bool{"deleted": true})
		case action == "activate" && r.Method == http.MethodPost:
			for _, p := range dm.s3Profiles {
				p["is_active"] = false
			}
			dm.s3Profiles[idx]["is_active"] = true
			dm.config["active_s3_profile_id"] = profileID
			officialSuccess(w, dm.s3Profiles[idx])
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		return true
	case rest == "/backups" && r.Method == http.MethodGet:
		officialSuccess(w, map[string]any{"items": dm.jobs})
		return true
	case rest == "/backups" && r.Method == http.MethodPost:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		dm.jobSeq++
		jobID := fmt.Sprintf("job-%s-%02d", time.Now().UTC().Format("20060102"), dm.jobSeq)
		job := map[string]any{
			"job_id":       jobID,
			"backup_type":  in["backup_type"],
			"status":       "queued",
			"triggered_by": "admin:1",
			"upload_to_s3": in["upload_to_s3"],
			"started_at":   time.Now().UTC().Format(time.RFC3339),
		}
		dm.jobs = append([]map[string]any{job}, dm.jobs...)
		officialSuccess(w, map[string]any{"job_id": jobID, "status": "queued"})
		return true
	case strings.HasPrefix(rest, "/backups/") && r.Method == http.MethodGet:
		jobID := strings.TrimPrefix(rest, "/backups/")
		idx := slices.IndexFunc(dm.jobs, func(j map[string]any) bool { return j["job_id"] == jobID })
		if idx < 0 {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		officialSuccess(w, dm.jobs[idx])
		return true
	default:
		return false
	}
}

func (f *fixture) servePreviewDMSources(w http.ResponseWriter, r *http.Request, dm *mockDataManagementState, tail string) bool {
	parts := strings.Split(tail, "/")
	if len(parts) < 2 || parts[1] != "profiles" {
		return false
	}
	sourceType := parts[0]
	if sourceType != "postgres" && sourceType != "redis" {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	items := dm.sourceProfiles[sourceType]
	if len(parts) == 2 {
		switch r.Method {
		case http.MethodGet:
			officialSuccess(w, map[string]any{"items": items})
			return true
		case http.MethodPost:
			var in map[string]any
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return true
			}
			id := fmt.Sprint(in["profile_id"])
			setActive, _ := in["set_active"].(bool)
			if setActive {
				for _, p := range items {
					p["is_active"] = false
				}
			}
			cfg, _ := in["config"].(map[string]any)
			prof := map[string]any{
				"source_type":         sourceType,
				"profile_id":          id,
				"name":                in["name"],
				"is_active":           setActive,
				"password_configured": cfg != nil && fmt.Sprint(cfg["password"]) != "",
				"config":              cfg,
				"created_at":          time.Now().UTC().Format(time.RFC3339),
				"updated_at":          time.Now().UTC().Format(time.RFC3339),
			}
			dm.sourceProfiles[sourceType] = append(items, prof)
			officialSuccess(w, prof)
			return true
		}
	}
	profileID := parts[2]
	action := ""
	if len(parts) > 3 {
		action = parts[3]
	}
	idx := slices.IndexFunc(items, func(p map[string]any) bool { return p["profile_id"] == profileID })
	if idx < 0 {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	switch {
	case action == "" && r.Method == http.MethodPut:
		var in map[string]any
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return true
		}
		items[idx]["name"] = in["name"]
		items[idx]["updated_at"] = time.Now().UTC().Format(time.RFC3339)
		officialSuccess(w, items[idx])
	case action == "" && r.Method == http.MethodDelete:
		dm.sourceProfiles[sourceType] = slices.Delete(items, idx, idx+1)
		officialSuccess(w, map[string]bool{"deleted": true})
	case action == "activate" && r.Method == http.MethodPost:
		for _, p := range items {
			p["is_active"] = false
		}
		items[idx]["is_active"] = true
		officialSuccess(w, items[idx])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	return true
}
