import {z} from "zod";
import {siteKeySchema} from "./fleet-id";

export const empty = z.object({});
export const page = <T extends z.ZodTypeAny>(row: T) =>
  z.object({
    items: z.array(row),
    more: z.boolean(),
    pages: z.number().int().nonnegative().optional(),
    total: z.number().int().nonnegative().optional(),
  });
export const id = z.number().int().positive();
export const tokenCount = z.number().int().nonnegative();
export const instant = z.string().datetime({offset: true});
export const named = z.object({id, name: z.string()});

export const platformSpecSchema = z.object({
  id: z.string(),
  label: z.string(),
  short: z.string().optional().default(""),
  color_light: z.string(),
  color_dark: z.string(),
  icon_url: z.string().optional(),
  account_types: z.array(z.string()).optional().default([]),
  allow_account: z.boolean().optional().default(true),
  allow_group: z.boolean().optional().default(true),
});

export type PlatformSpec = z.infer<typeof platformSpecSchema>;

export const devAccountSchema = z.object({
  label: z.string(),
  email: z.string().email(),
  password: z.string(),
}).strict();

export const centerConfigSchema = z.object({
  mode: z.literal("center"),
  site_name: z.string(),
  setup_required: z.boolean(),
  platforms: z.array(platformSpecSchema),
  dev_accounts: z.array(devAccountSchema).optional().default([]),
}).strict();

export const standaloneCaptchaSchema = z.object({
  provider: z.enum(["turnstile", "tencent", "aliyun"]),
  key: z.string(),
  prefix: z.string().optional(),
  region: z.string().optional(),
}).strict();

export const standaloneOAuthSchema = z.object({
  linuxdo: z.boolean(),
  github: z.boolean(),
  google: z.boolean(),
  wechat: z.boolean(),
  dingtalk: z.boolean(),
  oidc: z.boolean(),
  oidc_name: z.string(),
}).strict();

export const standaloneAgreementDocSchema = z.object({
  id: z.string(),
  title: z.string(),
  content_md: z.string(),
}).strict();

export const standaloneAgreementSchema = z.object({
  enabled: z.boolean(),
  mode: z.string(),
  revision: z.string(),
  updated_at: z.string(),
  docs: z.array(standaloneAgreementDocSchema),
}).strict();

export const standaloneFeaturesSchema = z.object({
  payment: z.boolean(),
  payment_balance_disabled: z.boolean(),
  subscription: z.boolean(),
  purchase: z.boolean(),
  purchase_url: z.string(),
  affiliate: z.boolean(),
  available_channels: z.boolean(),
  model_plaza: z.boolean(),
  model_plaza_require_auth: z.boolean(),
  channel_monitor: z.boolean(),
  channel_monitor_mode: z.string(),
  mcp: z.boolean(),
  allow_user_view_error_requests: z.boolean(),
}).strict();

export const standaloneCustomEndpointSchema = z.object({
  name: z.string(),
  endpoint: z.string(),
  description: z.string().optional(),
}).strict();

export const standaloneCustomMenuItemSchema = z.object({
  id: z.string(),
  label: z.string(),
  url: z.string(),
  page_slug: z.string(),
  icon_svg: z.string().optional(),
  visibility: z.string().optional(),
  sort_order: z.number().int(),
  hide_open_button: z.boolean().optional(),
}).strict();

export const standaloneConfigSchema = z.object({
  mode: z.literal("standalone"),
  site_key: siteKeySchema,
  site_name: z.string(),
  site_subtitle: z.string(),
  site_logo: z.string(),
  doc_url: z.string(),
  contact_info: z.string(),
  home_content: z.string(),
  compact_home_enabled: z.boolean(),
  backend_mode_enabled: z.boolean(),
  registration_enabled: z.boolean(),
  email_verify_enabled: z.boolean(),
  invitation_code_enabled: z.boolean(),
  promo_code_enabled: z.boolean(),
  password_reset_enabled: z.boolean(),
  totp_enabled: z.boolean(),
  passkey_enabled: z.boolean(),
  captcha: standaloneCaptchaSchema.nullable(),
  oauth: standaloneOAuthSchema,
  agreement: standaloneAgreementSchema,
  features: standaloneFeaturesSchema,
  api_base_url: z.string(),
  custom_endpoints: z.array(standaloneCustomEndpointSchema),
  custom_menu_items: z.array(standaloneCustomMenuItemSchema),
  platforms: z.array(platformSpecSchema),
}).strict();

export const configSchema = z.discriminatedUnion("mode", [
  centerConfigSchema,
  standaloneConfigSchema,
]);

export const setupSchema = z.object({required: z.boolean()});
export const setupCandidatesSchema = z.object({candidates: z.array(z.object({url: z.string().url(), version: z.string()}))});
export type CenterConfig = z.infer<typeof centerConfigSchema>;
export type StandaloneConfig = z.infer<typeof standaloneConfigSchema>;
export type StandaloneCaptcha = z.infer<typeof standaloneCaptchaSchema>;
export type StandaloneOAuth = z.infer<typeof standaloneOAuthSchema>;
export type StandaloneAgreementDoc = z.infer<typeof standaloneAgreementDocSchema>;
export type StandaloneAgreement = z.infer<typeof standaloneAgreementSchema>;
export type StandaloneFeatures = z.infer<typeof standaloneFeaturesSchema>;
export type StandaloneCustomEndpoint = z.infer<typeof standaloneCustomEndpointSchema>;
export type StandaloneCustomMenuItem = z.infer<typeof standaloneCustomMenuItemSchema>;
export type Config = z.infer<typeof configSchema>;
