import {z} from "zod";
import {page} from "./common";

export const operatorRoleSchema = z.enum(["owner", "operator", "viewer", "issuer"]);

export const permissionRuleSchema = z.object({
  role_code: operatorRoleSchema,
  site_id: z.number().int().nonnegative(),
  actions: z.array(z.string()),
});

export const permissionSnapshotSchema = z.object({
  all_actions: z.array(z.string()),
  role_rules: z.record(z.string(), z.array(z.string())),
  effective: z.array(permissionRuleSchema),
});

export const sessionSchema = z.object({
  authenticated: z.literal(true).optional().default(true),
  setup_required: z.boolean().optional().default(false),
  operator_id: z.number().int().positive(),
  email: z.string(),
  display_name: z.string().optional().default(""),
  role_code: operatorRoleSchema,
  admin: z.boolean(),
  csrf: z.string(),
  step_up_enabled: z.boolean().optional().default(true),
  totp_enabled: z.boolean().optional().default(true),
  permissions: permissionSnapshotSchema,
  session_id: z.number().optional().default(0),
  remember: z.boolean().optional().default(false),
  expires_at: z.string().optional().default(""),
  absolute_expires_at: z.string().optional().default(""),
});

export const sessionProbeSchema = z.union([
  z.object({
    authenticated: z.literal(false),
    setup_required: z.boolean().optional().default(false),
  }),
  sessionSchema.extend({authenticated: z.literal(true)}),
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
  site_id: z.number().int().nonnegative(),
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
});

export const auditPageSchema = page(auditEventSchema);

export type OperatorRole = z.infer<typeof operatorRoleSchema>;
export type PermissionSnapshot = z.infer<typeof permissionSnapshotSchema>;
export type SessionInfo = z.infer<typeof sessionSchema>;
export type SessionDevice = z.infer<typeof sessionDeviceSchema>;
export type AuditEvent = z.infer<typeof auditEventSchema>;

/**
 * Evaluates operator permissions using the exact rule table exported by GET /api/session.
 * siteId = 0 represents global/console-level scope; siteId > 0 represents a specific site.
 */
export function canOperator(session: SessionInfo | null | undefined, action: string, siteId = 0): boolean {
  if (!session || siteId < 0 || !action) return false;
  if (session.role_code === "owner") {
    return session.permissions.all_actions.includes(action);
  }
  for (const rule of session.permissions.effective) {
    if (rule.site_id !== 0 && (siteId === 0 || rule.site_id !== siteId)) {
      continue;
    }
    if (rule.actions.includes(action)) {
      return true;
    }
  }
  return false;
}
