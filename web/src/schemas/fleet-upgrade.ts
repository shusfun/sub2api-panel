import {z} from "zod";

const idStr = z.union([z.string(), z.number()]).transform(String);

export const fleetReleaseItemSchema = z.object({
  version: z.string(),
  supported: z.boolean(),
  published_at: z.string(),
});

export const fleetVersionDistItemSchema = z.object({
  version: z.string(),
  count: z.number().int().nonnegative(),
  supported: z.boolean(),
});

export const fleetReleasesResponseSchema = z.object({
  latest: z.string(),
  releases: z.array(fleetReleaseItemSchema),
  distribution: z.array(fleetVersionDistItemSchema),
});

export type FleetReleaseItem = z.infer<typeof fleetReleaseItemSchema>;
export type FleetVersionDistItem = z.infer<typeof fleetVersionDistItemSchema>;
export type FleetReleasesResponse = z.infer<typeof fleetReleasesResponseSchema>;

export const fleetUpgradePlanResponseSchema = z.object({
  plan_id: idStr,
});

export const fleetUpgradeActionResponseSchema = z.object({
  id: idStr.optional(),
  status: z.string().optional(),
  ok: z.boolean().optional(),
});

export const fleetUpgradeWaveSiteSchema = z.object({
  id: idStr,
  name: z.string(),
  status: z.string(),
});

export const fleetUpgradeWaveHealthSchema = z.enum(["pending", "passed", "failed"]);

export const fleetUpgradeWaveSchema = z.object({
  index: z.number().int().nonnegative(),
  sites: z.array(fleetUpgradeWaveSiteSchema),
  health: fleetUpgradeWaveHealthSchema,
});

export const fleetUpgradeDetailSchema = z.object({
  id: idStr,
  version: z.string(),
  status: z.string(),
  waves: z.array(fleetUpgradeWaveSchema),
});

export type FleetUpgradeWave = z.infer<typeof fleetUpgradeWaveSchema>;
export type FleetUpgradeDetail = z.infer<typeof fleetUpgradeDetailSchema>;
