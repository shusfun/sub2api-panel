import {z} from "zod";
import {fleetObjectIdSchema, fleetSegmentIdSchema, siteKeySchema} from "./fleet-id";

export const fleetJobItemStatusSchema = z.enum([
  "planned",
  "skipped",
  "queued",
  "running",
  "succeeded",
  "failed",
  "waiting_gate",
]);
export type FleetJobItemStatus = z.infer<typeof fleetJobItemStatusSchema>;

export const fleetJobSummarySchema = z.object({
  id: fleetSegmentIdSchema,
  operation: z.string(),
  status: z.string(),
  total: z.number().int().nonnegative(),
  succeeded: z.number().int().nonnegative(),
  failed: z.number().int().nonnegative(),
  waiting: z.number().int().nonnegative(),
  created_at: z.number().int(),
  finished_at: z.number().int(),
}).strict();

export const fleetJobsResponseSchema = z.object({
  items: z.array(fleetJobSummarySchema),
}).strict();

export type FleetJobSummary = z.infer<typeof fleetJobSummarySchema>;

export const fleetJobChangeSchema = z.object({
  field: z.string(),
  from: z.unknown(),
  to: z.unknown(),
}).strict();

export const fleetJobPlanItemSchema = z.object({
  site_key: siteKeySchema,
  site_name: z.string(),
  changes: z.array(fleetJobChangeSchema),
  skip_reason: z.string().nullable(),
}).strict();

export const fleetJobPlanResponseSchema = z.object({
  plan_id: fleetSegmentIdSchema,
  items: z.array(fleetJobPlanItemSchema),
}).strict();

export type FleetJobPlanItem = z.infer<typeof fleetJobPlanItemSchema>;
export type FleetJobPlanResponse = z.infer<typeof fleetJobPlanResponseSchema>;

export const fleetJobExecuteResponseSchema = z.object({
  job_id: fleetSegmentIdSchema,
}).strict();

export const fleetJobDetailItemSchema = z.object({
  site_key: siteKeySchema,
  site_name: z.string(),
  status: fleetJobItemStatusSchema,
  error: z.string().nullable(),
  duration_ms: z.number().int().nonnegative().nullable(),
}).strict();

export const fleetJobDetailSchema = z.object({
  id: fleetSegmentIdSchema,
  operation: z.string(),
  status: z.string(),
  items: z.array(fleetJobDetailItemSchema),
}).strict();

export type FleetJobDetail = z.infer<typeof fleetJobDetailSchema>;
export type FleetJobDetailItem = z.infer<typeof fleetJobDetailItemSchema>;

export const fleetJobRetryResponseSchema = z.object({
  ok: z.boolean(),
}).strict();

export const fleetTemplateSchema = z.object({
  id: fleetObjectIdSchema,
  name: z.string(),
  description: z.string(),
  version: z.number().int().nonnegative(),
  config: z.record(z.string(), z.unknown()),
  site_count: z.number().int().nonnegative(),
  drift_count: z.number().int().nonnegative(),
  updated_at: z.number().int(),
}).strict();

export const fleetTemplatesResponseSchema = z.object({
  items: z.array(fleetTemplateSchema),
}).strict();

export const fleetDriftSchema = z.object({
  site_key: siteKeySchema,
  template_id: fleetObjectIdSchema,
  field: z.string(),
  template_value: z.unknown(),
  actual_value: z.unknown(),
  status: z.string(),
  detected_at: z.number().int(),
}).strict();

export const fleetDriftsResponseSchema = z.object({
  items: z.array(fleetDriftSchema),
}).strict();

export type FleetTemplate = z.infer<typeof fleetTemplateSchema>;
export type FleetDrift = z.infer<typeof fleetDriftSchema>;
