#!/usr/bin/env bash
# Rebuild the offline, sanitized Sub2API 0.2.30 snapshot environment from scratch.
# Enforces strict order: drop volumes -> start PG/Redis only -> import -> sanitize -> verify -> start app/proxy.
#
# Required env vars:
#   SNAPSHOT_FILE             Path to the pg_dump 18 .sql.gz (or .sql) snapshot file (kept outside repo)
#   SNAPSHOT_ADMIN_PASSWORD   Local test password applied to all users in the snapshot
#
# Optional env vars:
#   SNAPSHOT_PG_USER          (default: sub2api)
#   SNAPSHOT_PG_PASSWORD      (default: random, persisted in <runtime>/snapshot.env)
#   SNAPSHOT_PG_DB            (default: sub2api)
#   SNAPSHOT_REDIS_PASSWORD   (default: random, persisted in <runtime>/snapshot.env)
#   SNAPSHOT_RUNTIME_DIR      (default: <script_dir>/.runtime, gitignored)
#   SNAPSHOT_PG_IMAGE         (default: postgres:18-alpine)
#   SNAPSHOT_REDIS_IMAGE      (default: redis:8-alpine)
#   SNAPSHOT_APP_IMAGE        (default: ghcr.io/wei-shaw/sub2api:0.2.30)
#   SNAPSHOT_NGINX_IMAGE      (default: nginx:1.27-alpine)
#   SNAPSHOT_RO_ROLE          (default: panel_official_ro; pre-created NOLOGIN before import, then enabled LOGIN read-only via grants-ro.sql)
#   SNAPSHOT_RO_PASSWORD      (default: random, persisted in <runtime>/snapshot.env)
#   SNAPSHOT_GENERATE_KEY     (default: 1; calls official POST /api/v1/admin/settings/admin-api-keys and writes runtime/admin-api-key.txt)

set -euo pipefail

export MSYS_NO_PATHCONV=1

# Normalize Windows paths when running under Git Bash so Docker bind-mounts cleanly.
to_docker_path() {
  local p="$1"
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -m "$p"
  else
    printf '%s' "$p"
  fi
}

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
COMPOSE_FILE="$(to_docker_path "${SCRIPT_DIR}/compose.yaml")"
TMPL_FILE="${SCRIPT_DIR}/config.yaml.tmpl"
SANITIZE_SQL="${SCRIPT_DIR}/sanitize.sql"
GRANTS_RO_SQL="${SCRIPT_DIR}/grants-ro.sql"

: "${SNAPSHOT_FILE:?SNAPSHOT_FILE is required (path to .sql.gz or .sql snapshot)}"
: "${SNAPSHOT_ADMIN_PASSWORD:?SNAPSHOT_ADMIN_PASSWORD is required (local test password)}"

if [[ ! -f "$SNAPSHOT_FILE" ]]; then
  echo "ERROR: SNAPSHOT_FILE not found: $SNAPSHOT_FILE" >&2
  exit 1
fi

export SNAPSHOT_PG_USER="${SNAPSHOT_PG_USER:-sub2api}"
export SNAPSHOT_PG_DB="${SNAPSHOT_PG_DB:-sub2api}"
export SNAPSHOT_PG_IMAGE="${SNAPSHOT_PG_IMAGE:-postgres:18-alpine}"
export SNAPSHOT_REDIS_IMAGE="${SNAPSHOT_REDIS_IMAGE:-redis:8-alpine}"
export SNAPSHOT_APP_IMAGE="${SNAPSHOT_APP_IMAGE:-ghcr.io/wei-shaw/sub2api:0.2.30}"
export SNAPSHOT_NGINX_IMAGE="${SNAPSHOT_NGINX_IMAGE:-nginx:1.27-alpine}"
export SNAPSHOT_RO_ROLE="${SNAPSHOT_RO_ROLE:-panel_official_ro}"
export SNAPSHOT_GENERATE_KEY="${SNAPSHOT_GENERATE_KEY:-1}"
RAW_RUNTIME_DIR="${SNAPSHOT_RUNTIME_DIR:-${SCRIPT_DIR}/.runtime}"
mkdir -p "$RAW_RUNTIME_DIR"
# Local-only random passwords, generated once and reused by `docker compose --env-file`.
ENV_FILE="${RAW_RUNTIME_DIR}/snapshot.env"
if [[ ! -f "$ENV_FILE" ]]; then
  printf 'SNAPSHOT_PG_PASSWORD=%s\nSNAPSHOT_REDIS_PASSWORD=%s\nSNAPSHOT_RO_PASSWORD=%s\n' \
    "${SNAPSHOT_PG_PASSWORD:-$(openssl rand -hex 24)}" \
    "${SNAPSHOT_REDIS_PASSWORD:-$(openssl rand -hex 24)}" \
    "${SNAPSHOT_RO_PASSWORD:-$(openssl rand -hex 24)}" >"$ENV_FILE"
fi
set -a; . "$ENV_FILE"; set +a
if [[ -z "${SNAPSHOT_RO_PASSWORD:-}" ]]; then
  SNAPSHOT_RO_PASSWORD="$(openssl rand -hex 24)"
  printf 'SNAPSHOT_RO_PASSWORD=%s\n' "$SNAPSHOT_RO_PASSWORD" >>"$ENV_FILE"
  export SNAPSHOT_RO_PASSWORD
fi
chmod 600 "$ENV_FILE" 2>/dev/null || true
export SNAPSHOT_RUNTIME_DIR="$(to_docker_path "$RAW_RUNTIME_DIR")"

rand_hex32() {
  if command -v openssl >/dev/null 2>&1; then
    openssl rand -hex 32
  else
    od -An -tx1 -N32 /dev/urandom | tr -d ' \n'
  fi
}

escape_sed() {
  printf '%s' "$1" | sed -e 's/[&|\\]/\\&/g'
}

START_TS="$(date +%s)"
echo "[1/7] Stopping existing snapshot stack and removing volumes..."
docker compose -f "$COMPOSE_FILE" down -v --remove-orphans

echo "[2/7] Rendering config.yaml into runtime dir (fresh random JWT/TOTP keys)..."
JWT_SECRET="$(rand_hex32)"
TOTP_KEY="$(rand_hex32)"
CFG_PATH="${RAW_RUNTIME_DIR}/config.yaml"
sed \
  -e "s|__PG_USER__|$(escape_sed "$SNAPSHOT_PG_USER")|g" \
  -e "s|__PG_PASSWORD__|$(escape_sed "$SNAPSHOT_PG_PASSWORD")|g" \
  -e "s|__PG_DB__|$(escape_sed "$SNAPSHOT_PG_DB")|g" \
  -e "s|__REDIS_PASSWORD__|$(escape_sed "$SNAPSHOT_REDIS_PASSWORD")|g" \
  -e "s|__JWT_SECRET__|$(escape_sed "$JWT_SECRET")|g" \
  -e "s|__TOTP_ENCRYPTION_KEY__|$(escape_sed "$TOTP_KEY")|g" \
  "$TMPL_FILE" > "$CFG_PATH"
chmod 600 "$CFG_PATH" 2>/dev/null || true

echo "[3/7] Starting PostgreSQL 18 and Redis 8 ONLY (app stays stopped until sanitized)..."
docker compose -f "$COMPOSE_FILE" up -d --wait postgres redis

# Pre-create pg_trgm and referenced source roles (NOLOGIN) so pg_dump --clean GRANT/DEFAULT PRIVILEGES succeed cleanly.
docker exec -e PGPASSWORD="$SNAPSHOT_PG_PASSWORD" sub2api-snapshot-pg \
  psql -v ON_ERROR_STOP=1 -U "$SNAPSHOT_PG_USER" -d "$SNAPSHOT_PG_DB" -Atqc \
  "CREATE EXTENSION IF NOT EXISTS pg_trgm;
   DO \$\$ BEGIN
     IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'postgres') THEN
       CREATE ROLE postgres NOLOGIN;
     END IF;
     IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '${SNAPSHOT_RO_ROLE}') THEN
       CREATE ROLE \"${SNAPSHOT_RO_ROLE}\" NOLOGIN;
     END IF;
   END \$\$;"

SNAP_DIR="$(to_docker_path "$(cd "$(dirname "$SNAPSHOT_FILE")" && pwd)")"
SNAP_NAME="$(basename "$SNAPSHOT_FILE")"

echo "[4/7] Importing snapshot into PostgreSQL 18 (psql 18 client inside container)..."
T_IMP0="$(date +%s)"
IMPORT_CMD="psql -q -h sub2api-snapshot-pg -U \"$SNAPSHOT_PG_USER\" -d \"$SNAPSHOT_PG_DB\" >/dev/null 2>/tmp/import.err"
if [[ "$SNAP_NAME" == *.gz ]]; then
  READ_CMD="gunzip -c \"/snap/${SNAP_NAME}\""
else
  READ_CMD="cat \"/snap/${SNAP_NAME}\""
fi

docker run --rm --network sub2api-snapshot_internal \
  -e PGPASSWORD="$SNAPSHOT_PG_PASSWORD" \
  -v "${SNAP_DIR}:/snap:ro" \
  "$SNAPSHOT_PG_IMAGE" sh -c "
    ${READ_CMD} | ${IMPORT_CMD}
    bad=\$(grep -vE 'ERROR:  (table|sequence|index|constraint|function|type|trigger|relation|extension) .* does not exist|ERROR:  schema \"public\" already exists' /tmp/import.err | grep '^ERROR:' | sort -u || true)
    if [ -n \"\$bad\" ]; then
      echo \"\$bad\" | head -n 20 >&2
      exit 1
    fi
  "
T_IMP1="$(date +%s)"
echo "      Import finished in $((T_IMP1 - T_IMP0))s."

echo "[5/7] Running sanitize.sql (before official app ever starts)..."
T_SAN0="$(date +%s)"
SANITIZE_DIR="$(to_docker_path "$SCRIPT_DIR")"
docker run --rm --network sub2api-snapshot_internal \
  -e PGPASSWORD="$SNAPSHOT_PG_PASSWORD" \
  -e TEST_PASSWORD="$SNAPSHOT_ADMIN_PASSWORD" \
  -v "${SANITIZE_DIR}:/work:ro" \
  "$SNAPSHOT_PG_IMAGE" \
  psql -v ON_ERROR_STOP=1 -h sub2api-snapshot-pg -U "$SNAPSHOT_PG_USER" -d "$SNAPSHOT_PG_DB" -f /work/sanitize.sql
T_SAN1="$(date +%s)"
echo "      Sanitization finished in $((T_SAN1 - T_SAN0))s."

echo "[6/7] Verifying zero unsanitized sensitive values remain..."
VERIFY_ERR="$(docker exec -e PGPASSWORD="$SNAPSHOT_PG_PASSWORD" sub2api-snapshot-pg \
  psql -v ON_ERROR_STOP=1 -U "$SNAPSHOT_PG_USER" -d "$SNAPSHOT_PG_DB" -Atc "
SELECT check_name || '=' || cnt FROM (
  SELECT 'users_totp_enabled' AS check_name, count(*) AS cnt FROM public.users WHERE totp_enabled = true OR (totp_secret_encrypted IS NOT NULL AND totp_secret_encrypted <> '')
  UNION ALL SELECT 'users_notify_emails', count(*) FROM public.users WHERE balance_notify_enabled = true OR (balance_notify_extra_emails IS NOT NULL AND balance_notify_extra_emails NOT IN ('', '[]'))
  UNION ALL SELECT 'users_pw_not_bcrypt', count(*) FROM public.users WHERE password_hash NOT LIKE '\$2a\$10\$%'
  UNION ALL SELECT 'accounts_schedulable', count(*) FROM public.accounts WHERE schedulable = true OR auto_pause_on_expired = true
  UNION ALL SELECT 'accounts_unsanitized_creds', count(*) FROM public.accounts a, jsonb_each_text(COALESCE(a.credentials, '{}'::jsonb)) kv
    WHERE kv.key NOT IN ('_token_version', 'token_type', 'api_base_urls', 'base_url', 'account_mode', 'api_protocol', 'expires_at', 'expires_in', 'model_mapping', 'plan_type', 'pool_mode', 'pool_mode_retry_count', 'pool_mode_retry_status_codes', 'scope', 'subscription_expires_at', 'subscription_tier', 'temp_unschedulable_enabled', 'temp_unschedulable_rules')
      AND kv.value IS NOT NULL AND kv.value <> ''
      AND kv.value NOT LIKE 'SAN_%'
  UNION ALL SELECT 'accounts_base_url', count(*) FROM public.accounts WHERE (credentials ? 'base_url') AND (credentials->>'base_url') <> 'http://127.0.0.1:9/sanitized'
  UNION ALL SELECT 'accounts_api_base_urls', count(*) FROM public.accounts WHERE (credentials ? 'api_base_urls') AND (credentials->'api_base_urls') <> '{}'::jsonb
  UNION ALL SELECT 'accounts_extra_email', count(*) FROM public.accounts WHERE (extra ? 'email') AND COALESCE(extra->>'email', '') <> '' AND (extra->>'email') NOT LIKE 'SAN_EMAIL_%'
  UNION ALL SELECT 'accounts_extra_crs_id', count(*) FROM public.accounts WHERE (extra ? 'crs_account_id') AND COALESCE(extra->>'crs_account_id', '') <> '' AND (extra->>'crs_account_id') NOT LIKE 'SAN_CRS_%'
  UNION ALL SELECT 'accounts_extra_flags_on', count(*) FROM public.accounts WHERE (extra->>'auto_reset_credit_enabled') = 'true' OR (extra->>'upstream_billing_probe_enabled') = 'true' OR (extra->>'upstream_billing_rate_sync_enabled') = 'true' OR (extra->>'upstream_billing_group_sync_enabled') = 'true'
  UNION ALL SELECT 'api_keys_unsanitized', count(*) FROM public.api_keys WHERE key NOT LIKE 'sk-san-%'
  UNION ALL SELECT 'deleted_api_key_audits_unsanitized', count(*) FROM public.deleted_api_key_audits WHERE key NOT LIKE 'SAN_DELKEY_%'
  UNION ALL SELECT 'redeem_codes_unsanitized', count(*) FROM public.redeem_codes WHERE code NOT LIKE 'SAN-%'
  UNION ALL SELECT 'promo_codes_unsanitized', count(*) FROM public.promo_codes WHERE code NOT LIKE 'SANP-%'
  UNION ALL SELECT 'proxies_unsanitized', count(*) FROM public.proxies WHERE password IS NOT NULL AND password <> '' AND password NOT LIKE 'SAN_PROXY_PASS_%'
  UNION ALL SELECT 'channel_monitors_unsanitized', count(*) FROM public.channel_monitors WHERE enabled = true OR (api_key_encrypted IS NOT NULL AND api_key_encrypted <> '' AND api_key_encrypted NOT LIKE 'SAN_CM_KEY_%')
  UNION ALL SELECT 'channel_monitor_templates_headers', count(*) FROM public.channel_monitor_request_templates WHERE extra_headers IS NOT NULL AND extra_headers <> '{}'::jsonb
  UNION ALL SELECT 'payment_orders_unsanitized', count(*) FROM public.payment_orders WHERE (pay_url IS NOT NULL AND pay_url <> '' AND pay_url NOT LIKE 'SAN_URL_%') OR (qr_code IS NOT NULL AND qr_code <> '' AND qr_code NOT LIKE 'SAN_QR_%') OR (recharge_code <> '' AND recharge_code NOT LIKE 'SAN_RC_%')
  UNION ALL SELECT 'payment_provider_instances', count(*) FROM public.payment_provider_instances
  UNION ALL SELECT 'security_secrets', count(*) FROM public.security_secrets
  UNION ALL SELECT 'scoped_admin_api_keys', count(*) FROM public.scoped_admin_api_keys
  UNION ALL SELECT 'auth_identities', count(*) FROM public.auth_identities
  UNION ALL SELECT 'auth_identity_channels', count(*) FROM public.auth_identity_channels
  UNION ALL SELECT 'pending_auth_sessions', count(*) FROM public.pending_auth_sessions
  UNION ALL SELECT 'mcp_oauth_codes', count(*) FROM public.mcp_oauth_codes
  UNION ALL SELECT 'mcp_oauth_credentials', count(*) FROM public.mcp_oauth_credentials
  UNION ALL SELECT 'mcp_oauth_grants', count(*) FROM public.mcp_oauth_grants
  UNION ALL SELECT 'passkey_credentials', count(*) FROM public.passkey_credentials
  UNION ALL SELECT 'passkey_user_handles', count(*) FROM public.passkey_user_handles
  UNION ALL SELECT 'audit_logs_body', count(*) FROM public.audit_logs WHERE request_body <> '' AND request_body <> 'SAN_REDACTED'
  UNION ALL SELECT 'ops_alert_rules_on', count(*) FROM public.ops_alert_rules WHERE enabled = true OR notify_email = true
  UNION ALL SELECT 'ops_error_logs_sk', count(*) FROM public.ops_error_logs WHERE (error_body IS NOT NULL AND error_body ~ '(sk-[A-Za-z0-9_.*-]{4,}|Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,})') OR (upstream_error_detail IS NOT NULL AND upstream_error_detail ~ '(sk-[A-Za-z0-9_.*-]{4,}|Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,})')
  UNION ALL SELECT 'settings_enabled_outbound', count(*) FROM public.settings WHERE key IN ('payment_enabled','payment_visible_method_alipay_enabled','payment_visible_method_wxpay_enabled','turnstile_enabled','aliyun_captcha_enabled','tencent_captcha_enabled','linuxdo_connect_enabled','oidc_connect_enabled','github_oauth_enabled','google_oauth_enabled','wechat_connect_enabled','wechat_connect_mobile_enabled','wechat_connect_mp_enabled','wechat_connect_open_enabled','dingtalk_connect_enabled','account_quota_notify_enabled','balance_low_notify_enabled','subscription_expiry_notify_enabled','email_verify_enabled','password_reset_enabled','channel_monitor_enabled','claude_code_version_auto_sync_enabled','openai_codex_version_auto_sync_enabled','passkey_enabled','smtp_use_tls') AND value <> 'false'
  UNION ALL SELECT 'settings_secret_nonempty', count(*) FROM public.settings WHERE (key IN ('smtp_host','smtp_username','smtp_password','smtp_from','smtp_from_name','turnstile_secret_key','admin_api_key') OR key ~* '(secret|password|private_key|access_key|webhook|smtp_pass)') AND key <> 'password_reset_enabled' AND value IS NOT NULL AND value <> '' AND value NOT LIKE 'SAN_%'
  UNION ALL SELECT 'settings_ops_email_enabled', count(*) FROM public.settings WHERE key = 'ops_email_notification_config' AND ((value::jsonb->'alert'->>'enabled') = 'true' OR (value::jsonb->'report'->>'enabled') = 'true')
  UNION ALL SELECT 'settings_websearch_on', count(*) FROM public.settings WHERE key = 'web_search_emulation_config' AND ((value::jsonb->>'enabled') = 'true' OR jsonb_array_length(COALESCE(value::jsonb->'providers','[]'::jsonb)) > 0)
  UNION ALL SELECT 'settings_email_locale_hash', count(*) FROM public.settings WHERE key LIKE 'notification_email_locale:email:%'
) t WHERE cnt > 0;
")"

if [[ -n "$VERIFY_ERR" ]]; then
  echo "ERROR: Sanitization verification failed; refusing to start app:" >&2
  echo "$VERIFY_ERR" >&2
  exit 1
fi
echo "      Verification passed (all sensitive checks = 0)."

echo "      Enabling read-only Gate role (${SNAPSHOT_RO_ROLE}) with SELECT whitelist..."
docker run --rm --network sub2api-snapshot_internal \
  -e PGPASSWORD="$SNAPSHOT_PG_PASSWORD" \
  -e RO_ROLE="$SNAPSHOT_RO_ROLE" \
  -e RO_PASSWORD="$SNAPSHOT_RO_PASSWORD" \
  -v "${SANITIZE_DIR}:/work:ro" \
  "$SNAPSHOT_PG_IMAGE" \
  psql -v ON_ERROR_STOP=1 -h sub2api-snapshot-pg -U "$SNAPSHOT_PG_USER" -d "$SNAPSHOT_PG_DB" -f /work/grants-ro.sql

echo "[7/7] Flushing Redis and starting offline app + ingress proxy..."
docker exec -e REDISCLI_AUTH="$SNAPSHOT_REDIS_PASSWORD" sub2api-snapshot-redis redis-cli FLUSHALL >/dev/null
docker compose -f "$COMPOSE_FILE" up -d --wait app proxy

if [[ "$SNAPSHOT_GENERATE_KEY" == "1" ]]; then
  ADMIN_EMAIL="$(docker exec -e PGPASSWORD="$SNAPSHOT_PG_PASSWORD" sub2api-snapshot-pg \
    psql -U "$SNAPSHOT_PG_USER" -d "$SNAPSHOT_PG_DB" -Atqc \
    "SELECT email FROM public.users WHERE role = 'admin' AND deleted_at IS NULL AND status = 'active' ORDER BY id LIMIT 1;")"
  if [[ -n "$ADMIN_EMAIL" ]]; then
    KEY_OUT="${RAW_RUNTIME_DIR}/admin-api-key.txt"
    json_escape() {
      printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g'
    }
    LOGIN_PAYLOAD="$(printf '{"email":"%s","password":"%s"}' "$(json_escape "$ADMIN_EMAIL")" "$(json_escape "$SNAPSHOT_ADMIN_PASSWORD")")"
    TOKEN="$(curl -sf -X POST http://127.0.0.1:28747/api/v1/auth/login \
      -H 'Content-Type: application/json' \
      -d "$LOGIN_PAYLOAD" | sed -n 's/.*"access_token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
    if [[ -n "$TOKEN" ]]; then
      ADMIN_KEY="$(curl -sf -X POST http://127.0.0.1:28747/api/v1/admin/settings/admin-api-keys \
        -H "Authorization: Bearer ${TOKEN}" \
        -H 'Content-Type: application/json' \
        -d '{"name":"local-snapshot-gate","enabled":true,"policy":{"full_access":true},"confirm_full_access":true}' \
        | sed -n 's/.*[,{][[:space:]]*"key"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
      if [[ -n "$ADMIN_KEY" ]]; then
        printf '%s\n' "$ADMIN_KEY" > "$KEY_OUT"
        chmod 600 "$KEY_OUT" 2>/dev/null || true
        echo "      Generated fresh local scoped Admin API key -> ${KEY_OUT} (value redacted)."
      else
        echo "      WARN: admin-api-keys endpoint did not return key field; check API manually." >&2
      fi
    else
      echo "      WARN: login did not return access_token; skipped Admin API key generation." >&2
    fi
  fi
fi

END_TS="$(date +%s)"
echo "DONE in $((END_TS - START_TS))s. Endpoints: PG=127.0.0.1:28745 Redis=127.0.0.1:28746 HTTP=http://127.0.0.1:28747"
