import {useEffect, useMemo, useState} from "react";
import {api} from "@/lib/http";
import {useAction, useResource} from "@/lib/requests";
import {type CenterSessionInfo} from "@/schemas";
import {canActionAt} from "@/app/page-permissions";
import {fleetSitesResponseSchema} from "@/schemas/fleet-sites";
import {
  fleetReleasesResponseSchema, fleetUpgradeActionResponseSchema,
  fleetUpgradeDetailSchema, fleetUpgradePlanResponseSchema,
} from "@/schemas/fleet-upgrade";
import {
  Badge, Button, ErrorLine, Feedback, RefreshButton, SegmentBar,
  Select, StepUpDialog, toast, type SegmentItem, type SiteScope,
} from "@/ui";
import {
  buildFleetApiUrl, FleetPageHeader, FleetSectionHead, scopeQueryEntries,
} from "../shared";
import {describeMissingUpgradeReason, hasMissingUpgradeCapability} from "../gate-capabilities";
import {compareVersions} from "../version";
import {
  buildDefaultWaves, UpgradeWavesPlanner, UpgradeWavesStatus,
  type PlannedWave,
} from "./upgrade-waves";
import {buildVersionDistributionSegments} from "./version-distribution";

const TERMINAL_UPGRADE_STATUSES = new Set(["completed", "succeeded", "failed", "rolled_back", "cancelled"]);
type UpgradeOpKind = "start" | "pause" | "resume";

export function UpgradePage({
  session,
  scope,
  params,
}: {
  session: CenterSessionInfo;
  scope: SiteScope;
  params: URLSearchParams;
}) {
  const [selectedVersion, setSelectedVersion] = useState("");
  const [batchSize, setBatchSize] = useState(6);
  const [excludedIds, setExcludedIds] = useState<string[]>([]);
  const [graySiteId, setGraySiteId] = useState<string | undefined>(() => params.get("site") ?? undefined);
  const [activeUpgradeId, setActiveUpgradeId] = useState<string>();
  const [pendingOp, setPendingOp] = useState<UpgradeOpKind>();
  const [revision, setRevision] = useState(0);
  const [detailRevision, setDetailRevision] = useState(0);

  const action = useAction();
  const canUpgrade = canActionAt(session, "upgrade.execute", "");

  const releasesRes = useResource(() => api("/fleet/upgrades/releases", fleetReleasesResponseSchema), "fleet-upgrades-releases", true, revision);
  const sitesPath = useMemo(
    () => buildFleetApiUrl("/fleet/sites", {filter: "all", ...scopeQueryEntries(scope)}),
    [scope],
  );
  const sitesRes = useResource(() => api(sitesPath, fleetSitesResponseSchema), sitesPath, true, revision);
  const detailRes = useResource(
    () => api(`/fleet/upgrades/${encodeURIComponent(activeUpgradeId!)}`, fleetUpgradeDetailSchema),
    `fleet-upgrade:${activeUpgradeId ?? ""}`,
    Boolean(activeUpgradeId),
    detailRevision,
  );

  const releasesData = releasesRes?.value;
  const remoteAvailable = Boolean(releasesData && releasesData.remote_status === "ok" && releasesData.latest);
  const remoteUnavailable = Boolean(
    (releasesData && (releasesData.remote_status === "unavailable" || !releasesData.latest)) ||
    (!releasesData && releasesRes?.error),
  );
  const supportedReleases = useMemo(
    () => (remoteAvailable ? (releasesData?.releases ?? []).filter(r => r.supported) : []),
    [remoteAvailable, releasesData?.releases],
  );
  const targetVersion = remoteAvailable
    ? (selectedVersion || (supportedReleases.find(r => r.version === releasesData?.latest)?.version ?? supportedReleases[0]?.version ?? ""))
    : "";

  const upgradeDetail = detailRes?.value;
  const isRunning = Boolean(activeUpgradeId && upgradeDetail && upgradeDetail.status === "running");

  useEffect(() => {
    if (!isRunning) return;
    const timer = window.setTimeout(() => setDetailRevision(r => r + 1), 3000);
    return () => window.clearTimeout(timer);
  }, [detailRevision, isRunning]);

  const allSites = sitesRes?.value?.items ?? [];
  const plannedWaves = useMemo<PlannedWave[]>(() => {
    if (!remoteAvailable || !targetVersion) return [];
    const excluded = new Set(excludedIds);
    const candidates = allSites.filter(s => !excluded.has(s.site_key));
    if (!graySiteId) return buildDefaultWaves(candidates, batchSize, targetVersion, compareVersions);
    const ordered = [...candidates].sort((a, b) => (a.site_key === graySiteId ? -1 : b.site_key === graySiteId ? 1 : 0));
    return buildDefaultWaves(ordered, batchSize, targetVersion, compareVersions);
  }, [allSites, batchSize, excludedIds, graySiteId, remoteAvailable, targetVersion]);

  const distribution = releasesData?.distribution ?? [];
  const totalDistributed = distribution.reduce((sum, item) => sum + item.count, 0);
  const distSegments = useMemo<SegmentItem[]>(
    () => buildVersionDistributionSegments(distribution, remoteAvailable, releasesData?.latest),
    [distribution, releasesData?.latest, remoteAvailable],
  );

  const unsupportedSitesCount = distribution.filter(d => !d.supported).reduce((sum, d) => sum + d.count, 0);
  const blockedGraySite = useMemo(() => {
    if (!graySiteId) return undefined;
    const match = allSites.find(s => s.site_key === graySiteId);
    if (!match || !hasMissingUpgradeCapability(match.gate.missing_capabilities)) return undefined;
    return match;
  }, [allSites, graySiteId]);
  const upgradableCount = remoteAvailable && targetVersion
    ? allSites.filter(s => {
        if (!s.supported) return false;
        if (hasMissingUpgradeCapability(s.gate.missing_capabilities)) return false;
        const cmp = compareVersions(s.version, targetVersion);
        return cmp !== null && cmp < 0;
      }).length
    : 0;

  const confirmUpgradeAction = ({totp}: {totp: string}) => {
    if (!pendingOp) return;
    void action.run(async () => {
      if (pendingOp === "start" && !activeUpgradeId) {
        if (!targetVersion) throw new Error("请选择一个受支持的目标版本");
        if (!plannedWaves.length) throw new Error("当前没有可升级的站点");
        const plan = await api("/fleet/upgrades/plan", fleetUpgradePlanResponseSchema, "POST", {
          version: targetVersion,
          waves: plannedWaves.map(w => w.sites.map(s => s.site_key)),
        });
        await api(`/fleet/upgrades/${encodeURIComponent(plan.plan_id)}/start`, fleetUpgradeActionResponseSchema, "POST", {totp});
        setActiveUpgradeId(plan.plan_id);
        setPendingOp(undefined);
        setDetailRevision(r => r + 1);
        toast(`已启动 ${targetVersion} 灰度升级`);
        return;
      }
      if (!activeUpgradeId) return;
      await api(`/fleet/upgrades/${encodeURIComponent(activeUpgradeId)}/${pendingOp}`, fleetUpgradeActionResponseSchema, "POST", {totp});
      setPendingOp(undefined);
      setDetailRevision(r => r + 1);
      toast(pendingOp === "pause" ? "已暂停升级计划" : pendingOp === "resume" ? "已继续升级计划" : "已开始升级");
    });
  };

  const opLabel = pendingOp === "pause" ? "暂停升级" : pendingOp === "resume" ? "继续升级" : "开始升级";

  return (
    <div className="fleet-page">
      <FleetPageHeader
        title="升级"
        summary={
          releasesData ? (
            remoteAvailable ? (
              <>
                Sub2API 最新版本 <strong className="code-mono">{releasesData.latest}</strong> ·{" "}
                <strong className="weir-digits">{upgradableCount}</strong> 个站点可升级
                {unsupportedSitesCount > 0 ? (
                  <> · <strong className="fleet-tone-bad weir-digits">{unsupportedSitesCount} 个站点版本不在支持列表</strong></>
                ) : " · 已通过 Gate 读库兼容检查"}
              </>
            ) : (
              <>
                Sub2API 最新版本 <strong>未知</strong> ·{" "}
                <strong className="weir-digits">{totalDistributed}</strong> 个站点
                {unsupportedSitesCount > 0 ? (
                  <> · <strong className="fleet-tone-bad weir-digits">{unsupportedSitesCount} 个站点版本不在支持列表</strong></>
                ) : null}
              </>
            )
          ) : remoteUnavailable ? (
            <>Sub2API 最新版本 <strong>未知</strong> · 暂无法获取远端发布列表</>
          ) : "查看版本分布并编排灰度与分批升级。"
        }
        actions={
          <div className="fleet-inline-actions">
            {supportedReleases.length > 0 && !activeUpgradeId && (
              <Select
                aria-label="选择目标版本"
                value={targetVersion}
                onChange={e => setSelectedVersion(e.target.value)}
              >
                {supportedReleases.map(rel => (
                  <option key={rel.version} value={rel.version}>
                    目标 {rel.version}
                  </option>
                ))}
              </Select>
            )}
            <RefreshButton
              busy={Boolean(releasesRes?.loading || sitesRes?.loading || detailRes?.loading)}
              onClick={() => {
                setRevision(r => r + 1);
                if (activeUpgradeId) setDetailRevision(r => r + 1);
              }}
            />
          </div>
        }
      />

      <ErrorLine value={sitesRes?.error || detailRes?.error || action.error} />
      {blockedGraySite && (
        <Feedback>
          站点「{blockedGraySite.name}」无法升级：{describeMissingUpgradeReason(blockedGraySite.gate.missing_capabilities)}，已拦截加入升级计划。
        </Feedback>
      )}

      <div className="fleet-card fleet-card-pad">
        <div className="fleet-sec-head">
          <strong>版本分布</strong>
          <span className="fleet-spacer" />
          <span className="muted weir-digits">{totalDistributed} 个站点</span>
        </div>
        <SegmentBar segments={distSegments} showLegend />
        {remoteUnavailable && (
          <Feedback>远端发布信息暂时不可用，最新版本未知，当前仅展示本地站点版本分布；稍后可点击刷新重试。</Feedback>
        )}
      </div>

      <section className="fleet-section">
        <FleetSectionHead
          title="升级计划"
          hint="先灰度，再分批；任一批健康检查不过即自动暂停"
          actions={
            canUpgrade ? (
              <div className="fleet-inline-actions">
                {activeUpgradeId && upgradeDetail && TERMINAL_UPGRADE_STATUSES.has(upgradeDetail.status) && (
                  <Button variant="outline" onClick={() => setActiveUpgradeId(undefined)}>
                    新建计划
                  </Button>
                )}
                {upgradeDetail?.status === "running" && (
                  <Button variant="outline" onClick={() => setPendingOp("pause")}>暂停</Button>
                )}
                {upgradeDetail?.status === "paused" && (
                  <Button onClick={() => setPendingOp("resume")}>继续升级</Button>
                )}
                {(!activeUpgradeId || upgradeDetail?.status === "pending") && (
                  <Button disabled={!targetVersion || !plannedWaves.length} onClick={() => setPendingOp("start")}>
                    开始升级
                  </Button>
                )}
              </div>
            ) : (
              <Badge variant="soft" tone="neutral">只读查看</Badge>
            )
          }
        />

        {upgradeDetail ? (
          <UpgradeWavesStatus detail={upgradeDetail} />
        ) : (
          <UpgradeWavesPlanner
            waves={plannedWaves}
            sites={allSites}
            remoteAvailable={remoteUnavailable ? false : remoteAvailable ? true : undefined}
            batchSize={batchSize}
            canUpgrade={canUpgrade}
            onBatchSizeChange={setBatchSize}
            onMoveSiteToGray={setGraySiteId}
            onRemoveSite={id => setExcludedIds(prev => (prev.includes(id) ? prev : [...prev, id]))}
          />
        )}

        <Feedback>
          健康检查：升级后 10 分钟内网关错误率不高于升级前 +1%，P95 延迟不升高 20% 以上，真实测试请求成功。每个站点升级前自动备份数据库，失败时回滚。
        </Feedback>
      </section>

      <StepUpDialog
        open={Boolean(pendingOp)}
        description={
          pendingOp === "start"
            ? `目标版本 ${targetVersion}，共 ${plannedWaves.length} 个批次。`
            : `对升级计划执行「${opLabel}」操作。`
        }
        actionLabel={opLabel}
        busy={action.busy}
        error={action.error}
        fieldErrors={action.fieldErrors}
        onClose={() => { setPendingOp(undefined); action.clearError(); }}
        onConfirm={confirmUpgradeAction}
      />
    </div>
  );
}
