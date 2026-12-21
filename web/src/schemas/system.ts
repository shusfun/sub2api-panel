import {z} from "zod";
import {page} from "./common";
import {operatorRoleSchema, permissionRuleScopeSchema} from "./auth";

export const builtinPluginSettingSchema = z.object({
  key: z.string(),
  title: z.string(),
  description: z.string().optional(),
  kind: z.enum(["bool", "int", "string"]),
  default: z.unknown(),
  min: z.number().optional(),
  max: z.number().optional(),
  enum: z.array(z.string()).optional(),
}).strict();

export const builtinPluginStateSchema = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  category: z.string(),
  enabled: z.boolean(),
  status: z.enum(["off", "active", "failed"]),
  reason: z.string().optional(),
  settings: z.array(builtinPluginSettingSchema),
  config: z.record(z.string(), z.unknown()),
}).strict();

export const adminPluginsBundleSchema = z.object({
  builtin: z.array(builtinPluginStateSchema),
}).strict();

export const gatewayPluginRequiresSchema = z.object({
  sub2api: z.string(),
  recommended_sub2api_version: z.string().optional(),
  tested_sub2api_versions: z.array(z.string()).optional(),
  plugin_protocol: z.number().int(),
  transport_api: z.number().int(),
  ui_bridge: z.number().int(),
}).strict();

export const gatewayPluginCapSchema = z.object({
  id: z.string(),
  platform: z.string(),
  account_type: z.string(),
}).strict();

export const gatewayPluginManifestSchema = z.object({
  schema_version: z.number().int(),
  id: z.string(),
  name: z.string(),
  version: z.string(),
  description: z.string().optional(),
  author: z.string().optional(),
  requires: gatewayPluginRequiresSchema,
  capabilities: z.array(gatewayPluginCapSchema),
  has_ui: z.boolean(),
}).strict();

export const gatewayPluginBindingSchema = z.object({
  id: z.string(),
  capability: z.string(),
  platform: z.string(),
  account_type: z.string(),
  enabled: z.boolean(),
  rollout_percent: z.number().int().min(0).max(100),
}).strict();

export const gatewayPluginCompatSchema = z.object({
  compatible: z.boolean(),
  tested: z.boolean(),
  status: z.string(),
  message: z.string(),
  current_sub2api_version: z.string(),
  required_sub2api_version: z.string(),
  recommended_sub2api_version: z.string(),
  plugin_protocol: z.number().int(),
  transport_api: z.number().int(),
  ui_bridge: z.number().int(),
}).strict();

export const gatewayPluginSchema = z.object({
  id: z.string().min(1),
  plugin_key: z.string(),
  name: z.string(),
  version: z.string(),
  description: z.string(),
  author: z.string(),
  binary_sha256: z.string().optional(),
  signature_status: z.string(),
  state: z.string(),
  last_error: z.string().optional(),
  installed_at: z.string().optional(),
  enabled_at: z.string().nullable().optional(),
  updated_at: z.string().optional(),
  manifest: gatewayPluginManifestSchema,
  bindings: z.array(gatewayPluginBindingSchema),
  compatibility: gatewayPluginCompatSchema,
  runtime_healthy: z.boolean(),
  runtime_message: z.string().optional(),
}).strict();

export const gatewayPluginListSchema = z.object({
  items: z.array(gatewayPluginSchema),
}).strict();

export const gatewayPluginConfigSchema = z.object({
  config: z.record(z.string(), z.unknown()),
  sensitive_fields: z.array(z.string()),
  configured_fields: z.array(z.string()),
}).strict();

export const gatewayPluginTestSchema = z.object({
  success: z.boolean(),
  message_summary: z.string(),
  latency_ms: z.number().int().nonnegative(),
}).strict();

export const gatewayPluginStatusSchema = z.object({
  healthy: z.boolean(),
  message_summary: z.string(),
}).strict();

export const gatewayPluginUISessionSchema = z.object({
  url: z.string().startsWith("/api/v1/plugin-ui/"),
  bridge_token: z.string(),
  ui_bridge_version: z.number().int(),
  expires_at: z.string(),
}).strict();

export const gatewayPluginAckSchema = z.object({
  ok: z.boolean(),
}).strict();

export const operatorProfileSchema = z.object({
  email: z.string(),
  display_name: z.string(),
  role_code: operatorRoleSchema,
  last_login_at: z.string().optional(),
}).strict();

export const totpStatusSchema = z.object({
  enabled: z.boolean(),
  feature_enabled: z.boolean(),
}).strict();

export const totpMethodSchema = z.object({
  method: z.literal("password"),
}).strict();

export const totpSetupSchema = z.object({
  qr_code_url: z.string().startsWith("otpauth://totp/"),
  setup_token: z.string().min(1),
  countdown: z.number().int().positive(),
}).strict();

export const adminAuditEntrySchema = z.object({
  id: z.number().int().positive(),
  created_at: z.string(),
  actor_email: z.string(),
  actor_role: z.string(),
  action: z.string(),
  site_key: permissionRuleScopeSchema,
  target_type: z.string().optional(),
  target_key: z.string().optional(),
  result: z.enum(["success", "denied", "error"]),
  method: z.string(),
  path: z.string(),
  request_id: z.string(),
  client_ip: z.string(),
  status_code: z.number().int(),
  reason: z.string().optional(),
}).strict();

export const adminAuditPageSchema = page(adminAuditEntrySchema);

export const adminSettingOptionSchema = z.object({
  value: z.string(),
  label: z.string(),
}).strict();

export const adminSettingColumnSchema = z.object({
  key: z.string(),
  kind: z.string(),
  label: z.string(),
  options: z.array(adminSettingOptionSchema).optional(),
}).strict();

export const adminSettingFieldSchema = z.object({
  key: z.string(),
  kind: z.string(),
  label: z.string(),
  hint: z.string().optional(),
  min: z.number().optional(),
  max: z.number().optional(),
  options: z.array(adminSettingOptionSchema).optional(),
  when: z.string().optional(),
  read_only: z.boolean().optional(),
  columns: z.array(adminSettingColumnSchema).optional(),
  value: z.unknown().optional(),
  configured: z.boolean().optional(),
}).strict();

export const adminSettingGroupSchema = z.object({
  title: z.string().optional(),
  hint: z.string().optional(),
  when: z.string().optional(),
  fields: z.array(adminSettingFieldSchema),
}).strict();

export const adminSettingSectionSummarySchema = z.object({
  id: z.string(),
  title: z.string(),
  hint: z.string().optional(),
  step_up: z.boolean(),
}).strict();

export const adminSettingSectionsSchema = z.object({
  items: z.array(adminSettingSectionSummarySchema),
}).strict();

export const adminSettingSectionSchema = z.object({
  id: z.string(),
  title: z.string(),
  hint: z.string().optional(),
  step_up: z.boolean(),
  groups: z.array(adminSettingGroupSchema).optional(),
}).strict();

export const adminConnectionInfoSchema = z.object({
  mode: z.string(),
  origin: z.string(),
  sites_total: z.number().int().nonnegative(),
  gates_online: z.number().int().nonnegative(),
}).strict();

export const adminSystemVersionSchema = z.object({
  panel_version: z.string(),
  panel_commit: z.string(),
  upstream: z.object({
    current_version: z.string(),
    latest_version: z.string(),
    has_update: z.boolean(),
    build_type: z.string(),
  }).strict().optional(),
}).strict();

export const adminMailTemplatesSchema = z.object({
  events: z.array(z.object({value: z.string(), label: z.string(), category: z.string()}).strict()),
  locales: z.array(z.string()),
  templates: z.array(z.object({event: z.string(), locale: z.string(), subject: z.string()}).strict()),
}).strict();

export const adminMailTemplateSchema = z.object({
  subject: z.string(),
  html: z.string(),
  placeholders: z.array(z.string()).nullable().optional(),
}).strict();

export const adminMailPreviewSchema = z.object({
  subject: z.string(),
  html: z.string(),
}).strict();

export const adminLegacyKeyStatusSchema = z.object({
  legacy_exists: z.boolean(),
  legacy_masked: z.string(),
}).strict();

export const adminAccessRuleSchema = z.object({
  permissions: z.array(z.string()).nullish(),
  group_ids: z.array(z.number()).nullish(),
  all_groups: z.boolean().optional(),
  include_ungrouped: z.boolean().optional(),
  account_types: z.array(z.string()).nullish(),
  platforms: z.array(z.string()).nullish(),
}).strict();

export const adminAccessPolicySchema = z.object({
  full_access: z.boolean().optional(),
  rules: z.array(adminAccessRuleSchema).nullish(),
  global_permissions: z.array(z.string()).nullish(),
}).strict();

export const adminAccessKeyItemSchema = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  enabled: z.boolean(),
  expires_at: z.string().nullable(),
  revoked_at: z.string().nullable(),
  allowed_ips: z.array(z.string()).nullish(),
  key_prefix: z.string(),
  policy: adminAccessPolicySchema,
}).strict();

export const adminAccessKeysSchema = z.object({
  items: z.array(adminAccessKeyItemSchema),
  permissions: z.array(z.object({
    id: z.string(),
    label: z.string(),
    category: z.string(),
    scope: z.string(),
  }).strict()).nullish(),
}).strict();

export const adminPanelUpdatePhases = [
  "queued", "download", "maintenance", "backup", "migrate", "switching", "starting",
  "recovering", "succeeded", "failed", "rolled_back", "intervention",
] as const;

export const adminPanelUpdateJobSchema = z.object({
  id: z.string(),
  from: z.string(),
  to: z.string(),
  phase: z.enum(adminPanelUpdatePhases),
  failure: z.enum([...adminPanelUpdatePhases, "interrupted"]).optional(),
  updated_at: z.string(),
}).strict();

export const adminPanelUpdateStatusSchema = z.object({
  configured: z.boolean(),
  job: adminPanelUpdateJobSchema.optional(),
}).strict();

export const adminPanelUpdateReleaseSchema = z.object({
  version: z.string(),
  url: z.string().url().startsWith("https://github.com/shusfun/sub2api-panel/releases/tag/"),
  notes: z.string(),
  availability: z.enum(["ready", "unverified", "unsupported_source", "manual"]),
  migration: z.boolean(),
}).strict();

export const adminPanelUpdateCheckSchema = z.object({
  release: adminPanelUpdateReleaseSchema.optional(),
}).strict();

export const adminBackupRowSchema = z.object({
  id: z.string(),
  status: z.string(),
  file_name: z.string(),
  size_bytes: z.number(),
  started_at: z.string(),
  expires_at: z.string(),
  progress: z.string(),
  restore_status: z.string(),
}).strict();

export const adminBackupStorageSchema = z.object({
  endpoint: z.string(),
  region: z.string(),
  bucket: z.string(),
  access_key_id: z.string(),
  prefix: z.string(),
  force_path_style: z.boolean(),
}).strict();

export const adminBackupScheduleSchema = z.object({
  enabled: z.boolean(),
  cron_expr: z.string(),
  retain_days: z.number(),
  retain_count: z.number(),
  monthly_archive: z.object({
    enabled: z.boolean(),
    days: z.array(z.number()).nullable(),
    include_month_end: z.boolean(),
    retain_count: z.number(),
  }).strict().optional(),
}).strict();

export const adminImageStorageConfigSchema = z.object({
  enabled: z.boolean(),
  reuse_backup_s3: z.boolean(),
  bucket: z.string(),
  prefix: z.string(),
  public_base_url: z.string(),
  presign_expiry_hours: z.number(),
  max_download_bytes: z.number(),
  endpoint: z.string(),
  region: z.string(),
  access_key_id: z.string(),
  force_path_style: z.boolean(),
}).strict();

export const adminImageStorageStateSchema = z.object({
  config: adminImageStorageConfigSchema,
  secret_configured: z.boolean(),
}).strict();

export const adminPaymentOrderSchema = z.object({
  id: z.number(),
  amount_micros: z.number().int().safe(),
  bonus_amount_micros: z.number().int().safe(),
  pay_amount_micros: z.number().int().safe(),
  payment_type: z.string(),
  order_type: z.string(),
  status: z.string(),
  created_at: z.string(),
  expires_at: z.string(),
  paid_at: z.string().optional(),
  user_id: z.number(),
  user_email: z.string(),
  refund_amount_micros: z.number().int().safe(),
}).strict();

export const adminAnnouncementSummarySchema = z.object({
  id: z.number(),
  title: z.string(),
  status: z.enum(["draft", "active", "archived"]),
  notify_mode: z.enum(["silent", "popup"]),
  starts_at: z.string().nullish(),
  ends_at: z.string().nullish(),
}).strict();

export const adminRiskExcludedAccountSchema = z.object({
  id: z.number(),
  name: z.string(),
  platform: z.string(),
  type: z.string(),
}).strict();

export const adminRiskConfigSchema = z.object({
  enabled: z.boolean(),
  engine: z.string(),
  mode: z.string(),
  model: z.string(),
  sample_rate: z.number(),
  all_groups: z.boolean(),
  group_ids: z.array(z.number()),
  excluded_account_ids: z.array(z.number()).default([]),
  excluded_accounts: z.array(adminRiskExcludedAccountSchema).default([]),
  auto_ban_enabled: z.boolean(),
  ban_threshold: z.number(),
  api_key_configured: z.boolean(),
  base_url: z.string(),
  timeout_ms: z.number(),
  record_non_hits: z.boolean(),
  block_status: z.number(),
  block_message: z.string(),
  hit_retention_days: z.number(),
  non_hit_retention_days: z.number(),
  openai: z.object({
    base_url: z.string(),
    model: z.string(),
    api_key_configured: z.boolean(),
    timeout_ms: z.number(),
  }).strict(),
}).strict();

export const adminRiskLogSchema = z.object({
  id: z.number(),
  created_at: z.string(),
  user_id: z.number().nullable(),
  user_email: z.string(),
  request_id: z.string(),
  model: z.string(),
  group_name: z.string(),
  action: z.string(),
  flagged: z.boolean(),
  highest_category: z.string(),
  highest_score: z.number(),
  auto_banned: z.boolean(),
  user_status: z.string(),
}).strict();

export const dmAgentHealthSchema = z.object({
  enabled: z.boolean(),
  status: z.string(),
  reason_code: z.string().optional(),
  version: z.string().optional(),
  uptime_seconds: z.number().int().nonnegative().optional(),
}).strict();

export const dmPostgresViewSchema = z.object({
  host: z.string(),
  port: z.number().int(),
  user: z.string(),
  password_configured: z.boolean(),
  database: z.string(),
  ssl_mode: z.string(),
  container_name: z.string(),
}).strict();

export const dmRedisViewSchema = z.object({
  addr: z.string(),
  username: z.string(),
  password_configured: z.boolean(),
  db: z.number().int(),
  container_name: z.string(),
}).strict();

export const dmS3ViewSchema = z.object({
  enabled: z.boolean(),
  endpoint: z.string(),
  region: z.string(),
  bucket: z.string(),
  access_key_id: z.string(),
  secret_access_key_configured: z.boolean(),
  prefix: z.string(),
  force_path_style: z.boolean(),
  use_ssl: z.boolean(),
}).strict();

export const dmConfigSchema = z.object({
  source_mode: z.string(),
  retention_days: z.number().int(),
  keep_last: z.number().int(),
  active_postgres_profile_id: z.string(),
  active_redis_profile_id: z.string(),
  active_s3_profile_id: z.string(),
  postgres: dmPostgresViewSchema,
  redis: dmRedisViewSchema,
  s3: dmS3ViewSchema,
}).strict();

export const dmSourceConfigViewSchema = z.object({
  host: z.string(),
  port: z.number().int(),
  user: z.string(),
  database: z.string(),
  ssl_mode: z.string(),
  addr: z.string(),
  username: z.string(),
  db: z.number().int(),
  container_name: z.string(),
}).strict();

export const dmSourceProfileSchema = z.object({
  source_type: z.string(),
  profile_id: z.string(),
  name: z.string(),
  is_active: z.boolean(),
  password_configured: z.boolean(),
  config: dmSourceConfigViewSchema,
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
}).strict();

export const dmSourceProfilesListSchema = z.object({
  items: z.array(dmSourceProfileSchema),
}).strict();

export const dmS3ProfileSchema = z.object({
  profile_id: z.string(),
  name: z.string(),
  is_active: z.boolean(),
  secret_access_key_configured: z.boolean(),
  s3: dmS3ViewSchema,
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
}).strict();

export const dmS3ProfilesListSchema = z.object({
  items: z.array(dmS3ProfileSchema),
}).strict();

export const dmDeletedSchema = z.object({
  deleted: z.boolean(),
}).strict();

export const dmTestS3Schema = z.object({
  ok: z.boolean(),
  message: z.string(),
}).strict();

export const dmBackupJobSchema = z.object({
  job_id: z.string(),
  backup_type: z.string(),
  status: z.string(),
  triggered_by: z.string(),
  s3_profile_id: z.string().optional(),
  postgres_profile_id: z.string().optional(),
  redis_profile_id: z.string().optional(),
  started_at: z.string().optional(),
  finished_at: z.string().optional(),
  error_summary: z.string().optional(),
  artifact: z.object({
    file_name: z.string().optional(),
    size_bytes: z.number().int().nonnegative(),
    sha256: z.string().optional(),
  }).strict().optional(),
  s3: z.object({
    bucket: z.string().optional(),
    key: z.string().optional(),
    etag: z.string().optional(),
  }).strict().optional(),
}).strict();

export const dmBackupJobsListSchema = z.object({
  items: z.array(dmBackupJobSchema),
  next_page_token: z.string().optional(),
}).strict();

export const dmCreateJobSchema = z.object({
  job_id: z.string(),
  status: z.string(),
}).strict();

export type OperatorProfile = z.infer<typeof operatorProfileSchema>;
export type AdminAuditEntry = z.infer<typeof adminAuditEntrySchema>;
export type AdminSettingField = z.infer<typeof adminSettingFieldSchema>;
export type AdminConnectionInfo = z.infer<typeof adminConnectionInfoSchema>;
