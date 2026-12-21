import {z} from "zod";
import {siteKeySchema} from "./fleet-id";

export const fleetPeriodSchema = z.enum(["today", "7d", "30d", "month"]);
export type FleetPeriod = z.infer<typeof fleetPeriodSchema>;

export const fleetRevenueBreakdownSchema = z.object({
  users_micros: z.number().int(),
  downstream_micros: z.number().int(),
  self_micros: z.number().int(),
}).strict();

export const fleetSitesCounterSchema = z.object({
  total: z.number().int().nonnegative(),
  gate_online: z.number().int().nonnegative(),
  attention: z.number().int().nonnegative(),
}).strict();

export const fleetTrendPointSchema = z.object({
  date: z.string(),
  revenue_micros: z.number().int(),
  cost_micros: z.number().int(),
}).strict();

export const fleetPayerSchema = z.object({
  kind: z.enum(["user", "downstream"]),
  name: z.string(),
  site_key: siteKeySchema.nullable(),
  key_count: z.number().int().nonnegative(),
  actual_micros: z.number().int(),
  profit_micros: z.number().int(),
}).strict();

export const fleetOverviewSchema = z.object({
  period: fleetPeriodSchema,
  revenue: fleetRevenueBreakdownSchema,
  cost_micros: z.number().int(),
  self_cost_micros: z.number().int(),
  profit_micros: z.number().int(),
  margin_pct: z.number().nullable(),
  delta_pct: z.number().nullable(),
  inflated_cost_micros: z.number().int(),
  mismatch_accounts: z.number().int().nonnegative(),
  unsynced_accounts: z.number().int().nonnegative(),
  requests: z.number().int().nonnegative(),
  error_rate_pct: z.number().nullable(),
  sites: fleetSitesCounterSchema,
  trend: z.array(fleetTrendPointSchema),
  payers: z.array(fleetPayerSchema),
}).strict();

export type FleetOverview = z.infer<typeof fleetOverviewSchema>;

export const fleetTodoSiteRefSchema = z.object({
  site_key: siteKeySchema,
  name: z.string(),
}).strict();

export const fleetTodoActionSchema = z.object({
  label: z.string(),
  page: z.string(),
  params: z.record(z.string(), z.string()),
}).strict();

export const fleetTodoItemSchema = z.object({
  id: z.string(),
  severity: z.enum(["bad", "warn", "info"]),
  title: z.string(),
  detail: z.string(),
  sites: z.array(fleetTodoSiteRefSchema),
  action: fleetTodoActionSchema,
}).strict();

export const fleetTodosResponseSchema = z.object({
  items: z.array(fleetTodoItemSchema),
}).strict();

export type FleetTodoItem = z.infer<typeof fleetTodoItemSchema>;
export type FleetTodosResponse = z.infer<typeof fleetTodosResponseSchema>;
