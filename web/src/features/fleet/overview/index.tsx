import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {formatMicros} from "@/lib/money";
import {useResource} from "@/lib/requests";
import type {SessionInfo} from "@/schemas";
import {
  fleetOverviewSchema, fleetTodosResponseSchema,
  type FleetPeriod, type FleetTodoItem,
} from "@/schemas/fleet-overview";
import {fleetSitesResponseSchema} from "@/schemas/fleet-sites";
import {buildScopedHref, navigatePath, navigateSiteDetail, type WorkspaceID} from "@/app/route";
import {
  ErrorLine, HeroStats, RefreshButton, Switch, TodoList,
  type HeroStatItem, type SiteScope, type TodoItem,
} from "@/ui";
import {
  buildFleetApiUrl, FLEET_PERIOD_LABELS, FleetPageHeader, FleetSectionHead,
  formatCount, formatDelta, formatPct, greetingForHour, scopeQueryEntries,
} from "../shared";
import {HealthGridCard, RankingCard, RevenueComposeCard} from "./overview-panels";

const ALLOWED_TODO_PAGES = new Set<string>([
  "overview", "sites", "users", "supply", "jobs", "upgrade", "system",
]);

export function OverviewPage({
  session,
  scope,
  period,
  params,
}: {
  session: SessionInfo;
  scope: SiteScope;
  period: FleetPeriod;
  params: URLSearchParams;
}) {
  const [includeSelfCost, setIncludeSelfCost] = useState(true);
  const [revision, setRevision] = useState(0);

  const scopeEntries = useMemo(() => scopeQueryEntries(scope), [scope]);
  const overviewPath = useMemo(
    () => buildFleetApiUrl("/fleet/overview", {period, self_cost: includeSelfCost ? 1 : 0, ...scopeEntries}),
    [includeSelfCost, period, scopeEntries],
  );
  const todosPath = useMemo(
    () => buildFleetApiUrl("/fleet/todos", scopeEntries),
    [scopeEntries],
  );
  const sitesPath = useMemo(
    () => buildFleetApiUrl("/fleet/sites", {filter: "all", ...scopeEntries}),
    [scopeEntries],
  );

  const overviewRes = useResource(() => api(overviewPath, fleetOverviewSchema), overviewPath, true, revision);
  const todosRes = useResource(() => api(todosPath, fleetTodosResponseSchema), todosPath, true, revision);
  const sitesRes = useResource(() => api(sitesPath, fleetSitesResponseSchema), sitesPath, true, revision);

  const ov = overviewRes?.value;
  const periodLabel = FLEET_PERIOD_LABELS[period];
  const displayName = session.display_name || session.email || "站长";
  const greet = greetingForHour(new Date().getHours());

  const heroItems = useMemo<HeroStatItem[]>(() => {
    if (!ov) return [];
    const delta = formatDelta(ov.delta_pct);
    const totalRevenue = ov.revenue.users_micros + ov.revenue.downstream_micros;
    const profitTrend = ov.trend.map(pt => pt.revenue_micros - pt.cost_micros);
    const costHint = ov.mismatch_accounts > 0
      ? `${ov.mismatch_accounts} 个倍率未同步`
      : "倍率均已同步";
    return [
      {
        id: "profit",
        label: `毛利 · ${periodLabel}`,
        value: formatMicros(ov.profit_micros, 0),
        delta,
        hint: `毛利率 ${formatPct(ov.margin_pct)} · ${includeSelfCost ? "已扣自用成本" : "未扣自用成本"}`,
        tone: ov.profit_micros < 0 ? "bad" : "ok",
        trend: profitTrend.length >= 2 ? profitTrend : undefined,
        trendTone: ov.profit_micros < 0 ? "bad" : "ok",
      },
      {
        id: "revenue",
        label: "收入",
        value: formatMicros(totalRevenue, 0),
        hint: `用户 ${formatMicros(ov.revenue.users_micros, 0)} · 下游 ${formatMicros(ov.revenue.downstream_micros, 0)}`,
      },
      {
        id: "cost",
        label: "账号成本",
        value: formatMicros(ov.cost_micros, 0),
        delta: ov.inflated_cost_micros > 0
          ? {label: `多算约 ${formatMicros(ov.inflated_cost_micros, 0)}`, tone: "warn"}
          : undefined,
        hint: costHint,
      },
      {
        id: "requests",
        label: "请求",
        value: formatCount(ov.requests),
        hint: `错误率 ${formatPct(ov.error_rate_pct)} · ${ov.sites.total} 站在线 ${ov.sites.gate_online}`,
      },
    ];
  }, [includeSelfCost, ov, periodLabel]);

  const handleTodoAction = (item: FleetTodoItem) => {
    const targetPage = item.action.page;
    const actionParams = item.action.params;
    const siteId = typeof actionParams.site_id === "string"
      ? actionParams.site_id
      : typeof actionParams.id === "string"
        ? actionParams.id
        : undefined;
    if (targetPage === "sites" && siteId) {
      navigateSiteDetail(siteId, params);
      return;
    }
    if (ALLOWED_TODO_PAGES.has(targetPage)) {
      const extra: Record<string, string | number | undefined> = {};
      for (const [k, v] of Object.entries(actionParams)) {
        extra[k] = typeof v === "boolean" ? (v ? "1" : "0") : v;
      }
      navigatePath(buildScopedHref(targetPage as WorkspaceID, params, extra));
      return;
    }
    navigatePath(buildScopedHref("sites", params));
  };

  const todoItems = useMemo<TodoItem[]>(() => (
    (todosRes?.value?.items ?? []).map(item => ({
      id: item.id,
      tone: item.severity === "bad" ? "bad" : item.severity === "warn" ? "warn" : "accent",
      title: item.title,
      description: item.detail,
      tags: item.sites.map(s => s.name),
      actionLabel: item.action.label,
      onAction: () => handleTodoAction(item),
    }))
  ), [todosRes?.value?.items, params]);

  const summary = ov ? (
    <>
      {periodLabel} <strong className="weir-digits">{ov.sites.total}</strong> 个站点共赚{" "}
      <strong className={ov.profit_micros < 0 ? "fleet-tone-bad weir-digits" : "weir-digits"}>
        {formatMicros(ov.profit_micros, 0)}
      </strong>
      {ov.sites.attention > 0 ? (
        <>
          ，<strong className="fleet-tone-warn weir-digits">{ov.sites.attention} 个站点</strong>需要关注，其余运行正常。
        </>
      ) : (
        "，全部站点运行正常。"
      )}
    </>
  ) : overviewRes?.loading ? (
    "正在汇总当前范围的经营与健康数据…"
  ) : (
    "查看多站经营毛利、待处理事项与健康分布。"
  );

  const scopeHint = scope.kind === "site"
    ? "当前单站"
    : scope.kind === "group"
      ? `站点组「${scope.id}」`
      : ov ? `跨 ${ov.sites.total} 个站点，按影响排序` : "按影响排序";

  return (
    <div className="fleet-page">
      <FleetPageHeader
        title={`${greet}，${displayName}`}
        summary={summary}
        actions={
          <div className="fleet-inline-actions">
            <label className="fleet-switch-label">
              <Switch checked={includeSelfCost} onChange={setIncludeSelfCost} label="扣除自用成本" />
              <span>扣除自用成本</span>
            </label>
            <RefreshButton
              busy={Boolean(overviewRes?.loading || todosRes?.loading || sitesRes?.loading)}
              onClick={() => setRevision(r => r + 1)}
            />
          </div>
        }
      />

      <ErrorLine value={overviewRes?.error ?? ""} />

      <HeroStats
        items={heroItems}
        loading={Boolean(overviewRes?.loading && !ov)}
      />

      <section className="fleet-section">
        <FleetSectionHead title="需要你处理" hint={scopeHint} />
        <ErrorLine value={todosRes?.error ?? ""} />
        <TodoList
          items={todoItems}
          loading={Boolean(todosRes?.loading && !todosRes?.value)}
        />
      </section>

      <section className="fleet-section fleet-grid-2">
        <RankingCard
          sites={sitesRes?.value?.items ?? []}
          periodLabel={periodLabel}
          loading={Boolean(sitesRes?.loading && !sitesRes?.value)}
          error={sitesRes?.error}
          onSelectSite={id => navigateSiteDetail(id, params)}
          onViewAll={() => navigatePath(buildScopedHref("sites", params))}
        />
        <div className="fleet-side-stack">
          <HealthGridCard
            sites={sitesRes?.value?.items ?? []}
            loading={Boolean(sitesRes?.loading && !sitesRes?.value)}
            onSelectSite={id => navigateSiteDetail(id, params)}
          />
          <RevenueComposeCard
            overview={ov}
            loading={Boolean(overviewRes?.loading && !ov)}
          />
        </div>
      </section>
    </div>
  );
}
