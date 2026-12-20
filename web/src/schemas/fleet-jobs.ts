import {z} from "zod";

const idStr = z.union([z.string(), z.number()]).transform(String);

export const fleetJobItemStatusSchema = z.enum([
  "queued",
  "running",
  "succeeded",
  "failed",
  "waiting_gate",
]);
export type FleetJobItemStatus = z.infer<typeof fleetJobItemStatusSchema>;

export const fleetJobSummarySchema = z.object({
  id: idStr,
  operation: z.string(),
  status: z.string(),
  summary: z.string().nullable().optional(),
  site_count: z.number().int().nonnegative().optional(),
  succeeded_count: z.number().int().nonnegative().optional(),
  failed_count: z.number().int().nonnegative().optional(),
  created_by: z.string().optional(),
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
});

export const fleetJobsResponseSchema = z.object({
  items: z.array(fleetJobSummarySchema),
});

export type FleetJobSummary = z.infer<typeof fleetJobSummarySchema>;

export const fleetJobChangeSchema = z.object({
  field: z.string(),
  from: z.string(),
  to: z.string(),
});

export const fleetJobPlanItemSchema = z.object({
  site_id: idStr,
  site_name: z.string(),
  changes: z.array(fleetJobChangeSchema),
  skip_reason: z.string().nullable(),
});

export const fleetJobPlanResponseSchema = z.object({
  plan_id: idStr,
  items: z.array(fleetJobPlanItemSchema),
});

export type FleetJobPlanItem = z.infer<typeof fleetJobPlanItemSchema>;
export type FleetJobPlanResponse = z.infer<typeof fleetJobPlanResponseSchema>;

export const fleetJobExecuteResponseSchema = z.object({
  job_id: idStr,
});

export const fleetJobDetailItemSchema = z.object({
  site_id: idStr,
  site_name: z.string(),
  status: fleetJobItemStatusSchema,
  error: z.string().nullable(),
  duration_ms: z.number().int().nonnegative().nullable(),
});

export const fleetJobDetailSchema = z.object({
  id: idStr,
  operation: z.string(),
  status: z.string(),
  items: z.array(fleetJobDetailItemSchema),
});

export type FleetJobDetail = z.infer<typeof fleetJobDetailSchema>;
export type FleetJobDetailItem = z.infer<typeof fleetJobDetailItemSchema>;

export const fleetJobRetryResponseSchema = z.object({
  ok: z.boolean().optional(),
  status: z.string().optional(),
  command_id: z.string().optional(),
});
