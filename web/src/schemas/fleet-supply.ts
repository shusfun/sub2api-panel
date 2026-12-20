import {z} from "zod";

export const fleetIdSchema = z.union([z.string().min(1), z.number().int().nonnegative()]);
export type FleetId = z.infer<typeof fleetIdSchema>;

export const fleetHealthSchema = z.enum(["ok", "warn", "bad", "off"]);
export type FleetHealth = z.infer<typeof fleetHealthSchema>;

export const fleetSupplierKindSchema = z.enum(["relay", "official"]);
export type FleetSupplierKind = z.infer<typeof fleetSupplierKindSchema>;

export const fleetSupplierSchema = z.object({
  host: z.string().min(1),
  name: z.string(),
  kind: fleetSupplierKindSchema,
  site_count: z.number().int().nonnegative(),
  balance_micros: z.number().int().nullable(),
  runway_days: z.number().finite().nullable(),
  cost_7d_micros: z.number().int(),
  cost_share_pct: z.number().finite().nullable(),
  daily_cost_7d_micros: z.array(z.number().int()).default([]),
  rate_label: z.string(),
  mismatch: z.boolean(),
  patrol_ok_pct: z.number().finite().nullable(),
  window_5h_pct: z.number().finite().nullable(),
  window_5h_reset_at: z.string().nullable().optional(),
});
export type FleetSupplier = z.infer<typeof fleetSupplierSchema>;

export const fleetSuppliersResponseSchema = z.object({
  items: z.array(fleetSupplierSchema),
});

export const fleetAccountSchema = z.object({
  site_id: fleetIdSchema,
  site_name: z.string(),
  account_id: fleetIdSchema,
  name: z.string(),
  official: z.boolean(),
  platform: z.string(),
  group_name: z.string(),
  status: fleetHealthSchema,
  status_text: z.string(),
  rate_micros: z.number().int().nullable(),
  upstream_rate_micros: z.number().int().nullable(),
  effective_rate_micros: z.number().int().nullable(),
  today_cost_micros: z.number().int().nullable(),
  today_cost_synced_micros: z.number().int().nullable(),
  today_requests: z.number().int().nonnegative().nullable(),
  hourly_requests: z.array(z.number().nonnegative()).default([]),
  balance_micros: z.number().int().nullable(),
  window_5h_pct: z.number().finite().nullable(),
  priority: z.number().int(),
  schedulable: z.boolean(),
});
export type FleetAccount = z.infer<typeof fleetAccountSchema>;

export const fleetAccountsResponseSchema = z.object({
  items: z.array(fleetAccountSchema),
});

export const fleetGroupSchema = z.object({
  site_id: fleetIdSchema,
  site_name: z.string(),
  group_id: fleetIdSchema,
  name: z.string(),
  platform: z.string(),
  rate_micros: z.number().int().nullable(),
  account_count: z.number().int().nonnegative(),
  health: fleetHealthSchema,
  today_revenue_micros: z.number().int().nullable(),
  concurrency: z.number().int().nonnegative().nullable(),
  concurrency_cap: z.number().int().nonnegative().nullable(),
  hourly_concurrency: z.array(z.number().nonnegative()).default([]),
  template_drift: z.boolean(),
});
export type FleetGroup = z.infer<typeof fleetGroupSchema>;

export const fleetGroupsResponseSchema = z.object({
  items: z.array(fleetGroupSchema),
});

export const fleetAccountEventSchema = z.object({
  id: z.string().optional(),
  time: z.string(),
  tone: z.enum(["ok", "warn", "bad", "info"]).default("info"),
  message: z.string(),
  action_tab: z.enum(["overview", "access", "models", "dispatch", "probe", "ledger"]).nullable().optional(),
});
export type FleetAccountEvent = z.infer<typeof fleetAccountEventSchema>;

export const fleetAccountModelItemSchema = z.object({
  request_model: z.string(),
  upstream_model: z.string().nullable(),
  status: z.enum(["ok", "gone", "new"]),
});
export type FleetAccountModelItem = z.infer<typeof fleetAccountModelItemSchema>;

export const fleetAccountGroupBindingSchema = z.object({
  group_id: fleetIdSchema,
  name: z.string(),
  priority: z.number().int(),
});
export type FleetAccountGroupBinding = z.infer<typeof fleetAccountGroupBindingSchema>;

export const fleetAccountProbeRecordSchema = z.object({
  id: z.string().optional(),
  time: z.string(),
  status: z.enum(["ok", "warn", "bad"]),
  status_text: z.string(),
  ttft_ms: z.number().finite().nullable(),
  total_ms: z.number().finite().nullable(),
  exit_label: z.string().nullable(),
});
export type FleetAccountProbeRecord = z.infer<typeof fleetAccountProbeRecordSchema>;

export const fleetAccountPatrolPlanSchema = z.object({
  name: z.string(),
  ok_rate_pct: z.number().finite().nullable(),
  sample_count: z.number().int().nonnegative().nullable(),
});
export type FleetAccountPatrolPlan = z.infer<typeof fleetAccountPatrolPlanSchema>;

export const fleetAccountDetailSchema = z.object({
  site_id: fleetIdSchema,
  site_name: z.string(),
  site_region: z.string().nullable().optional(),
  account_id: fleetIdSchema,
  name: z.string(),
  official: z.boolean(),
  platform: z.string(),
  account_type: z.string().optional().default(""),
  group_name: z.string().optional().default(""),
  status: fleetHealthSchema,
  status_text: z.string(),
  schedulable: z.boolean(),
  priority: z.number().int().optional().default(0),
  overview: z.object({
    today_cost_micros: z.number().int().nullable(),
    today_cost_synced_micros: z.number().int().nullable(),
    today_requests: z.number().int().nonnegative().nullable(),
    rate_micros: z.number().int().nullable(),
    upstream_rate_micros: z.number().int().nullable(),
    effective_rate_micros: z.number().int().nullable(),
    monthly_fee_micros: z.number().int().nullable().optional(),
    monthly_std_micros: z.number().int().nullable().optional(),
    balance_micros: z.number().int().nullable(),
    runway_days: z.number().finite().nullable(),
    window_5h_pct: z.number().finite().nullable(),
    window_7d_pct: z.number().finite().nullable().optional(),
    window_5h_reset_at: z.string().nullable().optional(),
    success_rate_24h_pct: z.number().finite().nullable(),
    ttft_p95_ms: z.number().finite().nullable(),
    hourly_requests: z.array(z.number().nonnegative()).default([]),
    recent_events: z.array(fleetAccountEventSchema).default([]),
  }),
  access: z.object({
    base_url: z.string().nullable(),
    api_key_mask: z.string().nullable(),
    oauth_status: z.string().nullable(),
    oauth_expires_at: z.string().nullable(),
    proxy_name: z.string().nullable(),
    proxy_options: z.array(z.string()).default([]),
    tls_fingerprint: z.string().nullable(),
    tls_options: z.array(z.string()).default([]),
    note: z.string().default(""),
  }),
  models: z.object({
    last_compared_at: z.string().nullable(),
    items: z.array(fleetAccountModelItemSchema).default([]),
  }),
  dispatch: z.object({
    rate_micros: z.number().int().nullable(),
    upstream_rate_micros: z.number().int().nullable(),
    effective_rate_micros: z.number().int().nullable(),
    rate_sync_enabled: z.boolean(),
    rate_sync_supported: z.boolean().optional(),
    groups: z.array(fleetAccountGroupBindingSchema).default([]),
    available_groups: z.array(z.object({group_id: fleetIdSchema, name: z.string()})).default([]),
    concurrency_limit: z.number().int().nonnegative().nullable(),
    rpm_limit: z.number().int().nonnegative().nullable(),
    cooldown_429_sec: z.number().int().nonnegative().nullable(),
    error_passthrough_rule: z.string().nullable(),
    error_passthrough_options: z.array(z.string()).default([]),
    window_5h_quota_micros: z.number().int().nonnegative().nullable().optional(),
  }),
  probe: z.object({
    model: z.string().nullable(),
    model_options: z.array(z.string()).default([]),
    interval: z.string().nullable(),
    interval_options: z.array(z.string()).default([]),
    recent: z.array(fleetAccountProbeRecordSchema).default([]),
    patrol_plans: z.array(fleetAccountPatrolPlanSchema).default([]),
  }),
  ledger: z.object({
    enabled: z.boolean(),
    balance_micros: z.number().int().nullable(),
    runway_days: z.number().finite().nullable(),
    sample_interval_minutes: z.number().int().positive().nullable().optional(),
    today_actual_micros: z.number().int().nullable(),
    today_estimated_micros: z.number().int().nullable(),
    reconciled: z.boolean().nullable(),
    reconcile_note: z.string().nullable().optional(),
  }),
});
export type FleetAccountDetail = z.infer<typeof fleetAccountDetailSchema>;

export const fleetCommandDispatchSchema = z.object({
  command_id: z.string().min(1),
});

export const fleetCommandStatusSchema = z.object({
  id: z.string().min(1),
  site_id: fleetIdSchema,
  kind: z.string(),
  status: z.enum(["pending", "leased", "running", "succeeded", "failed", "expired", "cancelled"]),
  result: z.unknown().nullable().optional(),
  error: z.string().nullable().optional(),
  updated_at: z.string(),
});
export type FleetCommandStatus = z.infer<typeof fleetCommandStatusSchema>;

export const fleetJobPlanChangeSchema = z.object({
  field: z.string(),
  from: z.string(),
  to: z.string(),
});

export const fleetJobPlanItemSchema = z.object({
  site_id: fleetIdSchema,
  site_name: z.string(),
  changes: z.array(fleetJobPlanChangeSchema).default([]),
  skip_reason: z.string().nullable().optional(),
});

export const fleetJobPlanResponseSchema = z.object({
  plan_id: z.string().min(1),
  items: z.array(fleetJobPlanItemSchema),
});
export type FleetJobPlanResponse = z.infer<typeof fleetJobPlanResponseSchema>;

export const fleetJobExecuteResponseSchema = z.object({
  job_id: z.string().min(1),
});
