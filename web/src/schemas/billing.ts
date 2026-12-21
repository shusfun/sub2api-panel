import {z} from "zod";
import {id} from "./common";

export const grantSchema = z.object({
  invites: z.number(),
  budget_cents: z.number(),
  amounts_cents: z.array(z.number()),
});

export const redeemCodeRow = z.object({
  id,
  code: z.string(),
  type: z.string(),
  value_micros: z.number().int().safe().optional(),
  quantity: z.number().int().safe().optional(),
  status: z.string(),
  used_by: id.nullable(),
  used_email: z.string().optional().default(""),
  used_at: z.string().nullable().optional(),
  created_at: z.string(),
  expires_at: z.string().nullable().optional(),
  notes: z.string().optional().default(""),
  group_id: id.nullable().optional(),
  group_name: z.string().optional().default(""),
  validity_days: z.number().optional().default(0),
}).strict();

export const createdRedeemCode = z.object({
  id,
  code: z.string(),
  type: z.string(),
  value_micros: z.number().int().safe().optional(),
  quantity: z.number().int().safe().optional(),
  group_id: id.nullable().optional(),
  validity_days: z.number().optional(),
  expires_at: z.string().nullable().optional(),
}).strict();

export const issue = z.object({
  operation_id: z.string(),
  site_key: z.string().optional(),
  actor_id: id.optional(),
  kind: z.string(),
  amount_cents: z.number(),
  face_value_micros: z.number().int().safe().optional().default(0),
  batch_type: z.string().optional().default(""),
  unit_received_micros: z.number().int().safe().optional().default(0),
  bonus_micros: z.number().int().safe().optional().default(0),
  bonus_status: z.string().optional().default(""),
  bonus_used_by: id.nullable().optional(),
  bonus_used_at: z.number().nullable().optional(),
  bonus_error: z.string().optional().default(""),
  bonus_credited_at: z.number().nullable().optional(),
  state: z.string(),
  code_id: id.nullable(),
  created_at: z.number(),
  quota_delta: z.number(),
  request_id: z.string().optional(),
});

export const paymentDashboardSchema = z.object({
  today_amount_micros: z.number().int().safe(),
  total_amount_micros: z.number().int().safe(),
  today_count: z.number(),
  total_count: z.number(),
  avg_amount_micros: z.number().int().safe(),
  pending_orders: z.number(),
  daily_series: z.array(z.object({
    date: z.string(),
    amount_micros: z.number().int().safe(),
    count: z.number(),
  }).strict()),
  payment_methods: z.array(z.object({
    type: z.string(),
    amount_micros: z.number().int().safe(),
    count: z.number(),
  }).strict()),
  top_users: z.array(z.object({
    user_id: z.number(),
    email: z.string(),
    amount_micros: z.number().int().safe(),
  }).strict()),
}).strict();

export const paymentConfigSchema = z.object({
  enabled: z.boolean(),
  min_amount_micros: z.number().int().safe(),
  max_amount_micros: z.number().int().safe(),
  daily_limit_micros: z.number().int().safe(),
  order_timeout_minutes: z.number(),
  max_pending_orders: z.number(),
  enabled_payment_types: z.array(z.string()),
  balance_disabled: z.boolean(),
  balance_recharge_multiplier: z.number(),
  subscription_usd_to_cny_rate: z.number(),
  recharge_fee_rate: z.number(),
  recharge_bonus_tiers: z.array(z.object({
    min_amount_micros: z.number().int().safe(),
    bonus_percent: z.number().finite().nonnegative(),
  }).strict()).default([]),
  recharge_bonus_mode: z.enum(["bonus", "discount"]).default("bonus"),
  recharge_bonus_notice: z.string().default(""),
  load_balance_strategy: z.string(),
  product_name_prefix: z.string(),
  product_name_suffix: z.string(),
  help_image_url: z.string(),
  help_text: z.string(),
  stripe_publishable_key: z.string().optional(),
  cancel_rate_limit_enabled: z.boolean(),
  cancel_rate_limit_max: z.number(),
  cancel_rate_limit_window: z.number(),
  cancel_rate_limit_unit: z.string(),
  cancel_rate_limit_window_mode: z.string(),
  alipay_force_qrcode: z.boolean(),
  alipay_mobile_precreate_deep_link: z.boolean(),
}).strict();

export const paymentPlanSchema = z.object({
  id,
  group_id: z.number().int().positive(),
  group_name: z.string().optional(),
  group_platform: z.string().optional(),
  name: z.string(),
  description: z.string(),
  price_micros: z.number().int().safe(),
  original_price_micros: z.number().int().safe().nullable().optional(),
  validity_days: z.number(),
  validity_unit: z.string(),
  features: z.string(),
  product_name: z.string(),
  for_sale: z.boolean(),
  sort_order: z.number(),
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
}).strict();

export const paymentProviderInstanceSchema = z.object({
  id,
  provider_key: z.string(),
  name: z.string(),
  config: z.record(z.string(), z.string()),
  configured_secret_keys: z.array(z.string()),
  supported_types: z.array(z.string()),
  limits: z.string(),
  enabled: z.boolean(),
  refund_enabled: z.boolean(),
  allow_user_refund: z.boolean(),
  sort_order: z.number(),
  payment_mode: z.string(),
}).strict();
