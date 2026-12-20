import {z} from "zod";
import {page} from "./common";
import {fleetObjectIdSchema, fleetSegmentID, siteKeySchema} from "./fleet-id";

export const deployModeSchema = z.enum(["center", "standalone"]);
export const operatorRoleSchema = z.enum(["owner", "operator", "viewer", "issuer"]);
export const officialRoleSchema = z.enum(["admin", "user"]);

/**
 * site_key === "" represents global/all-sites scope (matching backend OperatorGrant.SiteID == 0);
 * a non-empty site_key represents a specific site and matches siteKeySchema.
 */
export const permissionRuleScopeSchema = z.union([z.literal(""), siteKeySchema]);

export const permissionRuleSchema = z.object({
  role_code: operatorRoleSchema,
  site_key: permissionRuleScopeSchema,
  actions: z.array(z.string()),
}).strict();

export const permissionSnapshotSchema = z.object({
  all_actions: z.array(z.string()),
  role_rules: z.record(z.string(), z.array(z.string())),
  effective: z.array(permissionRuleSchema),
}).strict();

export const centerSessionSchema = z.object({
  mode: z.literal("center"),
  authenticated: z.literal(true).optional().default(true),
  setup_required: z.boolean().optional().default(false),
  operator_id: z.number().int().positive(),
  email: z.string(),
  display_name: z.string().optional().default(""),
  role_code: operatorRoleSchema,
  admin: z.boolean(),
  csrf: z.string(),
  step_up_enabled: z.boolean(),
  totp_enabled: z.boolean(),
  permissions: permissionSnapshotSchema,
  session_id: z.number().optional().default(0),
  remember: z.boolean().optional().default(false),
  expires_at: z.string().optional().default(""),
  absolute_expires_at: z.string().optional().default(""),
}).strict();

export const standaloneSessionSchema = z.object({
  mode: z.literal("standalone"),
  authenticated: z.literal(true),
  official_role: officialRoleSchema,
  site_key: siteKeySchema,
  user_id: fleetObjectIdSchema,
  email: z.string(),
  username: z.string(),
  display_name: z.string(),
  balance_micros: z.number().int().safe(),
  csrf: z.string(),
  totp_enabled: z.boolean(),
  step_up_enabled: z.boolean(),
  permissions: permissionSnapshotSchema,
  expires_at: z.string(),
  absolute_expires_at: z.string(),
}).strict();

export const sessionSchema = z.discriminatedUnion("mode", [
  centerSessionSchema,
  standaloneSessionSchema,
]);

export const centerSessionUnauthSchema = z.object({
  authenticated: z.literal(false),
  mode: z.literal("center"),
  setup_required: z.boolean().optional().default(false),
}).strict();

export const standaloneSessionUnauthSchema = z.object({
  authenticated: z.literal(false),
  mode: z.literal("standalone"),
}).strict();

export const sessionProbeSchema = z.union([
  centerSessionUnauthSchema,
  standaloneSessionUnauthSchema,
  centerSessionSchema.extend({authenticated: z.literal(true)}).strict(),
  standaloneSessionSchema,
]);

export const sessionDeviceSchema = z.object({
  id: z.number(),
  device_label: z.string(),
  ip: z.string().default(""),
  remember: z.boolean().default(false),
  current: z.boolean().default(false),
  created_at: z.string(),
  last_seen_at: z.string(),
  expires_at: z.string(),
  absolute_expires_at: z.string(),
});

export const sessionDevicesSchema = z.object({
  items: z.array(sessionDeviceSchema),
});

export const auditEventSchema = z.object({
  id: z.number().int().positive(),
  operator_id: z.number().int().nonnegative(),
  operator_email: z.string(),
  role_code: z.string(),
  action: z.string(),
  site_key: permissionRuleScopeSchema,
  target_type: z.string(),
  target_key: z.string(),
  result: z.enum(["success", "denied", "error"]),
  status_code: z.number().int(),
  request_id: z.string(),
  ip: z.string(),
  method: z.string(),
  path: z.string(),
  reason: z.string().optional().default(""),
  created_at: z.string(),
}).strict();

export const auditPageSchema = page(auditEventSchema);

export const standaloneChallenge2FASchema = z.object({
  requires_2fa: z.literal(true),
  challenge_id: z.string().min(1),
  user_email_masked: z.string(),
}).strict();

export const standaloneOAuthProviderSchema = z.enum([
  "linuxdo",
  "github",
  "google",
  "wechat",
  "dingtalk",
  "oidc",
]);

export const standaloneChallengeEmailSchema = z.object({
  requires_email: z.literal(true),
  challenge_id: z.string().min(1),
}).strict();

export const standaloneChallengeBindSchema = z.object({
  requires_bind: z.literal(true),
  challenge_id: z.string().min(1),
  email: z.string().optional(),
}).strict();

export const standaloneLoginResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneChallenge2FASchema,
]);

export const standaloneLogin2FAResponseSchema = standaloneSessionSchema;

export const standaloneOAuthCompleteResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneChallenge2FASchema,
  standaloneChallengeEmailSchema,
]);

export const standaloneOAuthCompleteEmailResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneChallenge2FASchema,
  standaloneChallengeBindSchema,
]);

export const standaloneKeyUsageTotalsSchema = z.object({
  requests: z.number().int().nonnegative(),
  input_tokens: z.number().int().nonnegative(),
  output_tokens: z.number().int().nonnegative(),
  total_tokens: z.number().int().nonnegative(),
  actual_cost_micros: z.number().int().safe(),
}).strict();

export const standaloneKeyUsageRateLimitSchema = z.object({
  window: z.string(),
  limit_micros: z.number().int().safe(),
  used_micros: z.number().int().safe(),
  remaining_micros: z.number().int().safe(),
  reset_at: z.string().optional(),
}).strict();

export const standaloneKeyUsageDailySchema = z.object({
  date: z.string(),
  requests: z.number().int().nonnegative(),
  total_tokens: z.number().int().nonnegative(),
  actual_cost_micros: z.number().int().safe(),
}).strict();

export const standaloneKeyUsageModelSchema = z.object({
  model: z.string(),
  requests: z.number().int().nonnegative(),
  total_tokens: z.number().int().nonnegative(),
  actual_cost_micros: z.number().int().safe(),
}).strict();

export const standalonePublicKeyUsageSchema = z.object({
  mode: z.enum(["quota_limited", "unrestricted"]),
  is_valid: z.boolean(),
  status: z.string().optional(),
  plan_name: z.string().optional(),
  balance_micros: z.number().int().safe().optional(),
  limit_micros: z.number().int().safe().optional(),
  used_micros: z.number().int().safe().optional(),
  remaining_micros: z.number().int().safe().optional(),
  expires_at: z.string().optional(),
  today: standaloneKeyUsageTotalsSchema.optional(),
  total: standaloneKeyUsageTotalsSchema.optional(),
  rate_limits: z.array(standaloneKeyUsageRateLimitSchema).optional(),
  daily_usage: z.array(standaloneKeyUsageDailySchema).optional(),
  model_stats: z.array(standaloneKeyUsageModelSchema).optional(),
}).strict();

export const standaloneRegisterPendingSchema = z.object({
  ok: z.literal(true),
  requires_login: z.literal(true),
}).strict();

export const standaloneRegisterResponseSchema = z.union([
  standaloneSessionSchema,
  standaloneRegisterPendingSchema,
]);

export const standaloneSendCodeResponseSchema = z.object({
  ok: z.literal(true),
  cooldown_seconds: z.number().int().nonnegative(),
}).strict();

export const standaloneOKResponseSchema = z.object({
  ok: z.literal(true),
}).strict();

export const standalonePasskeyBeginResponseSchema = z.object({
  challenge_id: z.string().min(1),
  options: z.record(z.string(), z.unknown()),
}).strict();

export const standaloneAuthErrorCodeSchema = z.enum([
  "invalid_credentials",
  "captcha_required",
  "captcha_invalid",
  "totp_invalid",
  "challenge_expired",
  "account_disabled",
  "email_not_verified",
  "registration_disabled",
  "email_taken",
  "verify_code_invalid",
  "invitation_code_invalid",
  "promo_code_invalid",
  "password_reset_disabled",
  "reset_token_invalid",
  "passkey_disabled",
  "passkey_failed",
  "oauth_disabled",
  "oauth_failed",
  "rate_limited",
  "official_unavailable",
  "sign_in_required",
  "csrf_invalid",
  "not_found",
  "invalid_request",
]);

export const standaloneAuthErrorSchema = z.object({
  code: standaloneAuthErrorCodeSchema,
  hint: z.string(),
  request_id: z.string(),
  fields: z.record(z.string(), z.string()).optional(),
}).strict();

export type StandaloneOAuthProvider = z.infer<typeof standaloneOAuthProviderSchema>;
export type StandaloneChallenge2FA = z.infer<typeof standaloneChallenge2FASchema>;
export type StandaloneChallengeEmail = z.infer<typeof standaloneChallengeEmailSchema>;
export type StandaloneChallengeBind = z.infer<typeof standaloneChallengeBindSchema>;
export type StandaloneLoginResponse = z.infer<typeof standaloneLoginResponseSchema>;
export type StandaloneOAuthCompleteResponse = z.infer<typeof standaloneOAuthCompleteResponseSchema>;
export type StandaloneOAuthCompleteEmailResponse = z.infer<typeof standaloneOAuthCompleteEmailResponseSchema>;
export type StandalonePublicKeyUsage = z.infer<typeof standalonePublicKeyUsageSchema>;
export type StandaloneRegisterResponse = z.infer<typeof standaloneRegisterResponseSchema>;
export type StandaloneSendCodeResponse = z.infer<typeof standaloneSendCodeResponseSchema>;
export type StandalonePasskeyBeginResponse = z.infer<typeof standalonePasskeyBeginResponseSchema>;
export type StandaloneAuthErrorCode = z.infer<typeof standaloneAuthErrorCodeSchema>;
export type StandaloneAuthError = z.infer<typeof standaloneAuthErrorSchema>;

export type DeployMode = z.infer<typeof deployModeSchema>;
export type OperatorRole = z.infer<typeof operatorRoleSchema>;
export type OfficialRole = z.infer<typeof officialRoleSchema>;
export type PermissionSnapshot = z.infer<typeof permissionSnapshotSchema>;
export type CenterSessionInfo = z.infer<typeof centerSessionSchema>;
export type StandaloneSessionInfo = z.infer<typeof standaloneSessionSchema>;
export type SessionInfo = z.infer<typeof sessionSchema>;
export type SessionProbe = z.infer<typeof sessionProbeSchema>;
export type SessionDevice = z.infer<typeof sessionDeviceSchema>;
export type AuditEvent = z.infer<typeof auditEventSchema>;

/**
 * Evaluates operator permissions using the exact rule snapshot exported by GET /api/session.
 * siteKey === "" represents global/console-level scope (matching backend siteID == 0);
 * a valid non-empty siteKey represents a specific site.
 *
 * Equivalent to backend platform.CheckAccess(op, action, siteID):
 * - Missing session, empty/unknown action, or invalid siteKey are always denied.
 * - Inactive/disabled operators and unknown roles have empty effective rules and are denied.
 * - Active owner receives a global (site_key === "") rule covering all_actions.
 * - Global rules (site_key === "") match global and any valid siteKey.
 * - Site-scoped rules match only that exact siteKey (never global "").
 */
export function canOperatorAt(
  session: SessionInfo | null | undefined,
  action: string,
  siteKey: string,
): boolean {
  if (!session || typeof action !== "string" || !action || typeof siteKey !== "string") {
    return false;
  }
  if (siteKey !== "" && !fleetSegmentID.test(siteKey)) {
    return false;
  }
  const perms = session.permissions;
  if (!perms || !Array.isArray(perms.all_actions) || !perms.all_actions.includes(action)) {
    return false;
  }
  if (!Array.isArray(perms.effective) || !perms.role_rules) {
    return false;
  }
  for (const rule of perms.effective) {
    if (!rule || typeof rule.site_key !== "string" || !Array.isArray(rule.actions)) {
      continue;
    }
    if (rule.site_key !== "" && !fleetSegmentID.test(rule.site_key)) {
      continue;
    }
    if (!Object.prototype.hasOwnProperty.call(perms.role_rules, rule.role_code)) {
      continue;
    }
    if (rule.site_key !== "" && (siteKey === "" || rule.site_key !== siteKey)) {
      continue;
    }
    if (rule.actions.includes(action)) {
      return true;
    }
  }
  return false;
}

/**
 * Returns true iff the operator may perform action on at least one site (or globally).
 * Equivalent to backend platform.CanAny(op, action).
 */
export function canOperatorAny(
  session: SessionInfo | null | undefined,
  action: string,
): boolean {
  if (!session || typeof action !== "string" || !action) {
    return false;
  }
  const perms = session.permissions;
  if (!perms || !Array.isArray(perms.all_actions) || !perms.all_actions.includes(action)) {
    return false;
  }
  if (!Array.isArray(perms.effective) || !perms.role_rules) {
    return false;
  }
  for (const rule of perms.effective) {
    if (!rule || typeof rule.site_key !== "string" || !Array.isArray(rule.actions)) {
      continue;
    }
    if (rule.site_key !== "" && !fleetSegmentID.test(rule.site_key)) {
      continue;
    }
    if (!Object.prototype.hasOwnProperty.call(perms.role_rules, rule.role_code)) {
      continue;
    }
    if (rule.actions.includes(action)) {
      return true;
    }
  }
  return false;
}
