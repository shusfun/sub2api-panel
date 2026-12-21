import {z} from "zod";
import {id, named} from "./common";
import {siteKeySchema} from "./fleet-id";

export const keyRow = named.extend({
  masked: z.string(),
  status: z.string(),
  group_id: id.nullable(),
  batch_image: z.boolean().optional(),
  ip_whitelist: z.array(z.string()),
  ip_blacklist: z.array(z.string()),
  quota_micros: z.number().int().safe().nonnegative(),
  quota_used_micros: z.number().int().safe().nonnegative(),
  expires_at: z.string().nullable(),
  last_used_at: z.string().nullable(),
  last_used_ip: z.string().nullable(),
  current_concurrency: z.number(),
  rate_limit_5h_micros: z.number().int().safe().nonnegative(),
  rate_limit_1d_micros: z.number().int().safe().nonnegative(),
  rate_limit_7d_micros: z.number().int().safe().nonnegative(),
  usage_5h_micros: z.number().int().safe().nonnegative(),
  usage_1d_micros: z.number().int().safe().nonnegative(),
  usage_7d_micros: z.number().int().safe().nonnegative(),
  today_actual_cost_micros: z.number().int().safe().nullable(),
  total_actual_cost_micros: z.number().int().safe().nullable(),
}).strict();

export const adminUserGroupMetaSchema = z.object({
  id,
  name: z.string(),
  platform: z.string(),
  status: z.string(),
  is_exclusive: z.boolean(),
}).strict();

export const adminUserDetailSchema = z.object({
  site_key: siteKeySchema,
  id,
  email: z.string(),
  username: z.string(),
  role: z.string(),
  status: z.string(),
  balance_micros: z.number().int().safe().nullable(),
  frozen_balance_micros: z.number().int().safe().nullable(),
  total_recharged_micros: z.number().int().safe().nullable(),
  concurrency: z.number().int().nonnegative(),
  current_concurrency: z.number().int().nonnegative(),
  rpm_limit: z.number().int().nonnegative(),
  allowed_groups: z.array(id),
  allowed_group_items: z.array(adminUserGroupMetaSchema),
  restrict_public_groups: z.boolean(),
  notes: z.string(),
  last_used_at: z.string().nullable(),
  last_active_at: z.string().nullable(),
  created_at: z.string(),
}).strict();
export type AdminUserDetail = z.infer<typeof adminUserDetailSchema>;

export const userRow = z.object({
  id,
  email: z.string(),
  username: z.string().optional().default(""),
  role: z.string().optional().default("user"),
  status: z.string(),
  balance_micros: z.number().int().safe().nullable(),
  frozen_balance_micros: z.number().int().safe().nullable().optional(),
  total_recharged_micros: z.number().int().safe().nullable().optional(),
  concurrency: z.number().optional().default(0),
  current_concurrency: z.number().optional().default(0),
  rpm_limit: z.number().optional().default(0),
  allowed_groups: z.array(id).optional().default([]),
  restrict_public_groups: z.boolean().optional().default(false),
  notes: z.string().optional().default(""),
  last_used_at: z.string().nullable().optional(),
  last_active_at: z.string().nullable().optional(),
  created_at: z.string().optional(),
}).strict();

export const usageUser = z.object({id, email: z.string()});

export const adminSubscriptionRow = z.object({
  id,
  user_id: z.number().int().nonnegative(),
  user_email: z.string().optional().default(""),
  group_id: z.number().int().nonnegative(),
  group: z.string(),
  platform: z.string().optional().default(""),
  status: z.string(),
  expires_at: z.string(),
  daily_usage_micros: z.number().int().safe().optional().default(0),
  weekly_usage_micros: z.number().int().safe().optional().default(0),
  monthly_usage_micros: z.number().int().safe().optional().default(0),
  notes: z.string().optional().default(""),
}).strict();

export const balanceHistoryRow = z.object({
  id,
  type: z.string(),
  value_micros: z.number().int().safe().nullable().optional(),
  quantity: z.number().int().safe().nullable().optional(),
  status: z.string(),
  notes: z.string(),
  used_at: z.string().nullable(),
  created_at: z.string(),
  group: named.optional(),
}).strict();

export const userAttributeOption = z.object({
  value: z.string(),
  label: z.string(),
});

export const userAttributeDefinition = named.extend({
  key: z.string().optional().default(""),
  label: z.string().optional().default(""),
  type: z.string(),
  description: z.string().optional().default(""),
  required: z.boolean().optional().default(false),
  enabled: z.boolean().optional().default(true),
  sort_order: z.number().optional().default(0),
  options: z.array(userAttributeOption).nullable().optional(),
});

export const subscriptionWindowProgressSchema = z.object({
  limit_micros: z.number().int().safe(),
  used_micros: z.number().int().safe(),
  remaining_micros: z.number().int().safe(),
  percentage: z.number(),
  window_start: z.string(),
  resets_at: z.string(),
  resets_in_seconds: z.number(),
}).strict();

export const subscriptionProgressSchema = z.object({
  id,
  group_name: z.string(),
  expires_at: z.string(),
  expires_in_days: z.number(),
  daily: subscriptionWindowProgressSchema.optional(),
  weekly: subscriptionWindowProgressSchema.optional(),
  monthly: subscriptionWindowProgressSchema.optional(),
}).strict();

export const userGroupRpmStatusSchema = z.object({
  group_id: id,
  group_name: z.string(),
  used: z.number(),
  limit: z.number(),
  source: z.string(),
}).strict();

export const userRpmStatusSchema = z.object({
  user_rpm_used: z.number(),
  user_rpm_limit: z.number(),
  per_group: z.array(userGroupRpmStatusSchema),
}).strict();

export const boundAuthIdentitySchema = z.object({
  user_id: id,
  provider_type: z.string(),
  provider_key: z.string(),
  provider_subject: z.string(),
  verified_at: z.string().optional(),
  issuer: z.string().optional(),
  created_at: z.string(),
  updated_at: z.string(),
  channel: z.object({
    channel: z.string(),
    channel_app_id: z.string(),
    channel_subject: z.string(),
    created_at: z.string(),
    updated_at: z.string(),
  }).strict().optional(),
}).strict();
