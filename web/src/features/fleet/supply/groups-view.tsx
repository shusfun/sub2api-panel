import {Badge, DataCard, DataCardGrid, DataTable, EmptyState, MeterBar, MiniBars, Resource, Status, type Column, type ListLayout} from "@/ui";
import {formatRateMicros, moneyMicros} from "@/lib/money";
import type {ResourceState} from "@/lib/requests";
import type {FleetGroup} from "@/schemas/fleet-supply";
import {healthLabel, healthToStatusValue} from "./supply-helpers";

function groupRowKey(row: FleetGroup): string {
  return `${row.site_key}:${row.group_id}`;
}

function groupLoadPct(row: FleetGroup): number | null {
  if (row.concurrency === null || row.concurrency_cap === null || row.concurrency_cap <= 0) return null;
  return (row.concurrency / row.concurrency_cap) * 100;
}

export function GroupsView({
  state,
  layout,
  singleSite,
}: {
  state?: ResourceState<{items: FleetGroup[]}>;
  layout: ListLayout;
  singleSite: boolean;
}) {
  const columns: Column<FleetGroup>[] = [
    {
      id: "name",
      title: "分组",
      width: "primary",
      grow: true,
      render: row => <span className="font-semibold truncate">{row.name}</span>,
    },
    ...(singleSite ? [] : [{
      id: "site",
      title: "站点",
      width: "text" as const,
      render: (row: FleetGroup) => <span className="truncate">{row.site_name}</span>,
    }]),
    {
      id: "platform",
      title: "平台",
      width: "short",
      render: row => <span className="muted">{row.platform || "未知"}</span>,
    },
    {
      id: "rate",
      title: "售价倍率",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{formatRateMicros(row.rate_micros)}</span>,
    },
    {
      id: "account_count",
      title: "上游账号",
      width: "short",
      render: row => row.account_count > 0
        ? <span className="weir-digits">{row.account_count} 个</span>
        : <Badge variant="soft" tone="bad">0 个 · 请求会失败</Badge>,
    },
    {
      id: "health",
      title: "健康",
      width: "status",
      render: row => <Status value={healthToStatusValue(row.health)} label={healthLabel(row.health)} />,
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
    },
    {
      id: "concurrency",
      title: "并发",
      width: "number",
      align: "number",
      render: row => {
        if (row.concurrency === null || row.concurrency_cap === null) return <span className="muted">未知</span>;
        return <span className="weir-digits">{row.concurrency} / {row.concurrency_cap}</span>;
      },
    },
    {
      id: "template",
      title: "模板",
      width: "status",
      render: row => row.template_drift
        ? <Badge variant="soft" tone="warn">与模板不一致</Badge>
        : <span className="muted">一致</span>,
    },
  ];

  const empty = <EmptyState title="暂无分组数据" description="当前站点范围内没有已同步的调度分组。" />;

  return (
    <Resource
      state={state}
      fallback={layout === "cards" ? <DataCardGrid loading>{null}</DataCardGrid> : undefined}
    >
      {(data, {stale}) => {
        if (!data.items.length) return empty;
        if (layout === "cards") {
          return (
            <DataCardGrid ariaLabel="分组列表">
              {data.items.map(row => {
                const load = groupLoadPct(row);
                const loadTone = load === null ? "auto" : load >= 85 ? "bad" : load >= 70 ? "warn" : "ok";
                return (
                  <DataCard
                    key={groupRowKey(row)}
                    title={row.name}
                    subtitle={singleSite ? (row.platform || "未知") : `${row.site_name} · ${row.platform || "未知"}`}
                    status={<Status value={healthToStatusValue(row.health)} label={healthLabel(row.health)} />}
                    metricLabel="今日收入"
                    metricValue={moneyMicros(row.today_revenue_micros)}
                    secondaryLabel="售价倍率"
                    secondaryValue={formatRateMicros(row.rate_micros)}
                    chartLabel="近 24 小时并发"
                    chart={
                      <MiniBars
                        values={row.hourly_concurrency}
                        tone="accent"
                        emptyText="没有并发数据"
                        ariaLabel={`${row.name} 近 24 小时并发`}
                      />
                    }
                    stats={[
                      {
                        label: "上游账号",
                        value: row.account_count > 0 ? `${row.account_count} 个` : "0 个",
                        tone: row.account_count > 0 ? "neutral" : "bad",
                      },
                      {
                        label: "当前并发",
                        value: row.concurrency === null || row.concurrency_cap === null
                          ? "未知"
                          : `${row.concurrency} / ${row.concurrency_cap}`,
                        tone: row.concurrency === null || row.concurrency_cap === null ? "muted" : "neutral",
                      },
                      {
                        label: "负载",
                        value: load === null
                          ? "未知"
                          : <MeterBar value={load} tone={loadTone} size="sm" />,
                        tone: load === null ? "muted" : undefined,
                      },
                    ]}
                    tags={
                      <>
                        {row.account_count === 0 && <Badge variant="soft" tone="bad">请求会失败</Badge>}
                        {row.template_drift
                          ? <Badge variant="soft" tone="warn">与模板不一致</Badge>
                          : <Badge variant="tag">与模板一致</Badge>}
                      </>
                    }
                  />
                );
              })}
            </DataCardGrid>
          );
        }
        return (
          <div className="obs-panel obs-panel-flush">
            <DataTable
              columns={columns}
              rows={data.items}
              rowID={groupRowKey}
              label="分组列表"
              stale={stale}
              empty={empty}
            />
          </div>
        );
      }}
    </Resource>
  );
}
