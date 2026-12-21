import {z} from "zod";
import {fleetObjectIdSchema, fleetSegmentIdSchema, siteKeySchema} from "./fleet-id";

export {fleetCommandStatusSchema, type FleetCommandStatus} from "./fleet-sites";
export {
  fleetJobChangeSchema as fleetJobPlanChangeSchema,
  fleetJobExecuteResponseSchema,
  fleetJobPlanItemSchema,
  fleetJobPlanResponseSchema,
  type FleetJobPlanResponse,
} from "./fleet-jobs";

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
  runway_days: z.number().int().nullable(),
  cost_7d_micros: z.number().int(),
  cost_share_pct: z.number().finite().nullable(),
  daily_cost_7d_micros: z.array(z.number().int()),
  rate_label: z.string(),
  mismatch: z.boolean(),
  patrol_ok_pct: z.number().finite().nullable(),
  window_5h_pct: z.number().finite().nullable(),
}).strict();
export type FleetSupplier = z.infer<typeof fleetSupplierSchema>;

export const fleetSuppliersResponseSchema = z.object({
  items: z.array(fleetSupplierSchema),
}).strict();

export const fleetAccountSchema = z.object({
  site_key: siteKeySchema,
  site_name: z.string(),
  account_id: fleetObjectIdSchema,
  name: z.string(),
  official: z.boolean(),
  platform: z.string(),
  group_name: z.string(),
  status: fleetHealthSchema,
  status_text: z.string(),
  rate_micros: z.number().int(),
  upstream_rate_micros: z.number().int().nullable(),
  effective_rate_micros: z.number().int().nullable(),
  today_cost_micros: z.number().int(),
  today_cost_synced_micros: z.number().int(),
  today_requests: z.number().int().nonnegative(),
  hourly_requests: z.array(z.number().int().nonnegative()),
  balance_micros: z.number().int().nullable(),
  window_5h_pct: z.number().finite().nullable(),
  priority: z.number().int(),
  schedulable: z.boolean(),
}).strict();
export type FleetAccount = z.infer<typeof fleetAccountSchema>;

export const fleetAccountsResponseSchema = z.object({
  items: z.array(fleetAccountSchema),
}).strict();

export const fleetGroupSchema = z.object({
  site_key: siteKeySchema,
  site_name: z.string(),
  group_id: fleetObjectIdSchema,
  name: z.string(),
  platform: z.string(),
  rate_micros: z.number().int(),
  account_count: z.number().int().nonnegative(),
  health: fleetHealthSchema,
  today_revenue_micros: z.number().int().nullable(),
  concurrency: z.number().int().nonnegative(),
  concurrency_cap: z.number().int().nonnegative(),
  hourly_concurrency: z.array(z.number().int().nonnegative()),
  template_drift: z.boolean(),
}).strict();
export type FleetGroup = z.infer<typeof fleetGroupSchema>;

export const fleetGroupsResponseSchema = z.object({
  items: z.array(fleetGroupSchema),
}).strict();

export const fleetAccountAccessSchema = z.object({
  platform: z.string(),
  account_type: z.string(),
  official: z.boolean(),
  upstream_host: z.string().nullable(),
}).strict();

export const fleetAccountModelCompareSchema = z.object({
  rate_micros: z.number().int(),
  upstream_rate_micros: z.number().int().nullable(),
  effective_rate_micros: z.number().int().nullable(),
  rate_sync_enabled: z.boolean(),
  mismatch: z.boolean(),
}).strict();

export const fleetAccountDispatchSchema = z.object({
  priority: z.number().int(),
  concurrency: z.number().int().nonnegative(),
  schedulable: z.boolean(),
  groups: z.array(z.string()),
}).strict();

export const fleetAccountHealthTestSchema = z.object({
  checked_at: z.string(),
  status: z.string(),
  latency_ms: z.number().int().nonnegative().nullable(),
}).strict();
export type FleetAccountHealthTest = z.infer<typeof fleetAccountHealthTestSchema>;

export const fleetAccountLedgerSchema = z.object({
  balance_micros: z.number().int().nullable(),
  monthly_fee_micros: z.number().int().nullable(),
  cost_7d_micros: z.number().int(),
  runway_days: z.number().int().nullable(),
}).strict();

export const fleetAccountDetailSchema = z.object({
  overview: fleetAccountSchema,
  access: fleetAccountAccessSchema,
  model_compare: fleetAccountModelCompareSchema,
  dispatch: fleetAccountDispatchSchema,
  health_tests: z.array(fleetAccountHealthTestSchema),
  ledger: fleetAccountLedgerSchema,
}).strict();
export type FleetAccountDetail = z.infer<typeof fleetAccountDetailSchema>;

export const fleetCommandDispatchSchema = z.object({
  command_id: fleetSegmentIdSchema,
}).strict();
