import {z} from "zod";
import {page} from "./common";
import {fleetObjectIdSchema} from "./fleet-id";

export const userMessageSchema = z.object({
  message: z.string(),
}).strict();

export const userSuccessSchema = z.object({
  success: z.boolean(),
}).strict();

export const userProfileSchema = z.object({
  id: fleetObjectIdSchema,
  email: z.string(),
  username: z.string(),
  role: z.string(),
  avatar_url: z.string().optional(),
  balance_micros: z.number().int().safe(),
  frozen_balance_micros: z.number().int().safe(),
  concurrency: z.number().int().nonnegative(),
  rpm_limit: z.number().int().nonnegative(),
  status: z.string(),
  allowed_groups: z.array(fleetObjectIdSchema),
  balance_notify_enabled: z.boolean(),
  balance_notify_threshold_micros: z.number().int().safe().nullable(),
  total_recharged_micros: z.number().int().safe(),
  last_active_at: z.string().nullable().optional(),
  created_at: z.string(),
  updated_at: z.string(),
}).strict();

export const userGroupSummarySchema = z.object({
  id: fleetObjectIdSchema,
  name: z.string(),
  platform: z.string().optional(),
  subscription_type: z.string().optional(),
  rate_multiplier: z.number().finite().optional(),
  is_exclusive: z.boolean().optional(),
}).strict();

export const userKeySchema = z.object({
  id: fleetObjectIdSchema,
  user_id: fleetObjectIdSchema,
  key_masked: z.string(),
  name: z.string(),
  group_id: fleetObjectIdSchema.nullable(),
  status: z.string(),
  ip_whitelist: z.array(z.string()),
  ip_blacklist: z.array(z.string()),
  last_used_at: z.string().nullable(),
  last_used_ip: z.string().nullable(),
  quota_micros: z.number().int().safe(),
  quota_used_micros: z.number().int().safe(),
  expires_at: z.string().nullable(),
  created_at: z.string(),
  updated_at: z.string(),
  current_concurrency: z.number().int().nonnegative(),
  rate_limit_5h_micros: z.number().int().safe(),
  rate_limit_1d_micros: z.number().int().safe(),
  rate_limit_7d_micros: z.number().int().safe(),
  usage_5h_micros: z.number().int().safe(),
  usage_1d_micros: z.number().int().safe(),
  usage_7d_micros: z.number().int().safe(),
  window_5h_start: z.string().nullable(),
  window_1d_start: z.string().nullable(),
  window_7d_start: z.string().nullable(),
  reset_5h_at: z.string().nullable().optional(),
  reset_1d_at: z.string().nullable().optional(),
  reset_7d_at: z.string().nullable().optional(),
  group: userGroupSummarySchema.nullable().optional(),
}).strict();

export const userKeyCreatedSchema = userKeySchema.extend({
  key: z.string().min(1),
}).strict();

export const userKeyPageSchema = page(userKeySchema).strict();

export const userUsageKeyRefSchema = z.object({
  id: fleetObjectIdSchema,
  name: z.string(),
  key_masked: z.string(),
}).strict();

export const userUsageLogSchema = z.object({
  id: fleetObjectIdSchema,
  api_key_id: fleetObjectIdSchema.nullable(),
  request_id: z.string(),
  model: z.string(),
  response_model: z.string().optional(),
  service_tier: z.string().optional(),
  reasoning_effort: z.string().optional(),
  inbound_endpoint: z.string().optional(),
  group_id: fleetObjectIdSchema.nullable(),
  subscription_id: fleetObjectIdSchema.nullable(),
  input_tokens: z.number().int().nonnegative(),
  output_tokens: z.number().int().nonnegative(),
  cache_creation_tokens: z.number().int().nonnegative(),
  cache_read_tokens: z.number().int().nonnegative(),
  cache_creation_5m_tokens: z.number().int().nonnegative(),
  cache_creation_1h_tokens: z.number().int().nonnegative(),
  input_cost_micros: z.number().int().safe(),
  output_cost_micros: z.number().int().safe(),
  cache_creation_cost_micros: z.number().int().safe(),
  cache_read_cost_micros: z.number().int().safe(),
  total_cost_micros: z.number().int().safe(),
  actual_cost_micros: z.number().int().safe(),
  rate_multiplier: z.number().finite(),
  long_context_billing_applied: z.boolean(),
  billing_type: z.number().int(),
  request_type: z.number().int(),
  stream: z.boolean(),
  duration_ms: z.number().int().nonnegative().nullable(),
  first_token_ms: z.number().int().nonnegative().nullable(),
  image_count: z.number().int().nonnegative(),
  image_size: z.string().optional(),
  billing_mode: z.string().optional(),
  created_at: z.string(),
  api_key: userUsageKeyRefSchema.nullable().optional(),
  group: userGroupSummarySchema.nullable().optional(),
}).strict();

export const userUsagePageSchema = page(userUsageLogSchema).strict();

export const userUsageStatsSchema = z.object({
  total_requests: z.number().int().nonnegative(),
  total_input_tokens: z.number().int().nonnegative(),
  total_output_tokens: z.number().int().nonnegative(),
  total_cache_tokens: z.number().int().nonnegative(),
  total_cache_creation_tokens: z.number().int().nonnegative(),
  total_cache_read_tokens: z.number().int().nonnegative(),
  total_tokens: z.number().int().nonnegative(),
  total_cost_micros: z.number().int().safe(),
  total_actual_cost_micros: z.number().int().safe(),
  average_duration_ms: z.number().finite(),
}).strict();

export const userUsageTrendPointSchema = z.object({
  date: z.string(),
  requests: z.number().int().nonnegative(),
  input_tokens: z.number().int().nonnegative(),
  output_tokens: z.number().int().nonnegative(),
  cache_creation_tokens: z.number().int().nonnegative(),
  cache_read_tokens: z.number().int().nonnegative(),
  total_tokens: z.number().int().nonnegative(),
  cost_micros: z.number().int().safe(),
  actual_cost_micros: z.number().int().safe(),
}).strict();

export const userUsageTrendSchema = z.object({
  trend: z.array(userUsageTrendPointSchema),
  start_date: z.string(),
  end_date: z.string(),
  granularity: z.string(),
}).strict();

export const userRedeemCodeSchema = z.object({
  id: fleetObjectIdSchema,
  code_masked: z.string(),
  type: z.string(),
  value_micros: z.number().int().safe().optional(),
  quantity: z.number().int().safe().optional(),
  status: z.string(),
  used_at: z.string().nullable(),
  created_at: z.string(),
  expires_at: z.string().nullable().optional(),
  group_id: fleetObjectIdSchema.nullable().optional(),
  validity_days: z.number().int().nonnegative().optional(),
  notes: z.string().optional(),
  group: userGroupSummarySchema.nullable().optional(),
}).strict();

export const userRedeemHistorySchema = z.object({
  items: z.array(userRedeemCodeSchema),
}).strict();

export const userSubscriptionSchema = z.object({
  id: fleetObjectIdSchema,
  user_id: fleetObjectIdSchema,
  group_id: fleetObjectIdSchema,
  starts_at: z.string(),
  expires_at: z.string(),
  status: z.string(),
  daily_window_start: z.string().nullable(),
  weekly_window_start: z.string().nullable(),
  monthly_window_start: z.string().nullable(),
  daily_usage_micros: z.number().int().safe(),
  weekly_usage_micros: z.number().int().safe(),
  monthly_usage_micros: z.number().int().safe(),
  created_at: z.string(),
  updated_at: z.string(),
  revoked_at: z.string().nullable().optional(),
  group: userGroupSummarySchema.nullable().optional(),
}).strict();

export const userSubscriptionsListSchema = z.object({
  items: z.array(userSubscriptionSchema),
}).strict();

export const userWindowProgressSchema = z.object({
  limit_micros: z.number().int().safe(),
  used_micros: z.number().int().safe(),
  remaining_micros: z.number().int().safe(),
  percentage: z.number().finite(),
  window_start: z.string(),
  resets_at: z.string(),
  resets_in_seconds: z.number().int(),
}).strict();

export const userSubscriptionProgressItemSchema = z.object({
  subscription: userSubscriptionSchema,
  progress: z.object({
    id: fleetObjectIdSchema,
    group_name: z.string(),
    expires_at: z.string(),
    expires_in_days: z.number().int(),
    daily: userWindowProgressSchema.nullable().optional(),
    weekly: userWindowProgressSchema.nullable().optional(),
    monthly: userWindowProgressSchema.nullable().optional(),
  }).strict(),
}).strict();

export const userSubscriptionProgressListSchema = z.object({
  items: z.array(userSubscriptionProgressItemSchema),
}).strict();

export const userGroupSchema = z.object({
  id: fleetObjectIdSchema,
  name: z.string(),
  description: z.string(),
  platform: z.string(),
  rate_multiplier: z.number().finite(),
  is_exclusive: z.boolean(),
  status: z.string(),
  subscription_type: z.string(),
  daily_limit_micros: z.number().int().safe().nullable(),
  weekly_limit_micros: z.number().int().safe().nullable(),
  monthly_limit_micros: z.number().int().safe().nullable(),
  long_context_pricing_enabled: z.boolean(),
  allow_image_generation: z.boolean(),
  allow_batch_image_generation: z.boolean(),
  image_rate_independent: z.boolean(),
  image_rate_multiplier: z.number().finite(),
  peak_rate_enabled: z.boolean(),
  peak_start: z.string(),
  peak_end: z.string(),
  peak_rate_multiplier: z.number().finite(),
  claude_code_only: z.boolean(),
  rpm_limit: z.number().int().nonnegative(),
  max_reasoning_effort: z.string().optional(),
  allow_messages_dispatch: z.boolean(),
  allow_live: z.boolean(),
  created_at: z.string(),
  updated_at: z.string(),
}).strict();

export const userGroupsListSchema = z.object({
  items: z.array(userGroupSchema),
}).strict();

export const userAnnouncementSchema = z.object({
  id: fleetObjectIdSchema,
  title: z.string(),
  content: z.string(),
  notify_mode: z.string(),
  starts_at: z.string().nullable().optional(),
  ends_at: z.string().nullable().optional(),
  read_at: z.string().nullable().optional(),
  created_at: z.string(),
  updated_at: z.string(),
}).strict();

export const userAnnouncementsListSchema = z.object({
  items: z.array(userAnnouncementSchema),
}).strict();

export const userTOTPStatusSchema = z.object({
  enabled: z.boolean(),
  enabled_at: z.string().optional(),
  feature_enabled: z.boolean(),
}).strict();

export const userTOTPVerificationMethodSchema = z.object({
  method: z.enum(["email", "password"]),
}).strict();

export const userTOTPSetupSchema = z.object({
  secret: z.string(),
  qr_code_url: z.string(),
  setup_token: z.string(),
  countdown: z.number().int().nonnegative(),
}).strict();

export const userPricingIntervalSchema = z.object({
  min_tokens: z.number().int().nonnegative(),
  max_tokens: z.number().int().nonnegative().nullable(),
  tier_label: z.string().optional(),
  input_price: z.number().finite().nullable(),
  output_price: z.number().finite().nullable(),
  cache_write_price: z.number().finite().nullable(),
  cache_write_1h_price: z.number().finite().nullable(),
  cache_read_price: z.number().finite().nullable(),
  input_multiplier: z.number().finite().nullable(),
  output_multiplier: z.number().finite().nullable(),
  cache_write_multiplier: z.number().finite().nullable(),
  cache_read_multiplier: z.number().finite().nullable(),
  per_request_price: z.number().finite().nullable(),
}).strict();

export const userModelPricingSchema = z.object({
  billing_mode: z.string(),
  input_price: z.number().finite().nullable(),
  output_price: z.number().finite().nullable(),
  cache_write_price: z.number().finite().nullable(),
  cache_write_1h_price: z.number().finite().nullable(),
  cache_read_price: z.number().finite().nullable(),
  max_reasoning_effort_multiplier: z.number().finite().nullable().optional(),
  image_input_price: z.number().finite().nullable(),
  image_output_price: z.number().finite().nullable(),
  per_request_price: z.number().finite().nullable(),
  intervals: z.array(userPricingIntervalSchema),
}).strict();

export const userChannelGroupSchema = z.object({
  id: fleetObjectIdSchema,
  name: z.string(),
  platform: z.string(),
  subscription_type: z.string(),
  rate_multiplier: z.number().finite(),
  peak_rate_enabled: z.boolean(),
  peak_start: z.string(),
  peak_end: z.string(),
  peak_rate_multiplier: z.number().finite(),
  is_exclusive: z.boolean(),
}).strict();

export const userChannelModelSchema = z.object({
  name: z.string(),
  platform: z.string(),
  pricing: userModelPricingSchema.nullable(),
}).strict();

export const userChannelPlatformSchema = z.object({
  platform: z.string(),
  groups: z.array(userChannelGroupSchema),
  supported_models: z.array(userChannelModelSchema),
}).strict();

export const userChannelSchema = z.object({
  name: z.string(),
  description: z.string(),
  platforms: z.array(userChannelPlatformSchema),
}).strict();

export const userChannelsListSchema = z.object({
  items: z.array(userChannelSchema),
}).strict();

export const userModelPlazaOfficialPricingSchema = z.object({
  input_price: z.number().finite().nullable(),
  output_price: z.number().finite().nullable(),
  cache_write_price: z.number().finite().nullable(),
  cache_write_1h_price: z.number().finite().nullable().optional(),
  cache_read_price: z.number().finite().nullable(),
  intervals: z.array(userPricingIntervalSchema).optional(),
}).strict();

export const userModelPlazaTimePeriodSchema = z.object({
  start_time: z.string(),
  end_time: z.string(),
  multiplier: z.number().finite(),
}).strict();

export const userModelPlazaTimePricingSchema = z.object({
  timezone: z.string(),
  weekdays_only: z.boolean().optional(),
  periods: z.array(userModelPlazaTimePeriodSchema),
}).strict();

export const userModelPlazaModelSchema = z.object({
  name: z.string(),
  platform: z.string(),
  pricing: userModelPricingSchema.nullable(),
  official_pricing: userModelPlazaOfficialPricingSchema.nullable(),
  long_context_basis: z.string().optional(),
  time_pricing: userModelPlazaTimePricingSchema.nullable().optional(),
}).strict();

export const userModelPlazaGroupSchema = z.object({
  id: fleetObjectIdSchema,
  name: z.string(),
  description: z.string(),
  platform: z.string(),
  subscription_type: z.string(),
  rate_multiplier: z.number().finite(),
  user_rate_multiplier: z.number().finite().nullable().optional(),
  peak_rate_enabled: z.boolean(),
  peak_start: z.string(),
  peak_end: z.string(),
  peak_rate_multiplier: z.number().finite(),
  is_exclusive: z.boolean(),
  image_rate_independent: z.boolean(),
  image_rate_multiplier: z.number().finite(),
  long_context_pricing_enabled: z.boolean(),
  models: z.array(userModelPlazaModelSchema),
}).strict();

export const userModelPlazaSchema = z.object({
  description: z.string(),
  groups: z.array(userModelPlazaGroupSchema),
}).strict();

export const userMCPConfigSchema = z.object({
  resource: z.string().min(1),
}).strict();

export const userMCPGrantSchema = z.object({
  id: z.string().min(1),
  client_id: z.string(),
  client_name: z.string(),
  scope: z.enum(["user", "admin"]),
  read_only: z.boolean(),
  created_at: z.string(),
  expires_at: z.string(),
  last_used_at: z.string().nullable(),
  revoked_at: z.string().nullable(),
  invalidated: z.boolean(),
}).strict();

export const userMCPGrantsListSchema = z.object({
  items: z.array(userMCPGrantSchema),
}).strict();

export const userMCPRevokeSchema = z.object({
  revoked: z.boolean(),
}).strict();

export const userMCPConsentSchema = z.object({
  client_id: z.string().min(1),
  client_name: z.string().min(1),
  redirect_uri: z.string().min(1),
  resource: z.string().min(1),
  scope: z.literal("mcp"),
}).strict();

export const userMCPAuthorizeResultSchema = z.object({
  redirect_url: z.string().min(1),
}).strict();

export type UserProfile = z.infer<typeof userProfileSchema>;
export type UserKey = z.infer<typeof userKeySchema>;
export type UserKeyCreated = z.infer<typeof userKeyCreatedSchema>;
export type UserKeyPage = z.infer<typeof userKeyPageSchema>;
export type UserUsageLog = z.infer<typeof userUsageLogSchema>;
export type UserUsagePage = z.infer<typeof userUsagePageSchema>;
export type UserUsageStats = z.infer<typeof userUsageStatsSchema>;
export type UserUsageTrend = z.infer<typeof userUsageTrendSchema>;
export type UserRedeemCode = z.infer<typeof userRedeemCodeSchema>;
export type UserSubscription = z.infer<typeof userSubscriptionSchema>;
export type UserSubscriptionProgressItem = z.infer<typeof userSubscriptionProgressItemSchema>;
export type UserGroup = z.infer<typeof userGroupSchema>;
export type UserAnnouncement = z.infer<typeof userAnnouncementSchema>;
export type UserTOTPStatus = z.infer<typeof userTOTPStatusSchema>;
export type UserTOTPVerificationMethod = z.infer<typeof userTOTPVerificationMethodSchema>;
export type UserTOTPSetup = z.infer<typeof userTOTPSetupSchema>;
export type UserChannel = z.infer<typeof userChannelSchema>;
export type UserModelPlaza = z.infer<typeof userModelPlazaSchema>;
export type UserMCPConfig = z.infer<typeof userMCPConfigSchema>;
export type UserMCPGrant = z.infer<typeof userMCPGrantSchema>;
export type UserMCPGrantsList = z.infer<typeof userMCPGrantsListSchema>;
export type UserMCPRevoke = z.infer<typeof userMCPRevokeSchema>;
export type UserMCPConsent = z.infer<typeof userMCPConsentSchema>;
export type UserMCPAuthorizeResult = z.infer<typeof userMCPAuthorizeResultSchema>;
