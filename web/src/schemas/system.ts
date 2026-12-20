import {z} from "zod";

export const builtinPluginSettingSchema = z.object({
  key: z.string(),
  title: z.string(),
  description: z.string().optional(),
  kind: z.enum(["bool", "int", "string"]),
  default: z.unknown(),
  min: z.number().optional(),
  max: z.number().optional(),
  enum: z.array(z.string()).optional(),
});

export const builtinPluginStateSchema = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  category: z.string(),
  enabled: z.boolean(),
  status: z.enum(["off", "active", "failed"]),
  reason: z.string().optional(),
  settings: z.array(builtinPluginSettingSchema),
  config: z.record(z.string(), z.unknown()),
});

export const adminPluginsBundleSchema = z.object({
  builtin: z.array(builtinPluginStateSchema),
  upstream_enabled: z.boolean(),
});
