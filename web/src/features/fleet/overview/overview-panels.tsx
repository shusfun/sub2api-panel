import {formatMicros} from "@/lib/money";
import type {FleetOverview} from "@/schemas/fleet-overview";
import type {FleetSiteItem} from "@/schemas/fleet-sites";
import {
  Button, DataTable, EmptyState, MeterBar, SegmentBar, Skeleton,
  Sparkline, StatusDot, Tooltip, type Column,
} from "@/ui";
import {FleetSectionHead, formatPct, siteHealthMeta} from "../shared";

function calcMarginPct(profit: number, revenue: number): number | null {
  if (!Number.isFinite(revenue) || revenue <= 0) return null;
  return (profit / revenue) * 100;
}

export function RankingCard({
  sites,
  periodLabel,
  loading,
  error,
  onSelectSite,
  onViewAll,
}: {
  sites: readonly FleetSiteItem[];
  periodLabel: string;
  loading: boolean;
  error?: string;
  onSelectSite: (siteKey: string) => void;
  onViewAll: () => void;
}) {
  const ranked = [...sites]
    .sort((a, b) => b.profit_7d_micros - a.profit_7d_micros)
    .slice(0, 8);

  const columns: Column<FleetSiteItem>[] = [
    {
      id: "site",
      title: "站点",
      width: "primary",
      grow: true,
      render: row => (
        <div className="fleet-cell-stack">
          <span className="fleet-cell-name">{row.name}</span>
          <span className="fleet-cell-sub">{row.domain || row.region || "—"}</span>
        </div>
      ),
    },
    {
      id: "revenue",
      title: "收入 (7 天)",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{formatMicros(row.revenue_7d_micros, 0)}</span>,
    },
    {
      id: "profit",
      title: "毛利 (7 天)",
      width: "number",
      align: "number",
      render: row => (
        <span className={row.profit_7d_micros < 0 ? "fleet-tone-bad weir-digits" : "fleet-tone-ok weir-digits"}>
          {formatMicros(row.profit_7d_micros, 0)}
        </span>
      ),
    },
    {
      id: "margin",
      title: "毛利率",
      width: "meter",
      hideWhenCompact: true,
      render: row => {
        const margin = calcMarginPct(row.profit_7d_micros, row.revenue_7d_micros);
        if (margin === null) return <span className="muted">未知</span>;
        return (
          <MeterBar
            size="sm"
            value={Math.max(0, Math.min(100, margin))}
            tone={margin < 0 ? "bad" : margin < 20 ? "warn" : "ok"}
            label={`${margin.toFixed(0)}%`}
          />
        );
      },
    },
    {
      id: "trend",
      title: "趋势",
      width: "meter",
      hideWhenNarrow: true,
      render: row => {
        const values = row.trend_7d.map(pt => pt.revenue_micros - pt.cost_micros);
        if (values.length < 2) return <span className="muted">—</span>;
        return <Sparkline values={values} width={73} height={23} tone="accent" />;
      },
    },
    {
      id: "error_rate",
      title: "错误率",
      width: "number",
      align: "number",
      render: row => {
        if (row.error_rate_pct === null) return <span className="muted">未知</span>;
        return (
          <span className={row.error_rate_pct > 3 ? "fleet-tone-bad weir-digits" : "weir-digits"}>
            {formatPct(row.error_rate_pct)}
          </span>
        );
      },
    },
  ];

  return (
    <div>
      <FleetSectionHead
        title="站点经营排行"
        hint={periodLabel}
        actions={
          <Button variant="ghost" size="sm" onClick={onViewAll}>
            全部站点 →
          </Button>
        }
      />
      <div className="fleet-card fleet-card-flush">
        {loading && !sites.length ? (
          <div className="fleet-card-pad">
            <Skeleton height={221} />
          </div>
        ) : error && !sites.length ? (
          <EmptyState title="加载站点排行失败" description={error} />
        ) : (
          <DataTable
            label="站点经营排行"
            columns={columns}
            rows={ranked}
            rowID={row => row.site_key}
            onRowClick={row => onSelectSite(row.site_key)}
            empty={<EmptyState title="当前范围内没有站点" description="请先配对站点或调整筛选范围。" />}
          />
        )}
      </div>
    </div>
  );
}

export function HealthGridCard({
  sites,
  loading,
  onSelectSite,
}: {
  sites: readonly FleetSiteItem[];
  loading: boolean;
  onSelectSite: (siteKey: string) => void;
}) {
  const counts = {
    ok: sites.filter(s => s.health === "ok").length,
    warn: sites.filter(s => s.health === "warn").length,
    bad: sites.filter(s => s.health === "bad").length,
    offline: sites.filter(s => s.health === "offline").length,
  };

  return (
    <div>
      <FleetSectionHead title="站点健康" hint="每格一个站点" />
      <div className="fleet-card fleet-card-pad">
        {loading && !sites.length ? (
          <Skeleton height={97} />
        ) : !sites.length ? (
          <EmptyState title="暂无站点" description="配对首个站点后在此显示健康分布。" />
        ) : (
          <>
            <div className="fleet-health-grid" role="list" aria-label="站点健康分布">
              {sites.map(site => {
                const meta = siteHealthMeta(site.health);
                return (
                  <Tooltip
                    key={site.site_key}
                    content={`${site.name} · ${meta.label}${site.issue ? ` · ${site.issue}` : ""}`}
                  >
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      role="listitem"
                      className="fleet-health-tile"
                      data-health={site.health}
                      aria-label={`${site.name}：${meta.label}`}
                      onClick={() => onSelectSite(site.site_key)}
                    />
                  </Tooltip>
                );
              })}
            </div>
            <div className="fleet-legend">
              <span><StatusDot tone="ok" />正常 <strong className="weir-digits">{counts.ok}</strong></span>
              <span><StatusDot tone="warn" />需关注 <strong className="weir-digits">{counts.warn}</strong></span>
              <span><StatusDot tone="bad" />故障 <strong className="weir-digits">{counts.bad}</strong></span>
              <span><StatusDot tone="neutral" />Gate 离线 <strong className="weir-digits">{counts.offline}</strong></span>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

export function RevenueComposeCard({
  overview,
  loading,
}: {
  overview?: FleetOverview;
  loading: boolean;
}) {
  const users = overview?.revenue.users_micros ?? 0;
  const downstream = overview?.revenue.downstream_micros ?? 0;
  const self = overview?.revenue.self_micros ?? 0;
  const selfCost = overview?.self_cost_micros ?? 0;

  return (
    <div className="fleet-sub-section">
      <FleetSectionHead title="收入构成" hint="按 Key 用途" />
      <div className="fleet-card fleet-card-pad">
        {loading && !overview ? (
          <Skeleton height={111} />
        ) : !overview ? (
          <EmptyState title="暂无收入构成数据" />
        ) : (
          <>
            <SegmentBar
              segments={[
                {label: "普通用户", value: Math.max(0, users), tone: "accent"},
                {label: "下游对接", value: Math.max(0, downstream), tone: "ok"},
                {label: "自用 Key", value: Math.max(0, self), tone: "neutral"},
              ]}
            />
            <ul className="fleet-compose-list">
              <li>
                <StatusDot tone="accent" />
                <span>普通用户</span>
                <span className="fleet-spacer" />
                <strong className="weir-digits">{formatMicros(users, 0)}</strong>
              </li>
              <li>
                <StatusDot tone="ok" />
                <span>下游对接 Key</span>
                <span className="muted">· 应收</span>
                <span className="fleet-spacer" />
                <strong className="weir-digits">{formatMicros(downstream, 0)}</strong>
              </li>
              <li>
                <StatusDot tone="neutral" />
                <span>自用 Key</span>
                <span className="muted">· 不算收入，成本 {formatMicros(selfCost, 0)}</span>
                <span className="fleet-spacer" />
                <span className="muted weir-digits">{formatMicros(self, 0)}</span>
              </li>
            </ul>
          </>
        )}
      </div>
    </div>
  );
}
