import type {FleetVersionDistItem} from "@/schemas/fleet-upgrade";
import type {SegmentItem, TelemetryTone} from "@/ui";
import {compareVersions} from "../version";

export type VersionDistStatus = "latest" | "upgradable" | "unsupported" | "unknown";

const STATUS_TONE: Record<VersionDistStatus, TelemetryTone> = {
  latest: "ok",
  upgradable: "accent",
  unsupported: "bad",
  unknown: "neutral",
};

function classifyVersionStatus(
  item: FleetVersionDistItem,
  remoteAvailable: boolean,
  latest: string | null | undefined,
): VersionDistStatus {
  if (!item.supported) return "unsupported";
  if (remoteAvailable && latest) {
    if (item.version === latest) return "latest";
    const cmp = compareVersions(item.version, latest);
    if (cmp === 0) return "latest";
    if (cmp !== null && cmp < 0) return "upgradable";
  }
  return "unknown";
}

/**
 * 按版本状态映射语义色，并在同一状态内按版本顺序分配不同深浅档位，
 * 保证不同版本不撞色且遵循方向 A 单一强调色（accent = 靛蓝）原则。
 */
export function buildVersionDistributionSegments(
  distribution: readonly FleetVersionDistItem[],
  remoteAvailable: boolean,
  latest: string | null | undefined,
): SegmentItem[] {
  const classified = distribution.map(item => ({
    item,
    status: classifyVersionStatus(item, remoteAvailable, latest),
  }));

  const shadeMap = new Map<string, number>();
  const byStatus = new Map<VersionDistStatus, string[]>();
  for (const entry of classified) {
    const bucket = byStatus.get(entry.status) ?? [];
    if (!bucket.includes(entry.item.version)) {
      bucket.push(entry.item.version);
      byStatus.set(entry.status, bucket);
    }
  }
  for (const [status, versions] of byStatus.entries()) {
    versions.sort((a, b) => {
      const cmp = compareVersions(b, a);
      return cmp !== null && cmp !== 0 ? cmp : b.localeCompare(a);
    });
    versions.forEach((version, index) => {
      shadeMap.set(`${status}:${version}`, index);
    });
  }

  return classified.map(({item, status}) => ({
    label: status === "unsupported"
      ? `${item.version}（不支持）`
      : status === "latest"
        ? `${item.version}（最新）`
        : item.version,
    value: item.count,
    tone: STATUS_TONE[status],
    shade: shadeMap.get(`${status}:${item.version}`) ?? 0,
  }));
}
