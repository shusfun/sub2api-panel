import {z} from "zod";

const idStr = z.union([z.string(), z.number()]).transform(String);

export const fleetPeriodSchema = z.enum(["today", "7d", "30d", "month"]);
export type FleetPeriod = z.infer<typeof fleetPeriodSchema>;

export const fleetRevenueBreakdownSchema = z.object({
  users_micros: z.number().int(),
  downstream_micros: z.number().int(),
  self_micros: z.number().int(),
});

export const fleetSitesCounterSchema = z.object({
  total: z.number().int().nonnegative(),
  gate_online: z.number().int().nonnegative(),
  attention: z.number().int().nonnegative(),
});

export const fleetTrendPointSchema = z.object({
  date: z.string(),
  revenue_micros: z.number().int(),
  cost_micros: z.number().int(),
});

export const fleetPayerSchema = z.object({
  kind: z.enum(["user", "downstream"]),
  name: z.string(),
  site_id: idStr.nullable(),
  key_count: z.number().int().nonnegative(),
  actual_micros: z.number().int(),
  profit_micros: z.number().int(),
});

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
  requests: z.number().int().nonnegative(),
  error_rate_pct: z.number().nullable(),
  sites: fleetSitesCounterSchema,
  trend: z.array(fleetTrendPointSchema),
  payers: z.array(fleetPayerSchema),
});

export type FleetOverview = z.infer<typeof fleetOverviewSchema>;

export const fleetTodoSiteRefSchema = z.object({
  id: idStr,
  name: z.string(),
});

export const fleetTodoActionSchema = z.object({
  label: z.string(),
  page: z.string(),
  params: z.record(z.string(), z.union([z.string(), z.number(), z.boolean()])).optional().default({}),
});

export const fleetTodoItemSchema = z.object({
  id: z.string(),
  severity: z.enum(["bad", "warn", "info"]),
  title: z.string(),
  detail: z.string(),
  sites: z.array(fleetTodoSiteRefSchema),
  action: fleetTodoActionSchema,
});

export const fleetTodosResponseSchema = z.object({
  items: z.array(fleetTodoItemSchema),
});

export type FleetTodoItem = z.infer<typeof fleetTodoItemSchema>;
export type FleetTodosResponse = z.infer<typeof fleetTodosResponseSchema>;
