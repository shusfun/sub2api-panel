import {Badge, Button, DataCard, DataCardGrid, DataTable, EmptyState, InlineStack, MeterBar, MiniBars, Resource, RowActions, Status, type Column, type ListLayout} from "@/ui";
import {formatMicros, fromMicros} from "@/lib/money";
import type {ResourceState} from "@/lib/requests";
import type {FleetSupplier} from "@/schemas/fleet-supply";
import {formatPct, formatRunwayDays} from "./supply-helpers";

function supplierStatus(row: FleetSupplier): {value: string; label: string} {
  if (row.site_count <= 0) return {value: "disabled", label: "已下线"};
  if (row.balance_micros !== null && row.balance_micros < 0) return {value: "error", label: "欠费"};
  if (row.mismatch) return {value: "warn", label: "倍率偏差"};
  return {value: "ok", label: "正常"};
}

function renderBalanceCell(row: FleetSupplier) {
  if (row.balance_micros === null) {
    if (row.kind === "official") {
      return row.window_5h_pct !== null
        ? <span className="muted weir-digits">5h {formatPct(row.window_5h_pct)}</span>
        : <span className="muted">按用量窗口</span>;
    }
    return <span className="muted">未接账本</span>;
  }
  return (
    <span className={row.balance_micros < 0 ? "feedback" : "weir-digits"} data-tone={row.balance_micros < 0 ? "error" : undefined}>
      {formatMicros(row.balance_micros)}
    </span>
  );
}

function renderRunwayCell(row: FleetSupplier) {
  if (row.runway_days === null) {
    if (row.kind === "official") {
      return <span className="muted">{row.window_5h_reset_at ? `${row.window_5h_reset_at} 重置` : "按窗口重置"}</span>;
    }
    return <span className="muted">未知</span>;
  }
  const days = Math.round(row.runway_days);
  const pct = days <= 0 ? 0 : Math.min(100, Math.max(4, (days / 30) * 100));
  const tone = days <= 0 ? "bad" : days <= 7 ? "warn" : "ok";
  return <MeterBar value={pct} tone={tone} size="sm" label={formatRunwayDays(days)} />;
}

export function SuppliersView({
  state,
  layout,
  canSyncRate,
  onSyncRate,
}: {
  state?: ResourceState<{items: FleetSupplier[]}>;
  layout: ListLayout;
  canSyncRate: boolean;
  onSyncRate: (supplier: FleetSupplier) => void;
}) {
  const columns: Column<FleetSupplier>[] = [
    {
      id: "name",
      title: "供应商",
      grow: true,
      render: row => (
        <div className="min-w-0">
          <InlineStack density="compact">
            <span className="font-semibold truncate">{row.name}</span>
            {row.kind === "official" && <Badge variant="secondary">官号</Badge>}
          </InlineStack>
          <div className="muted text-xs truncate">{row.host} · {row.kind === "official" ? "官号" : "中转"}</div>
        </div>
      ),
    },
    {
      id: "site_count",
      title: "挂在",
      render: row => row.site_count > 0 ? <span className="weir-digits">{row.site_count} 个站点</span> : <span className="muted">已下线</span>,
    },
    {
      id: "balance",
      title: "余额合计",
      align: "number",
      render: renderBalanceCell,
    },
    {
      id: "runway",
      title: "可撑",
      render: renderRunwayCell,
    },
    {
      id: "cost_7d",
      title: "7 天成本",
      align: "number",
      render: row => <span className="weir-digits">{formatMicros(row.cost_7d_micros, 0)}</span>,
    },
    {
      id: "cost_share",
      title: "成本占比",
      render: row => (
        <MeterBar
          value={row.cost_share_pct}
          tone="warn"
          size="sm"
          label={formatPct(row.cost_share_pct)}
        />
      ),
    },
    {
      id: "rate",
      title: "倍率",
      render: row => row.mismatch
        ? <Badge variant="soft" tone="warn">{row.rate_label || "倍率偏差"}</Badge>
        : <span className="muted">{row.rate_label || "未知"}</span>,
    },
    {
      id: "patrol",
      title: "不降智率",
      align: "number",
      render: row => row.patrol_ok_pct === null
        ? <span className="muted">未知</span>
        : <span className="weir-digits">{formatPct(row.patrol_ok_pct, 1)}</span>,
    },
    ...(canSyncRate ? [{
      id: "actions",
      title: "操作",
      align: "end" as const,
      render: (row: FleetSupplier) => row.mismatch ? (
        <RowActions>
          <Button size="sm" variant="outline" onClick={() => onSyncRate(row)}>同步倍率</Button>
        </RowActions>
      ) : <span className="muted">—</span>,
    }] : []),
  ];

  const empty = <EmptyState title="暂无供应商数据" description="当前站点范围内没有已汇总的上游供应商记录。" />;

  return (
    <Resource
      state={state}
      fallback={layout === "cards" ? <DataCardGrid loading>{null}</DataCardGrid> : undefined}
    >
      {(data, {stale}) => {
        if (!data.items.length) return empty;
        if (layout === "cards") {
          return (
            <DataCardGrid ariaLabel="供应商列表">
              {data.items.map(row => {
                const status = supplierStatus(row);
                const daily = row.daily_cost_7d_micros.map(v => Math.max(0, fromMicros(v) ?? 0));
                const balanceTone = row.balance_micros !== null && row.balance_micros < 0
                  ? "bad"
                  : row.kind === "official" && row.window_5h_pct !== null && row.window_5h_pct >= 60
                    ? "warn"
                    : row.balance_micros === null
                      ? "muted"
                      : "neutral";
                const runwayTone = row.runway_days === null
                  ? "muted"
                  : row.runway_days <= 0
                    ? "bad"
                    : row.runway_days <= 7
                      ? "warn"
                      : "neutral";
                return (
                  <DataCard
                    key={row.host}
                    title={
                      <InlineStack density="compact">
                        <span className="truncate">{row.name}</span>
                        {row.kind === "official" && <Badge variant="secondary">官号</Badge>}
                      </InlineStack>
                    }
                    subtitle={row.site_count > 0 ? `${row.host} · 挂在 ${row.site_count} 个站点` : `${row.host} · 已从全部站点下线`}
                    status={<Status value={status.value} label={status.label} />}
                    metricLabel="7 天成本"
                    metricValue={formatMicros(row.cost_7d_micros, 0)}
                    secondaryLabel="成本占比"
                    secondaryValue={formatPct(row.cost_share_pct)}
                    chartLabel="每日成本"
                    chart={
                      <MiniBars
                        values={daily}
                        tone="warn"
                        emptyText="没有消耗"
                        ariaLabel={`${row.name} 近 7 天每日成本`}
                      />
                    }
                    stats={[
                      {
                        label: "余额合计",
                        value: row.balance_micros === null
                          ? (row.kind === "official"
                            ? (row.window_5h_pct !== null ? `5h ${formatPct(row.window_5h_pct)}` : "按用量窗口")
                            : "未接账本")
                          : formatMicros(row.balance_micros),
                        tone: balanceTone,
                      },
                      {
                        label: "可撑",
                        value: row.runway_days === null ? "未知" : formatRunwayDays(row.runway_days),
                        tone: runwayTone,
                      },
                      {
                        label: "不降智",
                        value: row.patrol_ok_pct === null ? "未知" : formatPct(row.patrol_ok_pct, 1),
                        tone: row.patrol_ok_pct === null ? "muted" : "neutral",
                      },
                    ]}
                    tags={
                      <>
                        <Badge variant="soft" tone={row.mismatch ? "warn" : "neutral"}>{row.rate_label || "未知"}</Badge>
                        {row.kind === "official" && row.window_5h_reset_at && (
                          <Badge variant="tag">{row.window_5h_reset_at} 重置</Badge>
                        )}
                      </>
                    }
                    actions={canSyncRate && row.mismatch ? (
                      <Button size="sm" variant="outline" onClick={() => onSyncRate(row)}>同步倍率</Button>
                    ) : undefined}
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
              rowID={row => row.host}
              label="供应商列表"
              stale={stale}
              pinActions={canSyncRate}
              empty={empty}
            />
          </div>
        );
      }}
    </Resource>
  );
}
