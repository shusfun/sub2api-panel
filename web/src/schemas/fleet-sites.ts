import {z} from "zod";
import {fleetObjectIdSchema, fleetSegmentIdSchema, siteKeySchema} from "./fleet-id";

export const fleetSiteHealthSchema = z.enum(["ok", "warn", "bad", "offline"]);
export type FleetSiteHealth = z.infer<typeof fleetSiteHealthSchema>;

export const fleetSiteFilterSchema = z.enum(["all", "attention", "drift", "upgradable", "offline"]);
export type FleetSiteFilter = z.infer<typeof fleetSiteFilterSchema>;

export const fleetSiteTrendPointSchema = z.object({
  revenue_micros: z.number().int(),
  cost_micros: z.number().int(),
}).strict();

export const fleetSiteGateSummarySchema = z.object({
  online: z.boolean(),
  last_seen: z.string().nullable(),
  missing_capabilities: z.array(z.string()).default([]),
}).strict();

export const fleetSiteItemSchema = z.object({
  site_key: siteKeySchema,
  name: z.string(),
  domain: z.string(),
  region: z.string(),
  tags: z.array(z.string()),
  deploy: z.string(),
  version: z.string(),
  version_source: z.enum(["", "public_settings", "migrations_inferred"]).default(""),
  upgrade_available: z.boolean().nullable(),
  supported: z.boolean(),
  health: fleetSiteHealthSchema,
  issue: z.string().nullable(),
  gate: fleetSiteGateSummarySchema,
  today_revenue_micros: z.number().int().nullable(),
  revenue_7d_micros: z.number().int(),
  profit_7d_micros: z.number().int(),
  requests_7d: z.number().int().nonnegative(),
  error_rate_pct: z.number().nullable(),
  drift_count: z.number().int().nonnegative(),
  trend_7d: z.array(fleetSiteTrendPointSchema),
}).strict();

export const fleetSitesResponseSchema = z.object({
  items: z.array(fleetSiteItemSchema),
}).strict();

export type FleetSiteItem = z.infer<typeof fleetSiteItemSchema>;
export type FleetSitesResponse = z.infer<typeof fleetSitesResponseSchema>;

export const fleetSiteHostSchema = z.object({
  cpu_pct: z.number().nullable(),
  mem_pct: z.number().nullable(),
  disk_pct: z.number().nullable(),
}).strict();

export const fleetSiteGateDetailSchema = fleetSiteGateSummarySchema.extend({
  version: z.string(),
  collector_state: z.enum(["", "active", "unconfigured", "incompatible", "error"]).default(""),
  collector_reason: z.string().default(""),
  db_cursor_at: z.string().nullable(),
  usage_cursor: z.number().int().nonnegative().default(0),
  exit_probe: z.string().nullable(),
  host: fleetSiteHostSchema,
}).strict();

export const fleetSiteDriftItemSchema = z.object({
  field: z.string(),
  template_value: z.string(),
  actual_value: z.string(),
}).strict();

export const fleetSiteAccountSummarySchema = z.object({
  site_key: siteKeySchema,
  account_id: fleetObjectIdSchema,
  name: z.string(),
  official: z.boolean(),
  rate_micros: z.number().int(),
  upstream_rate_micros: z.number().int().nullable(),
}).strict();

export const fleetSiteDetailSchema = fleetSiteItemSchema.extend({
  gate: fleetSiteGateDetailSchema,
  drift: z.array(fleetSiteDriftItemSchema),
  accounts_summary: z.array(fleetSiteAccountSummarySchema),
}).strict();

export type FleetSiteDetail = z.infer<typeof fleetSiteDetailSchema>;
export type FleetSiteDriftItem = z.infer<typeof fleetSiteDriftItemSchema>;
export type FleetSiteAccountSummary = z.infer<typeof fleetSiteAccountSummarySchema>;

export const fleetSitePairingSchema = z.object({
  command: z.string(),
  expires_at: z.string(),
}).strict();

export type FleetSitePairing = z.infer<typeof fleetSitePairingSchema>;

export const fleetSitePatchSchema = z.object({
  name: z.string().optional(),
  region: z.string().optional(),
  tags: z.array(z.string()).optional(),
}).strict();

export const fleetCommandStatusSchema = z.object({
  id: fleetSegmentIdSchema,
  site_key: siteKeySchema,
  kind: z.string(),
  status: z.enum(["pending", "leased", "running", "succeeded", "failed", "expired", "cancelled"]),
  result: z.unknown().nullable(),
  error: z.string().nullable(),
  updated_at: z.string(),
}).strict();

export type FleetCommandStatus = z.infer<typeof fleetCommandStatusSchema>;
