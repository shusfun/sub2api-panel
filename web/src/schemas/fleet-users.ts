import {z} from "zod";
import {fleetObjectIdSchema, fleetSegmentIdSchema, siteKeySchema} from "./fleet-id";

export const fleetKeyPurposeSchema = z.enum(["user", "downstream", "self"]);
export type FleetKeyPurpose = z.infer<typeof fleetKeyPurposeSchema>;

export const fleetUserSchema = z.object({
  site_key: siteKeySchema.nullable(),
  site_name: z.string().nullable(),
  site_count: z.number().int().nonnegative(),
  user_id: fleetObjectIdSchema.nullable(),
  email: z.string(),
  purpose: fleetKeyPurposeSchema,
  balance_micros: z.number().int(),
  spend_7d_micros: z.number().int(),
  profit_7d_micros: z.number().int().nullable(),
  daily_spend_7d_micros: z.array(z.number().int()),
  last_used_at: z.string().nullable(),
  key_count: z.number().int().nonnegative(),
  status: z.string(),
}).strict();
export type FleetUser = z.infer<typeof fleetUserSchema>;

export const fleetUsersResponseSchema = z.object({
  items: z.array(fleetUserSchema),
  total: z.number().int().nonnegative(),
  more: z.boolean(),
  pages: z.number().int().nonnegative(),
}).strict();

export const fleetUserActionTypeSchema = z.enum([
  "adjust_balance",
  "disable",
  "enable",
  "set_group_rate",
  "reset_limits",
]);
export type FleetUserActionType = z.infer<typeof fleetUserActionTypeSchema>;

export const fleetUserActionResponseSchema = z.object({
  job_id: fleetSegmentIdSchema,
}).strict();

export const fleetUserKeySchema = z.object({
  site_key: siteKeySchema,
  key_id: fleetObjectIdSchema,
  name: z.string(),
  prefix: z.string(),
  mask: z.string(),
  status: z.string(),
  purpose: fleetKeyPurposeSchema,
  downstream_name: z.string(),
  updated_at: z.string().nullable(),
}).strict();
export type FleetUserKey = z.infer<typeof fleetUserKeySchema>;

export const fleetUserKeysResponseSchema = z.object({
  items: z.array(fleetUserKeySchema),
}).strict();

export const fleetKeyPurposeUpdateResponseSchema = z.object({
  site_key: siteKeySchema,
  key_id: fleetObjectIdSchema,
  purpose: fleetKeyPurposeSchema,
  downstream_name: z.string(),
}).strict();
