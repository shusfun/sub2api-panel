import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {moneyMicros} from "@/lib/money";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {type CenterSessionInfo} from "@/schemas";
import {canActionAny, canActionAt} from "@/app/page-permissions";
import {
  fleetSitesResponseSchema,
  type FleetSiteFilter, type FleetSiteItem,
} from "@/schemas/fleet-sites";
import {buildScopedHref, navigatePath, navigateSiteDetail} from "@/app/route";
import {
  AreaTrend, Badge, Button, DataCardGrid, DataTable, EmptyState, ErrorLine,
  FilterBar, MappedDataCard, RefreshButton, SearchInput, Segmented, Select,
  Status, StatusDot, ViewToggle, useListLayout, type Column, type SiteScope,
} from "@/ui";
import {
  buildFleetApiUrl, FleetPageHeader, formatCount, formatPct, formatTimeAgo,
  scopeQueryEntries, siteHealthMeta, siteIssueLabel,
} from "../shared";
import {SiteDetailDrawer} from "./site-detail-drawer";
import {SitePairingDialog} from "./site-pairing-dialog";

const FILTER_OPTIONS: readonly (readonly [FleetSiteFilter, string])[] = [
  ["all", "全部"],
  ["attention", "需关注"],
  ["drift", "配置偏差"],
  ["upgradable", "可升级"],
  ["offline", "Gate 离线"],
];

const HEALTH_ORDER: Record<FleetSiteItem["health"], number> = {
  bad: 0,
  offline: 1,
  warn: 2,
  ok: 3,
};

export function SitesPage({
  session,
  scope,
  params,
  detailSiteKey,
}: {
  session: CenterSessionInfo;
  scope: SiteScope;
  params: URLSearchParams;
  detailSiteKey?: string;
}) {
  const [filter, setFilter] = useState<FleetSiteFilter>("all");
  const [search, setSearch] = useState("");
  const [regionFilter, setRegionFilter] = useState("");
  const [deployFilter, setDeployFilter] = useState("");
  const [pairingOpen, setPairingOpen] = useState(false);
  const [revision, setRevision] = useState(0);
  const [layout, setLayout] = useListLayout("sites", "cards");
  const debouncedQuery = useDebouncedValue(search.trim(), 220);

  const apiPath = useMemo(
    () => buildFleetApiUrl("/fleet/sites", {filter, q: debouncedQuery || undefined, ...scopeQueryEntries(scope)}),
    [debouncedQuery, filter, scope],
  );

  const sitesRes = useResource(() => api(apiPath, fleetSitesResponseSchema), apiPath, true, revision);
  const rawItems = sitesRes?.value?.items ?? [];

  const regions = useMemo(() => [...new Set(rawItems.map(s => s.region).filter(Boolean))].sort(), [rawItems]);
  const deploys = useMemo(() => [...new Set(rawItems.map(s => s.deploy).filter(Boolean))].sort(), [rawItems]);

  const items = useMemo(() => (
    rawItems
      .filter(s => (!regionFilter || s.region === regionFilter) && (!deployFilter || s.deploy === deployFilter))
      .sort((a, b) => (HEALTH_ORDER[a.health] - HEALTH_ORDER[b.health]) || (b.profit_7d_micros - a.profit_7d_micros))
  ), [deployFilter, rawItems, regionFilter]);

  const canPair = canActionAt(session, "gate.pair", "");
  const canBatch = canActionAny(session, "batch.execute");

  const columns = useMemo<Column<FleetSiteItem>[]>(() => [
    {
      id: "name",
      title: "站点",
      width: "primary",
      grow: true,
      render: row => (
        <div className="fleet-cell-stack">
          <span className="fleet-cell-name">{row.name}</span>
          <span className="fleet-cell-sub">{[row.domain, row.deploy].filter(Boolean).join(" · ") || "—"}</span>
        </div>
      ),
      card: {slot: "title", render: row => row.name},
    },
    {
      id: "meta",
      title: "域名",
      width: "text",
      hideWhenCompact: true,
      hideWhenNarrow: true,
      render: row => <span className="muted">{row.domain || "—"}</span>,
      card: {slot: "subtitle", render: row => [row.domain, row.deploy].filter(Boolean).join(" · ") || "—"},
    },
    {
      id: "health",
      title: "状态",
      width: "status",
      render: row => {
        const meta = siteHealthMeta(row.health);
        const fullIssue = siteIssueLabel(row.health, row.issue);
        const extraIssue = siteIssueLabel(row.health, row.issue, row.drift_count);
        return (
          <span className="fleet-status-cell" title={fullIssue}>
            <Status value={row.health === "offline" ? "inactive" : row.health} label={meta.label} />
            {extraIssue && <span className="fleet-cell-sub">· {extraIssue}</span>}
          </span>
        );
      },
      card: {
        slot: "status",
        render: row => {
          const meta = siteHealthMeta(row.health);
          return (
            <span className="fleet-status-cell">
              <StatusDot tone={meta.dot} />
              <span>{meta.label}</span>
            </span>
          );
        },
      },
    },
    {
      id: "profit_7d",
      title: "7 天毛利",
      width: "number",
      align: "number",
      render: row => (
        <span className={row.profit_7d_micros < 0 ? "fleet-tone-bad weir-digits" : "fleet-tone-ok weir-digits"}>
          {moneyMicros(row.profit_7d_micros)}
        </span>
      ),
      card: {
        slot: "metric",
        label: "7 天毛利",
        render: row => moneyMicros(row.profit_7d_micros),
        tone: row => (row.profit_7d_micros < 0 ? "bad" : "ok"),
      },
    },
    {
      id: "margin",
      title: "毛利率",
      width: "number",
      align: "number",
      hideWhenNarrow: true,
      render: row => {
        if (row.revenue_7d_micros <= 0) return <span className="muted">未知</span>;
        return <span className="weir-digits">{((row.profit_7d_micros / row.revenue_7d_micros) * 100).toFixed(0)}%</span>;
      },
      card: {
        slot: "secondary",
        label: "毛利率",
        render: row => row.revenue_7d_micros <= 0 ? "未知" : `${((row.profit_7d_micros / row.revenue_7d_micros) * 100).toFixed(0)}%`,
      },
    },
    {
      id: "today_revenue",
      title: "今日收入",
      width: "number",
      align: "number",
      render: row => (
        row.today_revenue_micros === null
          ? <span className="muted">未知</span>
          : <span className="weir-digits">{moneyMicros(row.today_revenue_micros)}</span>
      ),
      card: {
        slot: "stat",
        label: "今日收入",
        render: row => moneyMicros(row.today_revenue_micros),
      },
    },
    {
      id: "requests_7d",
      title: "请求",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{formatCount(row.requests_7d)}</span>,
      card: {slot: "stat", label: "请求", render: row => formatCount(row.requests_7d)},
    },
    {
      id: "error_rate",
      title: "错误率",
      width: "number",
      align: "number",
      render: row => (
        row.error_rate_pct === null
          ? <span className="muted">未知</span>
          : <span className={row.error_rate_pct > 3 ? "fleet-tone-bad weir-digits" : "weir-digits"}>{formatPct(row.error_rate_pct)}</span>
      ),
      card: {
        slot: "stat",
        label: "错误率",
        render: row => formatPct(row.error_rate_pct),
        tone: row => (row.error_rate_pct !== null && row.error_rate_pct > 3 ? "bad" : undefined),
      },
    },
    {
      id: "version",
      title: "版本",
      width: "short",
      render: row => {
        const inferredTag = row.version_source === "migrations_inferred" ? <Badge variant="soft" tone="warn">推断</Badge> : null;
        if (!row.supported) return <span className="fleet-inline-tags"><Badge variant="soft" tone="bad">{row.version} 不支持</Badge>{inferredTag}</span>;
        if (row.upgrade_available === true) return <span className="fleet-inline-tags"><Badge variant="soft" tone="info">{row.version} 可升级</Badge>{inferredTag}</span>;
        if (row.upgrade_available === null) return <span className="fleet-inline-tags"><Badge variant="soft" tone="neutral">{row.version || "未知"} · 未知</Badge>{inferredTag}</span>;
        return <span className="fleet-inline-tags"><span className="code-mono">{row.version || "未知"}</span>{inferredTag}</span>;
      },
    },
    {
      id: "drift",
      title: "配置",
      width: "status",
      render: row => (
        row.drift_count > 0
          ? <Badge variant="soft" tone="warn">{row.drift_count} 项偏差</Badge>
          : <span className="muted">与模板一致</span>
      ),
    },
    {
      id: "gate",
      title: "Gate",
      width: "time",
      render: row => (
        row.gate.online
          ? <span className="fleet-status-cell muted"><StatusDot tone="ok" />在线</span>
          : <span className="fleet-status-cell fleet-tone-bad"><StatusDot tone="bad" />{formatTimeAgo(row.gate.last_seen)}</span>
      ),
    },
  ], []);

  const onlineCount = rawItems.filter(s => s.gate.online).length;
  const attnCount = rawItems.filter(s => s.health !== "ok").length;
  const driftCount = rawItems.filter(s => s.drift_count > 0).length;

  const summary = sitesRes?.value ? (
    <>
      <strong className="weir-digits">{rawItems.length}</strong> 个站点 ·{" "}
      <strong className="weir-digits">{onlineCount}</strong> 个 Gate 在线 ·{" "}
      <strong className={attnCount > 0 ? "fleet-tone-warn weir-digits" : "weir-digits"}>{attnCount} 个需关注</strong> ·{" "}
      <strong className="weir-digits">{driftCount}</strong> 个配置偏差
    </>
  ) : "管理已接入的全部 Sub2API 站点、配置偏差与 Gate 状态。";

  const openDetail = (siteKey: string) => navigateSiteDetail(siteKey, params);
  const closeDetail = () => navigatePath(buildScopedHref("sites", params));

  return (
    <div className="fleet-page">
      <FleetPageHeader
        title="站点"
        summary={summary}
        actions={
          <div className="fleet-inline-actions">
            <RefreshButton busy={Boolean(sitesRes?.loading)} onClick={() => setRevision(r => r + 1)} />
            {canPair && (
              <Button variant="outline" onClick={() => setPairingOpen(true)}>配对新站点</Button>
            )}
            {canBatch && (
              <Button onClick={() => navigatePath(buildScopedHref("jobs", params))}>批量操作</Button>
            )}
          </div>
        }
      />

      <FilterBar trailing={<ViewToggle value={layout} onChange={setLayout} label="站点列表视图" />}>
        <Segmented label="筛选站点" value={filter} options={FILTER_OPTIONS} onChange={setFilter} />
        <SearchInput value={search} onChange={setSearch} placeholder="搜索站点、域名、标签" ariaLabel="搜索站点" />
        {regions.length > 0 && (
          <Select aria-label="按地域筛选" value={regionFilter} onChange={e => setRegionFilter(e.target.value)}>
            <option value="">地域 · 全部</option>
            {regions.map(region => <option key={region} value={region}>{region}</option>)}
          </Select>
        )}
        {deploys.length > 0 && (
          <Select aria-label="按部署方式筛选" value={deployFilter} onChange={e => setDeployFilter(e.target.value)}>
            <option value="">部署 · 全部</option>
            {deploys.map(deploy => <option key={deploy} value={deploy}>{deploy}</option>)}
          </Select>
        )}
      </FilterBar>

      <ErrorLine value={sitesRes?.error ?? ""} />

      {layout === "cards" ? (
        <DataCardGrid
          loading={Boolean(sitesRes?.loading && !sitesRes?.value)}
          skeletonCount={6}
          ariaLabel="站点卡片列表"
          empty={
            <EmptyState
              title="没有匹配的站点"
              description={canPair ? "可以调整筛选条件，或配对新站点接入中控台。" : "请调整筛选条件。"}
              action={canPair ? <Button variant="outline" size="sm" onClick={() => setPairingOpen(true)}>配对新站点</Button> : undefined}
            />
          }
        >
          {items.map(row => {
            const issue = siteIssueLabel(row.health, row.issue, row.drift_count);
            return (
              <MappedDataCard
                key={row.site_key}
                row={row}
                columns={columns}
                extras={{
                  onClick: () => openDetail(row.site_key),
                  chart: (
                    <AreaTrend
                      primary={row.trend_7d.map(pt => pt.revenue_micros)}
                      secondary={row.trend_7d.map(pt => pt.cost_micros)}
                      ariaLabel={`${row.name} 近 7 天收入与成本趋势`}
                    />
                  ),
                  tags: (
                    <div className="fleet-inline-tags">
                      {!row.supported ? (
                        <Badge variant="soft" tone="bad">{row.version} 不支持</Badge>
                      ) : row.upgrade_available === true ? (
                        <Badge variant="soft" tone="info">{row.version} 可升级</Badge>
                      ) : row.upgrade_available === null ? (
                        <Badge variant="soft" tone="neutral">{row.version || "未知"} · 未知</Badge>
                      ) : (
                        <Badge variant="soft" tone="neutral">{row.version || "未知"}</Badge>
                      )}
                      {row.version_source === "migrations_inferred" && <Badge variant="soft" tone="warn">推断</Badge>}
                      {row.drift_count > 0 && <Badge variant="soft" tone="warn">{row.drift_count} 项偏差</Badge>}
                      {issue && <Badge variant="soft" tone={row.health === "bad" ? "bad" : "warn"}>{issue}</Badge>}
                    </div>
                  ),
                  actions: (
                    <span className={row.gate.online ? "muted text-fine" : "fleet-tone-bad text-fine"}>
                      {row.gate.online ? "Gate 在线" : `Gate ${formatTimeAgo(row.gate.last_seen)}`}
                    </span>
                  ),
                }}
              />
            );
          })}
        </DataCardGrid>
      ) : (
        <div className="fleet-card fleet-card-flush">
          <DataTable
            label="站点列表"
            columns={columns}
            rows={items}
            rowID={row => row.site_key}
            stale={Boolean(sitesRes?.stale)}
            onRowClick={row => openDetail(row.site_key)}
            empty={<EmptyState title="没有匹配的站点" />}
          />
          <div className="fleet-tbl-foot">
            <span className="weir-digits">显示 {items.length} / {rawItems.length} 个站点</span>
            <span>点击一行查看站点详情</span>
          </div>
        </div>
      )}

      <SiteDetailDrawer
        siteKey={detailSiteKey}
        session={session}
        params={params}
        onTabChange={tab => navigateSiteDetail(detailSiteKey!, params, tab, true)}
        onClose={closeDetail}
        onRefreshList={() => setRevision(r => r + 1)}
      />

      <SitePairingDialog open={pairingOpen} onClose={() => setPairingOpen(false)} />
    </div>
  );
}
