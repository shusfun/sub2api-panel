import type {FleetSiteItem} from "@/schemas/fleet-sites";
import type {FleetUpgradeDetail} from "@/schemas/fleet-upgrade";
import {describeMissingUpgradeReason, hasMissingUpgradeCapability} from "../gate-capabilities";
import {Badge, Button, EmptyState, Select} from "@/ui";

export type PlannedWave = {
  label: string;
  sites: FleetSiteItem[];
};

export function buildDefaultWaves(
  sites: readonly FleetSiteItem[],
  batchSize: number,
  targetVersion?: string,
  compareFn?: (a: string, b: string) => -1 | 0 | 1 | null,
): PlannedWave[] {
  const upgradable = sites.filter(s => {
    if (!s.supported) return false;
    if (hasMissingUpgradeCapability(s.gate.missing_capabilities)) return false;
    if (targetVersion && compareFn) {
      const cmp = compareFn(s.version, targetVersion);
      return cmp !== null && cmp < 0;
    }
    return s.upgrade_available === true;
  });
  if (!upgradable.length) return [];
  const size = Math.max(1, batchSize);
  const waves: PlannedWave[] = [{label: "灰度", sites: [upgradable[0]]}];
  const rest = upgradable.slice(1);
  for (let i = 0; i < rest.length; i += size) {
    waves.push({
      label: `第 ${waves.length} 批`,
      sites: rest.slice(i, i + size),
    });
  }
  return waves;
}

export function UpgradeWavesPlanner({
  waves,
  sites,
  remoteAvailable,
  batchSize,
  canUpgrade,
  onBatchSizeChange,
  onMoveSiteToGray,
  onRemoveSite,
}: {
  waves: readonly PlannedWave[];
  sites?: readonly FleetSiteItem[];
  remoteAvailable?: boolean;
  batchSize: number;
  canUpgrade: boolean;
  onBatchSizeChange: (next: number) => void;
  onMoveSiteToGray: (siteId: string) => void;
  onRemoveSite: (siteId: string) => void;
}) {
  if (remoteAvailable === false) {
    return (
      <div className="fleet-card fleet-card-pad">
        <div className="fleet-sec-head">
          <strong>当前站点版本</strong>
          <span className="fleet-spacer" />
          <span className="muted">候选目标版本：未知</span>
        </div>
        {sites && sites.length > 0 ? (
          <div className="fleet-wave-pills">
            {sites.map(site => (
              <span key={site.site_key} className="fleet-wave-pill-item">
                <Badge variant="soft" tone={site.supported ? "neutral" : "bad"}>
                  {site.name} · {site.version || "未知"}{site.supported ? "" : "（不支持）"}
                </Badge>
              </span>
            ))}
          </div>
        ) : (
          <EmptyState title="暂无站点" description="远端发布信息暂时不可用，恢复后可编排升级批次。" />
        )}
      </div>
    );
  }
  const blockedSites = (sites ?? []).filter(s => s.supported && hasMissingUpgradeCapability(s.gate.missing_capabilities));
  if (!waves.length) {
    return (
      <div className="fleet-card fleet-card-pad">
        <EmptyState title="当前没有可升级的受支持站点" description="不支持的旧版本或缺少升级能力的站点需先处理后再接入升级计划。" />
        {blockedSites.length > 0 && (
          <div className="fleet-drawer-stack">
            {blockedSites.map(site => (
              <div key={site.site_key} className="fleet-inline-actions">
                <Badge variant="soft" tone="warn">{site.name}</Badge>
                <span className="muted">无法升级：{describeMissingUpgradeReason(site.gate.missing_capabilities)}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="fleet-card fleet-card-flush">
      <div className="fleet-wave-toolbar">
        <span className="muted">每批站点数量</span>
        <Select
          aria-label="每批站点数量"
          disabled={!canUpgrade}
          value={String(batchSize)}
          onChange={e => onBatchSizeChange(Number(e.target.value) || 6)}
        >
          <option value="2">每批 2 个</option>
          <option value="4">每批 4 个</option>
          <option value="6">每批 6 个</option>
          <option value="10">每批 10 个</option>
        </Select>
      </div>
      {waves.map((wave, idx) => (
        <div key={wave.label} className="fleet-wave">
          <div>
            <strong>{wave.label}</strong>
            <div className="fleet-cell-sub weir-digits">{wave.sites.length} 个站点</div>
          </div>
          <div className="fleet-wave-pills">
            {wave.sites.map(site => (
              <span key={site.site_key} className="fleet-wave-pill-item">
                <Badge variant="soft" tone="neutral">{site.name}</Badge>
                {canUpgrade && idx > 0 && (
                  <Button size="xs" variant="ghost" onClick={() => onMoveSiteToGray(site.site_key)}>
                    设为灰度
                  </Button>
                )}
                {canUpgrade && (
                  <Button size="xs" variant="ghost" onClick={() => onRemoveSite(site.site_key)}>
                    移出
                  </Button>
                )}
              </span>
            ))}
          </div>
          <div>
            <span className="muted">待开始</span>
          </div>
        </div>
      ))}
      {blockedSites.length > 0 && (
        <div className="fleet-wave">
          <div>
            <strong>已拦截</strong>
            <div className="fleet-cell-sub weir-digits">{blockedSites.length} 个站点</div>
          </div>
          <div className="fleet-drawer-stack">
            {blockedSites.map(site => (
              <div key={site.site_key} className="fleet-inline-actions">
                <Badge variant="soft" tone="warn">{site.name}</Badge>
                <span className="muted">无法升级：{describeMissingUpgradeReason(site.gate.missing_capabilities)}</span>
              </div>
            ))}
          </div>
          <div>
            <span className="muted">缺少升级能力</span>
          </div>
        </div>
      )}
    </div>
  );
}

const HEALTH_BADGE: Record<FleetUpgradeDetail["waves"][number]["health"], {label: string; tone: "neutral" | "ok" | "bad"}> = {
  pending: {label: "待检查", tone: "neutral"},
  passed: {label: "健康检查通过", tone: "ok"},
  failed: {label: "健康检查未通过", tone: "bad"},
};

export function UpgradeWavesStatus({detail}: {detail: FleetUpgradeDetail}) {
  return (
    <div className="fleet-card fleet-card-flush">
      {detail.waves.map(wave => {
        const health = HEALTH_BADGE[wave.health];
        const doneCount = wave.sites.filter(s => s.status === "succeeded" || s.status === "completed").length;
        return (
          <div key={wave.index} className="fleet-wave">
            <div>
              <strong>{wave.index === 0 ? "灰度" : `第 ${wave.index} 批`}</strong>
              <div className="fleet-cell-sub weir-digits">
                {doneCount} / {wave.sites.length} 完成
              </div>
            </div>
            <div className="fleet-wave-pills">
              {wave.sites.slice(0, 8).map(site => (
                <Badge
                  key={site.site_key}
                  variant="soft"
                  tone={site.status === "failed" ? "bad" : site.status === "succeeded" || site.status === "completed" ? "ok" : site.status === "running" ? "info" : "neutral"}
                >
                  {site.name}
                </Badge>
              ))}
              {wave.sites.length > 8 && (
                <Badge variant="soft" tone="neutral">+{wave.sites.length - 8}</Badge>
              )}
            </div>
            <div>
              <Badge variant="soft" tone={health.tone}>{health.label}</Badge>
            </div>
          </div>
        );
      })}
    </div>
  );
}
