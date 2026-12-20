import {z} from "zod";
import {standaloneSessionSchema} from "./auth";

export const standaloneOAuthProviderSchema = z.enum([
  "linuxdo",
  "github",
  "google",
  "wechat",
  "dingtalk",
  "oidc",
]);

export type StandaloneOAuthProvider = z.infer<typeof standaloneOAuthProviderSchema>;

export const standaloneOkResponseSchema = z.object({
  ok: z.literal(true),
}).strict();

export const standaloneTwoFactorChallengeSchema = z.object({
  requires_2fa: z.literal(true),
  challenge_id: z.string().min(1),
  user_email_masked: z.string(),
}).strict();

export const standaloneRequiresEmailSchema = z.object({
  requires_email: z.literal(true),
  challenge_id: z.string().min(1),
}).strict();

export const standaloneLoginResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneTwoFactorChallengeSchema,
]);

export const standaloneSendCodeResponseSchema = z.object({
  ok: z.literal(true),
  cooldown_seconds: z.number().int().nonnegative(),
}).strict();

export const standaloneRegisterLoginRequiredSchema = z.object({
  ok: z.literal(true),
  requires_login: z.literal(true),
}).strict();

export const standaloneRegisterResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneRegisterLoginRequiredSchema,
]);

export const standalonePasskeyBeginResponseSchema = z.object({
  challenge_id: z.string().min(1),
  options: z.record(z.string(), z.unknown()),
}).strict();

export const standaloneOAuthCompleteResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneTwoFactorChallengeSchema,
  standaloneRequiresEmailSchema,
]);

export const standaloneKeyUsageTotalsSchema = z.object({
  requests: z.number().nonnegative(),
  total_tokens: z.number().nonnegative(),
  actual_cost_micros: z.number().int().safe(),
}).strict();

export const standaloneKeyUsageLimitSchema = z.object({
  used_micros: z.number().int().safe(),
  limit_micros: z.number().int().safe(),
  window: z.string().optional(),
  reset_at: z.string().optional(),
}).strict();

/**
 * Placeholder strict schema for GET /api/public/key-usage (pending S-B3 contract).
 */
export const standalonePublicKeyUsageSchema = z.object({
  mode: z.enum(["quota_limited", "unrestricted"]),
  status: z.string().optional(),
  plan_name: z.string().optional(),
  balance_micros: z.number().int().safe().optional(),
  remaining_micros: z.number().int().safe().optional(),
  expires_at: z.string().optional(),
  today: standaloneKeyUsageTotalsSchema.optional(),
  total: standaloneKeyUsageTotalsSchema.optional(),
  rate_limits: z.array(standaloneKeyUsageLimitSchema).optional(),
}).strict();

export type StandaloneTwoFactorChallenge = z.infer<typeof standaloneTwoFactorChallengeSchema>;
export type StandaloneRequiresEmail = z.infer<typeof standaloneRequiresEmailSchema>;
export type StandaloneLoginResponse = z.infer<typeof standaloneLoginResponseSchema>;
export type StandaloneSendCodeResponse = z.infer<typeof standaloneSendCodeResponseSchema>;
export type StandaloneRegisterResponse = z.infer<typeof standaloneRegisterResponseSchema>;
export type StandalonePasskeyBeginResponse = z.infer<typeof standalonePasskeyBeginResponseSchema>;
export type StandaloneOAuthCompleteResponse = z.infer<typeof standaloneOAuthCompleteResponseSchema>;
export type StandalonePublicKeyUsage = z.infer<typeof standalonePublicKeyUsageSchema>;
