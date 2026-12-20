import {z} from "zod";
import {fleetSegmentIdSchema, siteKeySchema} from "./fleet-id";

export const fleetReleaseItemSchema = z.object({
  version: z.string(),
  supported: z.boolean(),
  published_at: z.string(),
}).strict();

export const fleetVersionDistItemSchema = z.object({
  version: z.string(),
  count: z.number().int().nonnegative(),
  supported: z.boolean(),
}).strict();

export const fleetRemoteStatusSchema = z.enum(["ok", "unavailable"]);
export type FleetRemoteStatus = z.infer<typeof fleetRemoteStatusSchema>;

export const fleetReleasesResponseSchema = z.object({
  latest: z.string().nullable(),
  remote_status: fleetRemoteStatusSchema,
  releases: z.array(fleetReleaseItemSchema),
  distribution: z.array(fleetVersionDistItemSchema),
}).strict();

export type FleetReleaseItem = z.infer<typeof fleetReleaseItemSchema>;
export type FleetVersionDistItem = z.infer<typeof fleetVersionDistItemSchema>;
export type FleetReleasesResponse = z.infer<typeof fleetReleasesResponseSchema>;

export const fleetUpgradePlanResponseSchema = z.object({
  plan_id: fleetSegmentIdSchema,
}).strict();

export const fleetUpgradeActionResponseSchema = z.object({
  ok: z.boolean(),
}).strict();

export const fleetUpgradeSummarySchema = z.object({
  id: fleetSegmentIdSchema,
  version: z.string(),
  status: z.string(),
  current_wave: z.number().int().nonnegative(),
  created_at: z.number().int(),
}).strict();

export const fleetUpgradeListResponseSchema = z.object({
  items: z.array(fleetUpgradeSummarySchema),
}).strict();

export const fleetUpgradeWaveSiteSchema = z.object({
  site_key: siteKeySchema,
  name: z.string(),
  status: z.string(),
}).strict();

export const fleetUpgradeWaveHealthSchema = z.enum(["pending", "passed", "failed"]);

export const fleetUpgradeWaveSchema = z.object({
  index: z.number().int().nonnegative(),
  sites: z.array(fleetUpgradeWaveSiteSchema),
  health: fleetUpgradeWaveHealthSchema,
}).strict();

export const fleetUpgradeDetailSchema = z.object({
  id: fleetSegmentIdSchema,
  version: z.string(),
  status: z.string(),
  pause_reason: z.string().optional(),
  waves: z.array(fleetUpgradeWaveSchema),
}).strict();

export type FleetUpgradeSummary = z.infer<typeof fleetUpgradeSummarySchema>;
export type FleetUpgradeWave = z.infer<typeof fleetUpgradeWaveSchema>;
export type FleetUpgradeDetail = z.infer<typeof fleetUpgradeDetailSchema>;
