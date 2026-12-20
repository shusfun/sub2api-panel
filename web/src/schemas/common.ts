import {z} from "zod";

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

export const configSchema = z.object({
  site_name: z.string(),
  setup_required: z.boolean(),
  platforms: z.array(platformSpecSchema),
  dev_accounts: z.array(z.object({
    label: z.string(),
    email: z.string().email(),
    password: z.string(),
  })),
});

export const setupSchema = z.object({required: z.boolean()});
export const setupCandidatesSchema = z.object({candidates: z.array(z.object({url: z.string().url(), version: z.string()}))});
export type Config = z.infer<typeof configSchema>;
