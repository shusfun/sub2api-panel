import {z} from "zod";

export const sessionSchema = z.object({
  authenticated: z.literal(true).optional().default(true),
  admin: z.boolean(),
  csrf: z.string(),
  email: z.string().optional().default(""),
  username: z.string().optional().default(""),
  step_up_enabled: z.boolean().optional().default(false),
  totp_enabled: z.boolean().optional().default(false),
  session_id: z.number().optional().default(0),
  remember: z.boolean().optional().default(false),
  expires_at: z.string().optional().default(""),
  absolute_expires_at: z.string().optional().default(""),
});

export const sessionProbeSchema = z.union([
  z.object({authenticated: z.literal(false)}),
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

export type SessionInfo = z.infer<typeof sessionSchema>;
export type SessionDevice = z.infer<typeof sessionDeviceSchema>;
