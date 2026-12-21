import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {moneyMicros} from "@/lib/money";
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
const SINGLE_SITE_TODO_PAGES = new Set<string>([
  "accounts", "groups", "users", "usage", "site-settings",
]);

export function OverviewPage({
  session,
  scope,
  period,
  params,
  fixedSiteKey,
}: {
  session: SessionInfo;
  scope: SiteScope;
  period: FleetPeriod;
  params: URLSearchParams;
  fixedSiteKey?: string;
}) {
  const [includeSelfCost, setIncludeSelfCost] = useState(true);
  const [revision, setRevision] = useState(0);
  const singleSite = Boolean(fixedSiteKey);
  const effectiveScope = useMemo<SiteScope>(
    () => (fixedSiteKey ? {kind: "site", id: fixedSiteKey} : scope),
    [fixedSiteKey, scope],
  );

  const scopeEntries = useMemo(() => scopeQueryEntries(effectiveScope), [effectiveScope]);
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
  const sitesRes = useResource(() => api(sitesPath, fleetSitesResponseSchema), sitesPath, !singleSite, revision);

  const ov = overviewRes?.value;
  const periodLabel = FLEET_PERIOD_LABELS[period];
  const displayName = session.display_name || session.email || "站长";
  const greet = greetingForHour(new Date().getHours());

  const heroItems = useMemo<HeroStatItem[]>(() => {
    if (!ov) return [];
    const delta = formatDelta(ov.delta_pct);
    const totalRevenue = ov.revenue.users_micros + ov.revenue.downstream_micros;
    const profitTrend = ov.trend.map(pt => pt.revenue_micros - pt.cost_micros);
    const costHint = ov.mismatch_accounts > 0 && ov.unsynced_accounts > 0
      ? `${ov.mismatch_accounts} 个倍率不一致 · ${ov.unsynced_accounts} 个倍率未同步`
      : ov.mismatch_accounts > 0
        ? `${ov.mismatch_accounts} 个倍率未同步`
        : ov.unsynced_accounts > 0
          ? `${ov.unsynced_accounts} 个倍率未同步`
          : "倍率均已同步";
    return [
      {
        id: "profit",
        label: `毛利 · ${periodLabel}`,
        value: moneyMicros(ov.profit_micros),
        delta,
        hint: `毛利率 ${formatPct(ov.margin_pct)} · ${includeSelfCost ? "已扣自用成本" : "未扣自用成本"}`,
        tone: ov.profit_micros < 0 ? "bad" : "ok",
        trend: profitTrend.length >= 2 ? profitTrend : undefined,
        trendTone: ov.profit_micros < 0 ? "bad" : "ok",
      },
      {
        id: "revenue",
        label: "收入",
        value: moneyMicros(totalRevenue),
        hint: `用户 ${moneyMicros(ov.revenue.users_micros)} · 下游 ${moneyMicros(ov.revenue.downstream_micros)}`,
      },
      {
        id: "cost",
        label: "账号成本",
        value: moneyMicros(ov.cost_micros),
        delta: ov.inflated_cost_micros > 0
          ? {label: `多算约 ${moneyMicros(ov.inflated_cost_micros)}`, tone: "warn"}
          : undefined,
        hint: costHint,
      },
      {
        id: "requests",
        label: "请求",
        value: formatCount(ov.requests),
        hint: singleSite
          ? `错误率 ${formatPct(ov.error_rate_pct)} · Gate ${ov.sites.gate_online > 0 ? "在线" : "离线"}`
          : `错误率 ${formatPct(ov.error_rate_pct)} · 在线 ${ov.sites.gate_online}/${ov.sites.total} 站`,
      },
    ];
  }, [includeSelfCost, ov, periodLabel, singleSite]);

  const handleTodoAction = (item: FleetTodoItem) => {
    const targetPage = item.action.page;
    const actionParams = item.action.params;
    const extra: Record<string, string | number | undefined> = {};
    for (const [k, v] of Object.entries(actionParams)) {
      if (singleSite && k === "site_key") continue;
      extra[k] = typeof v === "boolean" ? (v ? "1" : "0") : v;
    }
    if (singleSite) {
      if (SINGLE_SITE_TODO_PAGES.has(targetPage)) {
        navigatePath(buildScopedHref(targetPage as WorkspaceID, params, extra));
        return;
      }
      if (targetPage === "sites") {
        navigatePath(buildScopedHref("site-settings", params));
      }
      return;
    }
    const siteKey = typeof actionParams.site_key === "string" ? actionParams.site_key : undefined;
    if (targetPage === "sites" && siteKey) {
      navigateSiteDetail(siteKey, params);
      return;
    }
    if (ALLOWED_TODO_PAGES.has(targetPage)) {
      navigatePath(buildScopedHref(targetPage as WorkspaceID, params, extra));
      return;
    }
    navigatePath(buildScopedHref("sites", params));
  };

  const todoItems = useMemo<TodoItem[]>(() => (
    (todosRes?.value?.items ?? []).map(item => {
      const canAct = !singleSite || SINGLE_SITE_TODO_PAGES.has(item.action.page) || item.action.page === "sites";
      return {
        id: item.id,
        tone: item.severity === "bad" ? "bad" : item.severity === "warn" ? "warn" : "accent",
        title: item.title,
        description: item.detail,
        tags: singleSite ? [] : item.sites.map(s => s.name),
        actionLabel: canAct ? item.action.label : undefined,
        onAction: canAct ? () => handleTodoAction(item) : undefined,
      };
    })
  ), [todosRes?.value?.items, params, singleSite]);

  const summary = ov ? (
    singleSite ? (
      <>
        {periodLabel} 本站共赚{" "}
        <strong className={ov.profit_micros < 0 ? "fleet-tone-bad weir-digits" : "weir-digits"}>
          {moneyMicros(ov.profit_micros)}
        </strong>
        {ov.sites.attention > 0 ? "，存在待处理事项，请及时关注。" : "，运行正常。"}
      </>
    ) : (
      <>
        {periodLabel} <strong className="weir-digits">{ov.sites.total}</strong> 个站点共赚{" "}
        <strong className={ov.profit_micros < 0 ? "fleet-tone-bad weir-digits" : "weir-digits"}>
          {moneyMicros(ov.profit_micros)}
        </strong>
        {ov.sites.attention > 0 ? (
          <>
            ，<strong className="fleet-tone-warn weir-digits">{ov.sites.attention} 个站点</strong>需要关注，其余运行正常。
          </>
        ) : (
          "，全部站点运行正常。"
        )}
      </>
    )
  ) : overviewRes?.loading ? (
    "正在汇总当前范围的经营与健康数据…"
  ) : (
    singleSite ? "查看本站经营毛利、待处理事项与收入构成。" : "查看多站经营毛利、待处理事项与健康分布。"
  );

  const scopeHint = singleSite
    ? "当前站点"
    : effectiveScope.kind === "site"
      ? "当前单站"
      : effectiveScope.kind === "group"
        ? `站点组「${effectiveScope.id}」`
        : ov ? `跨 ${ov.sites.total} 个站点，按影响排序` : "按影响排序";

  return (
    <div className="fleet-page">
      <FleetPageHeader
        title={`${greet}，${displayName}`}
        summary={summary}
        actions={
          <div className="fleet-inline-actions">
            <Switch checked={includeSelfCost} onChange={setIncludeSelfCost} label="扣除自用成本" />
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

      {singleSite ? (
        <section className="fleet-section">
          <RevenueComposeCard
            overview={ov}
            loading={Boolean(overviewRes?.loading && !ov)}
          />
        </section>
      ) : (
        <section className="fleet-section fleet-grid-2">
          <RankingCard
            sites={sitesRes?.value?.items ?? []}
            periodLabel={periodLabel}
            loading={Boolean(sitesRes?.loading && !sitesRes?.value)}
            error={sitesRes?.error}
            onSelectSite={siteKey => navigateSiteDetail(siteKey, params)}
            onViewAll={() => navigatePath(buildScopedHref("sites", params))}
          />
          <div className="fleet-side-stack">
            <HealthGridCard
              sites={sitesRes?.value?.items ?? []}
              loading={Boolean(sitesRes?.loading && !sitesRes?.value)}
              onSelectSite={siteKey => navigateSiteDetail(siteKey, params)}
            />
            <RevenueComposeCard
              overview={ov}
              loading={Boolean(overviewRes?.loading && !ov)}
            />
          </div>
        </section>
      )}
    </div>
  );
}
