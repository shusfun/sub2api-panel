-- Sanitize a restored Sub2API 0.2.30 snapshot BEFORE the official app starts.
-- Expects env var TEST_PASSWORD (passed to psql via container env, never on CLI).
-- All mutations run inside a single transaction; any error rolls back cleanly.

\set ON_ERROR_STOP on
\getenv test_password TEST_PASSWORD

SELECT CASE
    WHEN :'test_password' = '' THEN 1 / 0
    ELSE 1
END AS require_test_password \g /dev/null

BEGIN;

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Truncate tables holding third-party tokens, OAuth sessions, passkeys,
--    payment provider credentials, runtime secrets, scoped admin API keys,
--    and transient outbox/idempotency caches (child tables listed before parents).
TRUNCATE TABLE
    public.identity_adoption_decisions,
    public.auth_identity_channels,
    public.auth_identities,
    public.pending_auth_sessions,
    public.mcp_oauth_codes,
    public.mcp_oauth_credentials,
    public.mcp_oauth_grants,
    public.passkey_credentials,
    public.passkey_user_handles,
    public.payment_provider_instances,
    public.security_secrets,
    public.scoped_admin_api_keys,
    public.auth_cache_invalidation_outbox,
    public.idempotency_records;

-- 2. Users: unify password_hash to local test password (bcrypt cost 10, matching
--    Wei-Shaw/sub2api golang.org/x/crypto/bcrypt DefaultCost), clear & disable TOTP,
--    and disable balance alert notifications. Emails are retained (offline + SMTP off).
WITH pw AS (
    SELECT crypt(:'test_password', gen_salt('bf', 10)) AS hash
)
UPDATE public.users u
SET
    password_hash = pw.hash,
    totp_secret_encrypted = NULL,
    totp_enabled = false,
    totp_enabled_at = NULL,
    balance_notify_enabled = false,
    balance_notify_extra_emails = '[]'
FROM pw;

-- 3. Accounts: replace all upstream credentials/tokens/cookies/sessions/emails/URLs
--    with obvious SAN_ fakes and disable scheduling & auto-probe/sync flags.
WITH sanitized AS (
    SELECT
        a.id,
        COALESCE(
            (
                SELECT jsonb_object_agg(
                    kv.key,
                    CASE
                        WHEN kv.key IN ('_token_version', 'token_type') THEN kv.value
                        WHEN kv.key = 'api_base_urls' THEN '{}'::jsonb
                        WHEN kv.key = 'base_url' THEN to_jsonb('http://127.0.0.1:9/sanitized'::text)
                        WHEN kv.key = 'email' THEN to_jsonb('SAN_EMAIL_' || a.id::text || '@example.invalid')
                        WHEN kv.key ~* '(access_token|refresh_token|id_token|api_key|client_id|chatgpt_account_id|chatgpt_user_id|organization_id|team_id|sub|secret|password|cookie|session|credential|private_key|service_account|access_key|auth_token|bearer|oauth_token|proxy_pass|token)'
                            THEN to_jsonb('SAN_CRED_' || a.id::text || '_' || kv.key)
                        ELSE kv.value
                    END
                )
                FROM jsonb_each(COALESCE(a.credentials, '{}'::jsonb)) AS kv(key, value)
            ),
            '{}'::jsonb
        ) AS new_credentials,
        COALESCE(
            (
                SELECT jsonb_object_agg(
                    kv.key,
                    CASE
                        WHEN kv.key = 'email' THEN to_jsonb('SAN_EMAIL_' || a.id::text || '@example.invalid')
                        WHEN kv.key = 'crs_account_id' THEN to_jsonb('SAN_CRS_' || a.id::text)
                        WHEN kv.key IN (
                            'auto_reset_credit_enabled',
                            'upstream_billing_probe_enabled',
                            'upstream_billing_rate_sync_enabled',
                            'upstream_billing_group_sync_enabled'
                        ) THEN 'false'::jsonb
                        WHEN kv.key = 'upstream_billing_probe' AND jsonb_typeof(kv.value) = 'object'
                            THEN jsonb_build_object('enabled', false)
                        ELSE kv.value
                    END
                )
                FROM jsonb_each(COALESCE(a.extra, '{}'::jsonb)) AS kv(key, value)
            ),
            '{}'::jsonb
        ) AS new_extra
    FROM public.accounts a
)
UPDATE public.accounts a
SET
    credentials = s.new_credentials,
    extra = s.new_extra,
    schedulable = false,
    auto_pause_on_expired = false
FROM sanitized s
WHERE a.id = s.id;

-- 4. Proxies: replace credentials and disable.
UPDATE public.proxies
SET
    username = CASE WHEN username IS NOT NULL AND username <> '' THEN 'SAN_PROXY_USER_' || id::text ELSE username END,
    password = CASE WHEN password IS NOT NULL AND password <> '' THEN 'SAN_PROXY_PASS_' || id::text ELSE password END,
    status = 'disabled';

-- 5. API keys & deleted API key audits: replace with unique random fake values.
UPDATE public.api_keys
SET key = 'sk-san-' || id::text || '-' || substr(md5(random()::text || clock_timestamp()::text || id::text), 1, 24);

UPDATE public.deleted_api_key_audits
SET key = 'SAN_DELKEY_' || id::text || '_' || substr(md5(random()::text || clock_timestamp()::text || id::text), 1, 16);

-- 6. Redeem codes & promo codes: replace code values while retaining status/value/timestamps.
UPDATE public.redeem_codes
SET code = 'SAN-' || lpad(id::text, 6, '0') || '-' || upper(substr(md5(random()::text || clock_timestamp()::text || id::text), 1, 12));

UPDATE public.promo_codes
SET code = 'SANP-' || lpad(id::text, 6, '0') || '-' || upper(substr(md5(random()::text || clock_timestamp()::text || id::text), 1, 12));

-- 7. Channel monitors, templates, plugins, Gemini cached contents, scheduled tests, alert rules.
UPDATE public.channel_monitors
SET
    api_key_encrypted = 'SAN_CM_KEY_' || id::text,
    extra_headers = '{}'::jsonb,
    enabled = false;

UPDATE public.channel_monitor_request_templates
SET extra_headers = '{}'::jsonb
WHERE extra_headers IS NOT NULL AND extra_headers <> '{}'::jsonb;

UPDATE public.sub2api_plugin_installations
SET
    config_encrypted = CASE WHEN config_encrypted <> '' THEN 'SAN_PLUGIN_CFG_' || id::text ELSE '' END,
    state = 'disabled';

UPDATE public.gemini_cached_contents
SET mutation_token = CASE WHEN mutation_token IS NOT NULL AND mutation_token <> '' THEN 'SAN_MUT_' || id::text ELSE mutation_token END;

UPDATE public.scheduled_test_plans
SET enabled = false;

UPDATE public.ops_alert_rules
SET
    enabled = false,
    notify_email = false;

-- 8. Payment orders: replace external URLs/QR payloads/provider snapshots.
UPDATE public.payment_orders
SET
    pay_url = CASE WHEN pay_url IS NOT NULL AND pay_url <> '' THEN 'SAN_URL_' || id::text ELSE pay_url END,
    qr_code = CASE WHEN qr_code IS NOT NULL AND qr_code <> '' THEN 'SAN_QR_' || id::text ELSE qr_code END,
    qr_code_img = CASE WHEN qr_code_img IS NOT NULL AND qr_code_img <> '' THEN 'SAN_QRIMG_' || id::text ELSE qr_code_img END,
    recharge_code = CASE WHEN recharge_code <> '' THEN 'SAN_RC_' || id::text ELSE '' END,
    provider_snapshot = CASE WHEN provider_snapshot IS NOT NULL THEN '{"sanitized":true}'::jsonb ELSE NULL END;

-- 9. Audit logs & error logs: redact request bodies and any embedded key/bearer tokens.
UPDATE public.audit_logs
SET request_body = 'SAN_REDACTED'
WHERE request_body <> '';

UPDATE public.ops_error_logs
SET
    error_body = CASE
        WHEN error_body IS NOT NULL AND error_body ~ '(sk-[A-Za-z0-9_.*-]{4,}|Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,})'
            THEN regexp_replace(
                regexp_replace(error_body, 'sk-[A-Za-z0-9_.*-]{4,}', 'SAN_REDACTED_KEY', 'g'),
                'Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,}', 'Bearer SAN_REDACTED_TOKEN', 'g'
            )
        ELSE error_body
    END,
    upstream_error_detail = CASE
        WHEN upstream_error_detail IS NOT NULL AND upstream_error_detail ~ '(sk-[A-Za-z0-9_.*-]{4,}|Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,})'
            THEN regexp_replace(
                regexp_replace(upstream_error_detail, 'sk-[A-Za-z0-9_.*-]{4,}', 'SAN_REDACTED_KEY', 'g'),
                'Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,}', 'Bearer SAN_REDACTED_TOKEN', 'g'
            )
        ELSE upstream_error_detail
    END
WHERE
    (error_body IS NOT NULL AND error_body ~ '(sk-[A-Za-z0-9_.*-]{4,}|Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,})')
    OR (upstream_error_detail IS NOT NULL AND upstream_error_detail ~ '(sk-[A-Za-z0-9_.*-]{4,}|Bearer (?!SAN_REDACTED_TOKEN)[A-Za-z0-9._*-]{4,})');

-- 10. Settings: disable outbound integrations, clear secrets, delete hashed email locale
--     entries and old admin_api_key (a fresh local key is generated via official API after startup).
DELETE FROM public.settings
WHERE key LIKE 'notification_email_locale:email:%'
   OR key = 'admin_api_key';

-- Force sensitive feature toggles to false.
UPDATE public.settings
SET value = 'false', updated_at = now()
WHERE key IN (
    'payment_enabled',
    'payment_visible_method_alipay_enabled',
    'payment_visible_method_wxpay_enabled',
    'turnstile_enabled',
    'aliyun_captcha_enabled',
    'tencent_captcha_enabled',
    'linuxdo_connect_enabled',
    'oidc_connect_enabled',
    'github_oauth_enabled',
    'google_oauth_enabled',
    'wechat_connect_enabled',
    'wechat_connect_mobile_enabled',
    'wechat_connect_mp_enabled',
    'wechat_connect_open_enabled',
    'dingtalk_connect_enabled',
    'account_quota_notify_enabled',
    'balance_low_notify_enabled',
    'subscription_expiry_notify_enabled',
    'email_verify_enabled',
    'password_reset_enabled',
    'channel_monitor_enabled',
    'claude_code_version_auto_sync_enabled',
    'openai_codex_version_auto_sync_enabled',
    'passkey_enabled',
    'smtp_use_tls'
);

-- Clear SMTP, payment, captcha, OAuth/SSO, and notification secrets/targets.
UPDATE public.settings
SET value = '0', updated_at = now()
WHERE key = 'smtp_port';

UPDATE public.settings
SET value = '[]', updated_at = now()
WHERE key IN ('ENABLED_PAYMENT_TYPES', 'account_quota_notify_emails');

UPDATE public.settings
SET value = '', updated_at = now()
WHERE key IN (
    'smtp_host',
    'smtp_username',
    'smtp_password',
    'smtp_from',
    'smtp_from_name',
    'PAYMENT_HELP_IMAGE_URL',
    'PAYMENT_HELP_TEXT',
    'ALIPAY_MOBILE_PRECREATE_DEEP_LINK',
    'turnstile_site_key',
    'turnstile_secret_key',
    'aliyun_captcha_access_key_id',
    'aliyun_captcha_access_key_secret',
    'aliyun_captcha_scene_id',
    'aliyun_captcha_prefix',
    'tencent_captcha_app_id',
    'tencent_captcha_app_secret_key',
    'tencent_captcha_cloud_secret_id',
    'tencent_captcha_cloud_secret_key',
    'linuxdo_connect_client_id',
    'linuxdo_connect_client_secret',
    'linuxdo_connect_redirect_url',
    'oidc_connect_client_id',
    'oidc_connect_client_secret',
    'oidc_connect_authorize_url',
    'oidc_connect_discovery_url',
    'oidc_connect_issuer_url',
    'oidc_connect_jwks_url',
    'oidc_connect_redirect_url',
    'oidc_connect_token_url',
    'oidc_connect_userinfo_url',
    'github_oauth_client_id',
    'github_oauth_client_secret',
    'github_oauth_redirect_url',
    'github_oauth_frontend_redirect_url',
    'google_oauth_client_id',
    'google_oauth_client_secret',
    'google_oauth_redirect_url',
    'google_oauth_frontend_redirect_url',
    'wechat_connect_app_id',
    'wechat_connect_app_secret',
    'wechat_connect_mobile_app_id',
    'wechat_connect_mobile_app_secret',
    'wechat_connect_mp_app_id',
    'wechat_connect_mp_app_secret',
    'wechat_connect_open_app_id',
    'wechat_connect_open_app_secret',
    'wechat_connect_redirect_url',
    'wechat_connect_frontend_redirect_url',
    'dingtalk_connect_client_id',
    'dingtalk_connect_client_secret',
    'dingtalk_connect_internal_corp_id',
    'dingtalk_connect_redirect_url'
)
OR (
    key ~* '(secret|password|private_key|access_key|webhook|smtp_pass)'
    AND key <> 'password_reset_enabled'
);

-- Disable ops email alerts/reports, web search providers, and upstream billing probes.
UPDATE public.settings
SET
    value = jsonb_set(
        jsonb_set(
            jsonb_set(
                jsonb_set(
                    jsonb_set(
                        jsonb_set(
                            jsonb_set(
                                jsonb_set(
                                    COALESCE(NULLIF(value, '')::jsonb, '{"alert":{},"report":{}}'::jsonb),
                                    '{alert,enabled}', 'false'::jsonb, true
                                ),
                                '{alert,recipients}', '[]'::jsonb, true
                            ),
                            '{report,enabled}', 'false'::jsonb, true
                        ),
                        '{report,recipients}', '[]'::jsonb, true
                    ),
                    '{report,error_digest_enabled}', 'false'::jsonb, true
                ),
                '{report,daily_summary_enabled}', 'false'::jsonb, true
            ),
            '{report,account_health_enabled}', 'false'::jsonb, true
        ),
        '{report,weekly_summary_enabled}', 'false'::jsonb, true
    )::text,
    updated_at = now()
WHERE key = 'ops_email_notification_config';

UPDATE public.settings
SET value = '{"enabled":false,"providers":[]}', updated_at = now()
WHERE key = 'web_search_emulation_config';

UPDATE public.settings
SET value = '{"enabled":false,"interval_minutes":0}', updated_at = now()
WHERE key = 'upstream_billing_probe_settings';

-- Ensure local loopback URLs in settings.
INSERT INTO public.settings (key, value, updated_at)
VALUES
    ('frontend_url', 'http://127.0.0.1:28747', now()),
    ('api_base_url', 'http://127.0.0.1:28747', now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

COMMIT;
