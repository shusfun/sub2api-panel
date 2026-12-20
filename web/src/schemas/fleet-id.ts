import {z} from "zod";

// Keep in exact sync with internal/platform/paging.go:IsFleetSegmentID.
export const fleetSegmentID = /^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$/;
export const fleetObjectID = /^[1-9][0-9]{0,18}$/;

export const fleetSegmentIdSchema = z.string().regex(fleetSegmentID, "无效的标识符格式");
export const siteKeySchema = fleetSegmentIdSchema;
export const fleetObjectIdSchema = z.string().regex(fleetObjectID, "无效的对象 ID 格式");

export type SiteKey = z.infer<typeof siteKeySchema>;
export type FleetObjectId = z.infer<typeof fleetObjectIdSchema>;
