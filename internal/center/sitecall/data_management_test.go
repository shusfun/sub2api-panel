package sitecall

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDataManagementMappersStripHostInfoAndSecrets(t *testing.T) {
	// 1. agent/health strips socket_path and normalizes reason.
	rawHealth := json.RawMessage(`{"code":0,"data":{"enabled":false,"reason":"DATA_MANAGEMENT_DEPRECATED","socket_path":"/var/run/secret.sock"}}`)
	hv, err := MapAs[DataManagementAgentHealthView](nil, "system.dm.agent.health", rawHealth)
	if err != nil {
		t.Fatalf("health map failed: %v", err)
	}
	if hv.Enabled || hv.Status != "unavailable" || hv.ReasonCode != "DATA_MANAGEMENT_DEPRECATED" {
		t.Fatalf("unexpected disabled health view: %+v", hv)
	}
	b, _ := json.Marshal(hv)
	if strings.Contains(string(b), "socket_path") || strings.Contains(string(b), "/var/run/secret.sock") {
		t.Fatalf("socket_path leaked: %s", string(b))
	}

	rawHealthOK := json.RawMessage(`{"code":0,"data":{"enabled":true,"reason":"","socket_path":"/tmp/dm.sock","agent":{"status":"healthy","version":"1.4.2","uptime_seconds":123}}}`)
	hvOK, err := MapAs[DataManagementAgentHealthView](nil, "system.dm.agent.health", rawHealthOK)
	if err != nil || !hvOK.Enabled || hvOK.Status != "healthy" || hvOK.Version != "1.4.2" || hvOK.UptimeSeconds == nil || *hvOK.UptimeSeconds != 123 {
		t.Fatalf("unexpected enabled health view: %+v err=%v", hvOK, err)
	}

	// 2. config strips backup_root, sqlite_path, postgres.password, redis.password, s3.secret_access_key.
	rawCfg := json.RawMessage(`{"code":0,"data":{
		"source_mode":"direct",
		"backup_root":"/srv/backups",
		"sqlite_path":"/srv/legacy.db",
		"retention_days":14,
		"keep_last":10,
		"active_postgres_profile_id":"pg-1",
		"active_redis_profile_id":"rd-1",
		"active_s3_profile_id":"s3-1",
		"postgres":{"host":"db","port":5432,"user":"u","password":"pg-secret-password","password_configured":false,"database":"app","ssl_mode":"disable","container_name":""},
		"redis":{"addr":"rd:6379","username":"","password":"redis-secret-password","password_configured":true,"db":0,"container_name":""},
		"s3":{"enabled":true,"endpoint":"https://s3.test","region":"us-east-1","bucket":"b","access_key_id":"AK","secret_access_key":"s3-secret-val","secret_access_key_configured":false,"prefix":"p/","force_path_style":true,"use_ssl":true}
	}}`)
	cv, err := MapAs[DataManagementConfigView](nil, "system.dm.config.get", rawCfg)
	if err != nil {
		t.Fatalf("config map failed: %v", err)
	}
	if !cv.Postgres.PasswordConfigured || !cv.Redis.PasswordConfigured || !cv.S3.SecretAccessKeyConfigured {
		t.Fatalf("expected configured flags true: %+v", cv)
	}
	cb, _ := json.Marshal(cv)
	for _, forbidden := range []string{"backup_root", "/srv/backups", "sqlite_path", "legacy.db", "pg-secret-password", "redis-secret-password", "s3-secret-val"} {
		if strings.Contains(string(cb), forbidden) {
			t.Fatalf("config leaked %q: %s", forbidden, string(cb))
		}
	}

	// 3. source profile strips config.password.
	rawSrc := json.RawMessage(`{"code":0,"data":{"items":[{"source_type":"postgres","profile_id":"pg-1","name":"Primary","is_active":true,"password_configured":false,"config":{"host":"db","port":5432,"user":"u","password":"src-password","database":"app"}}]}}`)
	sv, err := MapAs[DataManagementSourceProfilesListView](nil, "system.dm.sources.list", rawSrc)
	if err != nil || len(sv.Items) != 1 || !sv.Items[0].PasswordConfigured {
		t.Fatalf("unexpected source list view: %+v err=%v", sv, err)
	}
	sb, _ := json.Marshal(sv)
	if strings.Contains(string(sb), "src-password") || strings.Contains(string(sb), `"password"`) {
		t.Fatalf("source profile leaked password: %s", string(sb))
	}

	// 4. s3 profile strips s3.secret_access_key.
	rawS3 := json.RawMessage(`{"code":0,"data":{"items":[{"profile_id":"s3-1","name":"S3","is_active":true,"secret_access_key_configured":false,"s3":{"enabled":true,"region":"us-east-1","bucket":"b","secret_access_key":"raw-s3-sec"}}]}}`)
	s3v, err := MapAs[DataManagementS3ProfilesListView](nil, "system.dm.s3.list", rawS3)
	if err != nil || len(s3v.Items) != 1 || !s3v.Items[0].SecretAccessKeyConfigured {
		t.Fatalf("unexpected s3 list view: %+v err=%v", s3v, err)
	}
	s3b, _ := json.Marshal(s3v)
	if strings.Contains(string(s3b), "raw-s3-sec") || strings.Contains(string(s3b), `"secret_access_key"`) {
		t.Fatalf("s3 profile leaked secret: %s", string(s3b))
	}

	// 5. backup job strips artifact.local_path, idempotency_key, and sanitizes host paths/secrets from error_message.
	rawJob := json.RawMessage(`{"code":0,"data":{
		"job_id":"job-1",
		"backup_type":"full",
		"status":"failed",
		"triggered_by":"admin:1",
		"idempotency_key":"idem-secret",
		"error_message":"cannot read /var/lib/redis/dump.rdb password=mysecretpass",
		"artifact":{"local_path":"/var/lib/sub2api/backups/full-01.tar.gz.enc","size_bytes":2048,"sha256":"abc"}
	}}`)
	jv, err := MapAs[DataManagementBackupJobView](nil, "system.dm.backups.get", rawJob)
	if err != nil {
		t.Fatalf("job map failed: %v", err)
	}
	if jv.Artifact == nil || jv.Artifact.FileName != "full-01.tar.gz.enc" || jv.Artifact.SizeBytes != 2048 {
		t.Fatalf("unexpected artifact view: %+v", jv.Artifact)
	}
	jb, _ := json.Marshal(jv)
	for _, forbidden := range []string{"local_path", "/var/lib/sub2api/backups", "idem-secret", "idempotency_key", "/var/lib/redis/dump.rdb", "mysecretpass"} {
		if strings.Contains(string(jb), forbidden) {
			t.Fatalf("backup job leaked %q: %s", forbidden, string(jb))
		}
	}

	// 6. safeDMBaseName handles Windows paths and traversal safely.
	if got := safeDMBaseName(`C:\backups\sub2api\dump.tar.gz`); got != "dump.tar.gz" {
		t.Fatalf("expected dump.tar.gz, got %q", got)
	}
	if got := safeDMBaseName(".."); got != "" {
		t.Fatalf("expected empty basename for '..', got %q", got)
	}
}
