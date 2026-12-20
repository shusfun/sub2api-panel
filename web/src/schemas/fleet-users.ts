import {z} from "zod";
import {fleetIdSchema} from "./fleet-supply";

export const fleetKeyPurposeSchema = z.enum(["user", "downstream", "self"]);
export type FleetKeyPurpose = z.infer<typeof fleetKeyPurposeSchema>;

export const fleetUserKeySchema = z.object({
  site_id: fleetIdSchema,
  key_id: fleetIdSchema,
  name: z.string().optional().default(""),
  prefix: z.string().optional().default(""),
  mask: z.string(),
  purpose: fleetKeyPurposeSchema.default("user"),
  downstream_name: z.string().nullable().optional(),
});
export type FleetUserKey = z.infer<typeof fleetUserKeySchema>;

export const fleetUserSchema = z.object({
  site_id: fleetIdSchema.nullable(),
  site_name: z.string().nullable(),
  site_count: z.number().int().nonnegative(),
  user_id: fleetIdSchema.nullable(),
  email: z.string(),
  username: z.string().optional().default(""),
  purpose: fleetKeyPurposeSchema,
  balance_micros: z.number().int().nullable(),
  spend_7d_micros: z.number().int().nullable(),
  profit_7d_micros: z.number().int().nullable(),
  daily_spend_7d_micros: z.array(z.number().int()).default([]),
  last_used_at: z.string().nullable(),
  key_count: z.number().int().nonnegative(),
  status: z.string(),
  targets: z.array(z.object({
    site_id: fleetIdSchema,
    user_id: fleetIdSchema,
    site_name: z.string().optional(),
  })).optional(),
  keys: z.array(fleetUserKeySchema).optional(),
});
export type FleetUser = z.infer<typeof fleetUserSchema>;

export const fleetUsersResponseSchema = z.object({
  items: z.array(fleetUserSchema),
  total: z.number().int().nonnegative(),
});

export const fleetUserActionTypeSchema = z.enum([
  "adjust_balance",
  "disable",
  "enable",
  "set_group_rate",
  "reset_limits",
]);
export type FleetUserActionType = z.infer<typeof fleetUserActionTypeSchema>;

export const fleetUserActionResponseSchema = z.object({
  job_id: z.string().min(1),
});

export const fleetKeyPurposeUpdateResponseSchema = z.object({
  ok: z.boolean().optional(),
  purpose: fleetKeyPurposeSchema.optional(),
  downstream_name: z.string().nullable().optional(),
}).passthrough();
