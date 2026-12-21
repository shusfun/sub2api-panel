import {z} from "zod";
import {id, named} from "./common";
import {ledgerCardSummary} from "./ledger";

export const accountBalanceItem = z.object({currency: z.string(), balance_micros: z.number().int().safe()});
export const accountBalance = z.object({
  kind: z.enum(["account", "key_quota", "subscription"]).optional(),
  stale: z.boolean().optional(),
  currency: z.string(),
  balance_micros: z.number().int().safe(),
  available: z.boolean().optional(),
  balances: z.array(accountBalanceItem).optional(),
  fetched_at: z.number().optional(),
  billing: z.object({effective_multiplier: z.number(), observed_at: z.string(), stale: z.boolean().optional()}).optional(),
});

export const accountExtraSchema = z.object({
  window_cost_limit_micros: z.number().int().safe().nullable().optional(),
  window_cost_sticky_reserve_micros: z.number().int().safe().nullable().optional(),
  daily_quota_micros: z.number().int().safe().nullable().optional(),
  total_quota_micros: z.number().int().safe().nullable().optional(),
  max_sessions: z.number().nullable().optional(),
  rpm_limit: z.number().nullable().optional(),
  codex_cli_only: z.boolean().optional().default(false),
  tls_fingerprint: z.boolean().optional().default(false),
  tls_fingerprint_profile_id: z.number().nullable().optional(),
  intercept_warmup: z.boolean().optional().default(false),
  model_allowlist: z.array(z.string()).optional().default([]),
  upstream_billing_group_sync_enabled: z.boolean().optional(),
});

export const upstreamGroupPreviewSchema = z.object({
  group_name: z.string().optional(),
  group_description: z.string().optional(),
}).strict();

export const account = named.extend({
  proxy_fallback_origin_id: id.nullish(),
  base_url: z.string().optional(),
  model_mapping: z.record(z.string()).optional(),
  custom_headers: z.record(z.string(), z.boolean()).optional(),
  organization: z.string().optional(),
  project: z.string().optional(),
  region: z.string().optional(),
  access_key_id: z.string().optional(),
  project_id: z.string().optional(),
  location: z.string().optional(),
  notes: z.string().optional().default(""),
  platform: z.string(),
  type: z.string().optional().default("apikey"),
  credentials_status: z.record(z.string(), z.boolean()).optional().default({}),
  proxy_id: id.nullable().optional().default(null),
  proxy_name: z.string().optional().default(""),
  group_ids: z.array(id).optional().default([]),
  groups: z.array(named).optional().default([]),
  concurrency: z.number().optional().default(0),
  current_concurrency: z.number().optional().default(0),
  activity_known: z.boolean().optional(),
  priority: z.number().optional().default(0),
  rate_multiplier: z.number().optional().default(1),
  status: z.string(),
  schedulable: z.boolean(),
  five_hours_used: z.number().nullable(),
  five_hours_reset_at: z.string().nullable().optional(),
  week_used: z.number().nullable(),
  week_reset_at: z.string().nullable().optional(),
  rate_limited_at: z.string().nullable().optional(),
  rate_limit_reset_at: z.string().nullable().optional(),
  overload_until: z.string().nullable().optional(),
  temp_unschedulable_until: z.string().nullable().optional(),
  last_error_code: z.string().optional(),
  last_error_kind: z.string().optional(),
  last_used_at: z.string().nullable().optional(),
  expires_at: z.number().nullable().optional(),
  auto_pause_on_expired: z.boolean().optional().default(false),
  extra: accountExtraSchema.optional(),
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
  today_requests: z.number().optional(),
  today_tokens: z.number().optional(),
  today_cost_micros: z.number().int().safe().optional(),
  today_errors: z.number().optional(),
  balance: accountBalance.optional(),
  // 仅接官方只读库时出现：近 5 分钟单账号 RPM 与平均延迟。
  rpm_5m: z.number().optional(),
  avg_latency_ms: z.number().optional(),
  ledger: ledgerCardSummary.optional(),
  console_url: z.string().optional(),
});

const quotaWindow = z.object({percent_used: z.number().nullable(), resets_at: z.string().nullable()}).nullable();
export const accountQuota = z.object({
  five_hours: quotaWindow,
  week: quotaWindow,
  sonnet_week: quotaWindow.optional(),
  gemini_daily: quotaWindow.optional(),
  gemini_pro_daily: quotaWindow.optional(),
  gemini_flash_daily: quotaWindow.optional(),
  thirty_day: quotaWindow.optional(),
  subscription_tier: z.string().optional(),
  needs_reauth: z.boolean().optional(),
  is_banned: z.boolean().optional(),
  needs_verify: z.boolean().optional(),
});

export const accountQuotaBatch = z.object({
  quotas: z.record(z.string(), accountQuota),
  unavailable: z.array(id),
});

export const accountStatsSummary = z.object({
  summary: z.object({total_requests: z.number(), total_tokens: z.number(), total_cost_micros: z.number().int().safe()}),
});

export const accountModelDriftSchema = z.object({
  upstream_count: z.number(),
  mapped_count: z.number(),
  matched_count: z.number(),
  missing_upstream: z.array(z.string()),
  new_upstream: z.array(z.string()),
  checked_at: z.string(),
});
export type AccountModelDrift = z.infer<typeof accountModelDriftSchema>;

export const groupLiveCapabilitySchema = z.object({
  supported: z.boolean(),
  reason: z.string().optional(),
}).strict();

export const channelPricingIntervalSchema = z.object({
  id: z.number().optional(),
  min_tokens: z.number(),
  max_tokens: z.number().nullable().optional(),
  tier_label: z.string().optional(),
  input_price: z.number().nullable().optional(),
  output_price: z.number().nullable().optional(),
  cache_write_price: z.number().nullable().optional(),
  cache_read_price: z.number().nullable().optional(),
  input_multiplier: z.number().nullable().optional(),
  output_multiplier: z.number().nullable().optional(),
  cache_write_multiplier: z.number().nullable().optional(),
  cache_read_multiplier: z.number().nullable().optional(),
  per_request_price: z.number().nullable().optional(),
  sort_order: z.number().optional().default(0),
});

export const channelTimePricingSchema = z.object({
  timezone: z.string(),
  weekdays_only: z.boolean().optional(),
  periods: z.array(z.object({
    start_time: z.string(),
    end_time: z.string(),
    multiplier: z.number(),
  })),
});

export const channelModelPricingSchema = z.object({
  id: z.number().optional(),
  platform: z.string(),
  models: z.array(z.string()),
  billing_mode: z.string(),
  input_price: z.number().nullable().optional(),
  output_price: z.number().nullable().optional(),
  cache_write_price: z.number().nullable().optional(),
  cache_read_price: z.number().nullable().optional(),
  image_input_price: z.number().nullable().optional(),
  image_output_price: z.number().nullable().optional(),
  per_request_price: z.number().nullable().optional(),
  intervals: z.array(channelPricingIntervalSchema).optional(),
  time_pricing: channelTimePricingSchema.nullable().optional(),
});

export const adminGroupRow = z.object({
  id,
  name: z.string(),
  description: z.string(),
  platform: z.string(),
  rate_multiplier: z.number(),
  rpm_limit: z.number(),
  is_exclusive: z.boolean(),
  status: z.string(),
  subscription_type: z.string(),
  daily_limit_micros: z.number().int().safe().nullable(),
  weekly_limit_micros: z.number().int().safe().nullable(),
  monthly_limit_micros: z.number().int().safe().nullable(),
  long_context_pricing_enabled: z.boolean(),
  peak_rate_enabled: z.boolean(),
  peak_start: z.string(),
  peak_end: z.string(),
  peak_rate_multiplier: z.number(),
  fallback_group_id: id.nullable(),
  fallback_group_id_on_invalid_request: id.nullable(),
  claude_code_only: z.boolean(),
  require_oauth_only: z.boolean(),
  allow_messages_dispatch: z.boolean(),
  allow_batch_image_generation: z.boolean().optional().default(false),
  default_mapped_model: z.string(),
  max_reasoning_effort: z.string(),
  model_allowlist: z.object({enabled: z.boolean(), models: z.array(z.string())}),
  model_pricing: z.array(channelModelPricingSchema),
  account_count: z.number(),
  active_account_count: z.number(),
  rate_limited_account_count: z.number(),
  error_account_count: z.number(),
  concurrency_used: z.number(),
  concurrency_max: z.number(),
  rpm_used: z.number(),
  rpm_max: z.number(),
  health: z.string(),
  health_score: z.number().nullable(),
  today_cost_micros: z.number().int().safe(),
  total_cost_micros: z.number().int().safe(),
  sort_order: z.number(),
  created_at: z.string(),
  updated_at: z.string(),
}).strict();

export const compositeRouteSchema = z.object({
  id,
  group_id: id,
  public_model: z.string(),
  match_type: z.string(),
  target_platform: z.string(),
  upstream_model: z.string(),
  endpoint: z.string(),
  priority: z.number(),
  enabled: z.boolean(),
  notes: z.string(),
});

export const channelRowSchema = z.object({
  id,
  name: z.string(),
  description: z.string(),
  status: z.string(),
  billing_model_source: z.string(),
  restrict_models: z.boolean(),
  group_ids: z.array(id),
  model_pricing: z.array(channelModelPricingSchema),
  model_mapping: z.record(z.string(), z.record(z.string(), z.string())),
  apply_pricing_to_account_stats: z.boolean(),
  created_at: z.string(),
  updated_at: z.string(),
});

export const accountBatchCreateItemSchema = z.object({
  name: z.string(),
  id: id.optional(),
  success: z.boolean(),
  error: z.string().optional(),
}).strict();

export const accountBatchCreateResultSchema = z.object({
  success: z.number(),
  failed: z.number(),
  results: z.array(accountBatchCreateItemSchema),
}).strict();

export const proxyExportRowSchema = z.object({
  name: z.string(),
  protocol: z.enum(["http", "https", "socks5", "socks5h"]),
  host: z.string(),
  port: z.number().int().min(1).max(65535),
  has_auth: z.boolean(),
  status: z.string(),
  expires_at: z.number().nullish(),
  fallback_mode: z.string().optional(),
  backup_proxy_name: z.string().optional(),
  expiry_warn_days: z.number().optional(),
}).strict();

export const proxyExportBundleSchema = z.object({
  type: z.literal("sub2api-data"),
  version: z.literal(1),
  exported_at: z.string(),
  proxies: z.array(proxyExportRowSchema),
}).strict();

export const proxyImportErrorSchema = z.object({
  kind: z.string().optional(),
  name: z.string().optional(),
  message: z.string(),
}).strict();

export const proxyImportResultSchema = z.object({
  proxy_created: z.number(),
  proxy_reused: z.number(),
  proxy_failed: z.number(),
  errors: z.array(proxyImportErrorSchema).optional(),
}).strict();

export const proxyRow = z.object({
  id,
  name: z.string(),
  protocol: z.enum(["http", "https", "socks5", "socks5h"]),
  host: z.string(),
  port: z.number(),
  has_auth: z.boolean(),
  status: z.string(),
  account_count: z.number(),
  latency_ms: z.number().nullable(),
  latency_status: z.string(),
  latency_checked_at: z.string().nullable().optional(),
  ip_address: z.string(),
  country: z.string(),
  country_code: z.string(),
  region: z.string(),
  city: z.string(),
  quality_status: z.string(),
  quality_score: z.number().nullable(),
  quality_grade: z.string(),
  quality_summary: z.string(),
  quality_checked: z.number(),
  expires_at: z.string().nullable(),
  fallback_mode: z.string(),
  backup_proxy_id: id.nullable(),
  expiry_warn_days: z.number(),
  created_at: z.string(),
  updated_at: z.string(),
});

export const proxyTest = z.object({
  success: z.boolean(),
  message: z.string(),
  latency_ms: z.number().optional(),
  ip_address: z.string().optional(),
  city: z.string().optional(),
  region: z.string().optional(),
  country: z.string().optional(),
  country_code: z.string().optional(),
});

export const proxyQuality = z.object({
  proxy_id: id,
  score: z.number(),
  grade: z.string(),
  summary: z.string(),
  exit_ip: z.string().optional(),
  country: z.string().optional(),
  country_code: z.string().optional(),
  passed_count: z.number(),
  warn_count: z.number(),
  failed_count: z.number(),
  message: z.string().optional(),
});

export const probeCandidateSchema = z.object({
  model: z.string(),
  display_name: z.string(),
  family: z.string(),
  score: z.number(),
  probability: z.number().nullable().optional(),
});

export const probeReportSchema = z.object({
  verdict: z.enum(["ok", "degraded", "failed"]),
  engine: z.string(),
  model: z.string(),
  effort: z.string().optional(),
  duration_ms: z.number(),
  ttft_ms: z.number(),
  input_tokens: z.number().optional().default(0),
  output_tokens: z.number().optional().default(0),
  reasoning_tokens: z.number().optional().default(0),
  cached_tokens: z.number().optional().default(0),
  estimated_micros: z.number().optional().default(0),
  confidence: z.number().nullable().optional(),
  predicted_model: z.string().optional(),
  summary: z.string(),
  reply: z.string().optional(),
  candidates: z.array(probeCandidateSchema).optional(),
  inspector_score: z.number().nullable().optional(),
  inspector_grade: z.string().optional(),
});

export type ProbeReport = z.infer<typeof probeReportSchema>;

export const ephemeralPassSchema = z.object({
  base_url: z.string(),
  api_key: z.string(),
  expires_at: z.number(),
  quota_usd: z.string(),
  ikale_url: z.string(),
  inspector_url: z.string(),
});

export const passthroughRuleSchema = z.object({
  id: z.number(),
  name: z.string(),
  enabled: z.boolean(),
  priority: z.number(),
  error_codes: z.array(z.number()),
  keywords: z.array(z.string()),
  match_mode: z.string(),
  platforms: z.array(z.string()),
  passthrough_code: z.boolean(),
  response_code: z.number().nullable(),
  passthrough_body: z.boolean(),
  custom_message: z.string().nullable(),
  skip_monitoring: z.boolean(),
  description: z.string().nullable(),
  updated_at: z.string(),
});

export const tlsProfileSchema = z.object({
  id: z.number(),
  name: z.string(),
  description: z.string().nullable(),
  enable_grease: z.boolean(),
  cipher_suites: z.array(z.number()),
  curves: z.array(z.number()),
  point_formats: z.array(z.number()),
  signature_algorithms: z.array(z.number()),
  alpn_protocols: z.array(z.string()),
  supported_versions: z.array(z.number()),
  key_share_groups: z.array(z.number()),
  psk_modes: z.array(z.number()),
  extensions: z.array(z.number()),
  updated_at: z.string(),
});
