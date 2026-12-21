import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {count} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {empty} from "@/schemas";
import {
  ledgerProfitSummarySchema,
  ledgerSettings,
  type LedgerProfitAccountRow,
  type LedgerProfitUserRow,
} from "@/schemas/ledger";
import {
  Badge, Button, DataTable, EmptyState, EntityLink, ErrorLine, InlineStack, InsetGroup, InsetRow,
  KpiStrip, Panel, PlatformBadge, RefreshButton, Resource, Stack, StatusBanner, toast, useSiteKey, withSiteKey, type Column,
} from "@/ui";

const costSourceLabels: Record<string, string> = {
  actual: "实测账本",
  mixed: "实测与估算混合",
  estimated: "按倍率估算",
};

function formatRunway(hours: number | null): string {
  if (hours == null || !Number.isFinite(hours)) return "—";
  if (hours <= 0) return "已耗尽";
  if (hours >= 24) return `${(hours / 24).toFixed(1)} 天`;
  return `${hours.toFixed(1)} 小时`;
}

export function UsageProfitView({
  start,
  end,
  excludeSelf,
}: {
  start: string;
  end: string;
  excludeSelf: boolean;
}) {
  const siteKey = useSiteKey();
  const [revision, revise] = useState(0);
  const toggleAct = useAction();
  const refresh = () => revise(v => v + 1);

  const query = useMemo(() => {
    const p = new URLSearchParams();
    if (start) p.set("start", start);
    if (end) p.set("end", end);
    p.set("exclude_self", excludeSelf ? "true" : "false");
    return p.toString();
  }, [end, excludeSelf, start]);

  const profitPath = withSiteKey(`/admin/billing/profit?${query}`, siteKey);
  const profit = useResource(
    () => api(profitPath, ledgerProfitSummarySchema),
    profitPath,
    true,
    revision,
  );
  const settingsState = useResource(
    () => api("/admin/ledger/settings", ledgerSettings),
    "ledger-settings",
    true,
    revision,
  );

  const currentSettings = settingsState?.value;
  const degraded = profit?.value?.degraded === true;
  const excludeSelfEffective = !degraded && profit?.value?.exclude_self === true;
  const revenueLabel = excludeSelfEffective ? "非自用实扣" : "总计费实扣";

  const toggleSelfUser = (row: LedgerProfitUserRow) => {
    if (!currentSettings) return;
    const prevIDs = currentSettings.excluded_self_user_ids ?? [];
    const nextSelf = !row.is_self;
    const nextIDs = nextSelf
      ? [...new Set([...prevIDs, row.user_id])]
      : prevIDs.filter(id => id !== row.user_id);

    void toggleAct.run(async () => {
      await api("/admin/ledger/settings", empty, "PUT", {
        ...currentSettings,
        excluded_self_user_ids: nextIDs,
      });
      toast(nextSelf ? "已标记为站主自用号" : "已取消站主自用标记");
      refresh();
    });
  };

  const accountColumns = useMemo<Column<LedgerProfitAccountRow>[]>(() => [
    {
      id: "account",
      title: "上游账号",
      width: "primary",
      grow: true,
      render: row => (
        <InlineStack density="compact" wrap>
          <EntityLink kind="account" id={row.account_id} label={row.account_name || `上游账号 ${row.account_id}`} />
          {row.platform && <PlatformBadge platform={row.platform} />}
        </InlineStack>
      ),
    },
    {
      id: "multiplier",
      title: "有效倍率",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{row.effective_multiplier != null ? `${row.effective_multiplier}×` : "—"}</span>,
    },
    {id: "requests", title: "请求数", width: "number", align: "number", render: row => count.format(row.requests)},
    {id: "std", title: "官方标准价", width: "number", align: "number", render: row => moneyMicros(row.std_cost_micros)},
    {id: "rev", title: revenueLabel, width: "number", align: "number", render: row => moneyMicros(row.external_revenue_micros)},
    {id: "cost", title: "进货成本", width: "number", align: "number", render: row => moneyMicros(row.upstream_cost_micros)},
    {
      id: "profit",
      title: "毛利",
      width: "number",
      align: "number",
      render: row => (
        <Badge variant="soft" tone={row.net_profit_micros >= 0 ? "ok" : "bad"}>
          <span className="weir-digits">{moneyMicros(row.net_profit_micros)}</span>
        </Badge>
      ),
    },
    {
      id: "balance",
      title: "当前余额",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{moneyMicros(row.balance_micros)}</span>,
    },
    {
      id: "runway",
      title: "真实可撑",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{formatRunway(row.runway_hours)}</span>,
    },
  ], [revenueLabel]);

  const userColumns = useMemo<Column<LedgerProfitUserRow>[]>(() => [
    {
      id: "user",
      title: "消费用户",
      width: "primary",
      grow: true,
      render: row => <EntityLink kind="user" id={row.user_id} label={row.user_email || `用户 ${row.user_id}`} />,
    },
    {
      id: "role",
      title: "归属",
      width: "status",
      align: "center",
      render: row => (
        <Badge variant="soft" tone={row.is_self ? "warn" : "neutral"}>
          {row.is_self ? "站主自用" : "外部客户"}
        </Badge>
      ),
    },
    {id: "requests", title: "请求数", width: "number", align: "number", render: row => count.format(row.requests)},
    {id: "rev", title: "实际扣费", width: "number", align: "number", render: row => moneyMicros(row.revenue_micros)},
    {id: "std", title: "官方标准价", width: "number", align: "number", render: row => moneyMicros(row.std_cost_micros)},
    {id: "cost", title: "分摊成本", width: "number", align: "number", render: row => moneyMicros(row.upstream_cost_micros)},
    {
      id: "profit",
      title: "毛利",
      width: "number",
      align: "number",
      render: row => (
        <Badge variant="soft" tone={row.net_profit_micros >= 0 ? "ok" : "bad"}>
          <span className="weir-digits">{moneyMicros(row.net_profit_micros)}</span>
        </Badge>
      ),
    },
    {
      id: "ops",
      title: "自用标记",
      width: "action",
      align: "end",
      render: row => (
        <Button
          size="xs"
          variant={row.is_self ? "outline" : "ghost"}
          busy={toggleAct.busy}
          disabled={!currentSettings}
          onClick={() => toggleSelfUser(row)}
        >
          {row.is_self ? "取消自用" : "标为自用"}
        </Button>
      ),
    },
  ], [currentSettings, toggleAct.busy]);

  return (
    <Resource state={profit}>
      {data => {
        const sourceLabel = costSourceLabels[data.upstream_cost_source] ?? "按账本统计";
        const discountPct = data.external_std_cost_micros > 0
          ? ((data.external_revenue_micros / data.external_std_cost_micros) * 100).toFixed(1)
          : null;
        const c = data.concessions;

        return (
          <Stack>
            <div className="usage-section-heading">
              <InlineStack wrap density="compact">
                <span className="text-fine muted weir-digits">核算周期：{data.start} 至 {data.end}</span>
                <Badge variant="soft" tone={data.upstream_cost_source === "actual" ? "ok" : "warn"}>
                  成本口径：{sourceLabel}
                </Badge>
                <Badge variant="tag">
                  {data.degraded
                    ? "降级模式 · 含站主自用（未接只读库）"
                    : data.exclude_self
                      ? `已排除 ${data.excluded_user_ids.length} 个自用号`
                      : "含站主自用统计"}
                </Badge>
              </InlineStack>
              <RefreshButton size="sm" variant="ghost" label="刷新利润核算" onClick={refresh} />
            </div>

            {data.degraded && (
              <StatusBanner
                tone="warn"
                title="当前处于降级统计模式"
                subtitle="未接入官方只读库，营收与成本基于面板账本小时或日汇总估算，暂无法按用户逐一拆解或排除站主自用流量。"
              />
            )}

            <ErrorLine value={toggleAct.error} />

            <KpiStrip
              items={[
                {
                  id: "revenue",
                  label: revenueLabel,
                  value: moneyMicros(data.external_revenue_micros),
                  delta: discountPct ? `相当于官方标准价 ${discountPct}%` : undefined,
                  tone: "accent",
                },
                {
                  id: "upstream",
                  label: "上游账号成本",
                  value: moneyMicros(data.upstream_cost_micros),
                  delta: `来源：${sourceLabel} · 标准价 ${moneyMicros(data.external_std_cost_micros)}`,
                  tone: "cyan",
                },
                {
                  id: "gross-profit",
                  label: "毛利（实扣 − 成本）",
                  value: moneyMicros(data.gross_profit_micros),
                  delta: `让利合计 ${moneyMicros(data.concession_total_micros)}`,
                  tone: data.gross_profit_micros >= 0 ? "ok" : "bad",
                },
                {
                  id: "net-profit",
                  label: "净利（毛利 − 让利）",
                  value: moneyMicros(data.net_profit_micros),
                  delta: data.profit_margin_pct != null ? `净利率 ${data.profit_margin_pct.toFixed(1)}%` : "净利率 —",
                  tone: data.net_profit_micros >= 0 ? "ok" : "bad",
                },
                {
                  id: "self-redeem",
                  label: "自用成本 / 实收",
                  value: moneyMicros(data.self_upstream_cost_micros),
                  delta: `激活实收 ${moneyMicros(data.activated_received_micros)} · 上游充值 ${moneyMicros(data.redeem_topup_micros)}`,
                  tone: "neutral",
                },
              ]}
            />

            <InsetGroup title="让利拆解与来源对账">
              <InsetRow label="折扣（售卖 / 折扣码 / 线下收款差额）">
                <span className="weir-digits">{moneyMicros(c.discount_micros)}</span>
              </InsetRow>
              <InsetRow label="赠送">
                <span className="weir-digits">{moneyMicros(c.gift_micros)}</span>
              </InsetRow>
              <InsetRow label="补偿">
                <span className="weir-digits">{moneyMicros(c.compensation_micros)}</span>
              </InsetRow>
              <InsetRow label="优惠码">
                <span className="weir-digits">{moneyMicros(c.promo_micros)}</span>
              </InsetRow>
              <InsetRow label="邀请附带余额">
                <span className="weir-digits">{moneyMicros(c.invite_micros)}</span>
              </InsetRow>
              {c.clawback_micros !== 0 && (
                <InsetRow label="纠错扣回（冲减让利）">
                  <span className="weir-digits">{moneyMicros(c.clawback_micros)}</span>
                </InsetRow>
              )}
              {data.offline_refund_micros !== 0 && (
                <InsetRow label="线下退款（冲减收入）">
                  <span className="weir-digits">{moneyMicros(data.offline_refund_micros)}</span>
                </InsetRow>
              )}
              <InsetRow label="让利合计">
                <strong className="weir-digits">{moneyMicros(data.concession_total_micros)}</strong>
              </InsetRow>
              <InsetRow label={`未登记来源（${count.format(data.unregistered_count)} 笔）`}>
                <InlineStack density="compact">
                  <Badge variant="soft" tone={data.unregistered_count > 0 ? "warn" : "neutral"}>
                    <span className="weir-digits">{moneyMicros(data.unregistered_micros)}</span>
                  </Badge>
                </InlineStack>
              </InsetRow>
            </InsetGroup>

            <Panel
              title="按上游站点拆解"
              subtitle="含有效倍率、进货成本、毛利与真实可撑时长"
              padded={false}
            >
              <DataTable
                label="上游站点经营拆解"
                rows={data.by_account}
                rowID={row => row.account_id}
                empty={<EmptyState title="该周期内暂无上游账号消费数据" />}
                columns={accountColumns}
              />
            </Panel>

            <Panel
              title="按消费用户拆解"
              subtitle="支持行内一键标记或取消站主自用号，变更后立即持久生效"
              padded={false}
            >
              <DataTable
                label="消费用户经营拆解"
                rows={data.by_user}
                rowID={row => row.user_id}
                empty={<EmptyState title={data.degraded ? "降级模式下暂无分用户明细" : "该周期内暂无用户消费数据"} />}
                columns={userColumns}
              />
            </Panel>
          </Stack>
        );
      }}
    </Resource>
  );
}
