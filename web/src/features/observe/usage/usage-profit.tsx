import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {count, smartMoney} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {empty} from "@/schemas";
import {
  ledgerProfitSummarySchema,
  ledgerSettings,
  type LedgerProfitAccountRow,
  type LedgerProfitUserRow,
} from "@/schemas/ledger";
import {
  Badge, Button, DataTable, EmptyState, EntityLink, ErrorLine, InlineStack,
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
  const revenueLabel = excludeSelfEffective ? "非自用营收" : "总计费营收";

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
    {id: "std", title: "官方标准价", width: "number", align: "number", render: row => smartMoney(row.std_cost_usd)},
    {id: "rev", title: revenueLabel, width: "number", align: "number", render: row => smartMoney(row.external_revenue_usd)},
    {id: "cost", title: "进货成本", width: "number", align: "number", render: row => smartMoney(row.upstream_cost_usd)},
    {
      id: "profit",
      title: "净毛利",
      width: "number",
      align: "number",
      render: row => (
        <Badge variant="soft" tone={row.net_profit_usd >= 0 ? "ok" : "bad"}>
          <span className="weir-digits">{smartMoney(row.net_profit_usd)}</span>
        </Badge>
      ),
    },
    {
      id: "balance",
      title: "当前余额",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{row.balance_usd != null ? smartMoney(row.balance_usd) : "—"}</span>,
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
    {id: "rev", title: "实际扣费", width: "number", align: "number", render: row => smartMoney(row.revenue_usd)},
    {id: "std", title: "官方标准价", width: "number", align: "number", render: row => smartMoney(row.std_cost_usd)},
    {id: "cost", title: "分摊成本", width: "number", align: "number", render: row => smartMoney(row.upstream_cost_usd)},
    {
      id: "profit",
      title: "净毛利",
      width: "number",
      align: "number",
      render: row => (
        <Badge variant="soft" tone={row.net_profit_usd >= 0 ? "ok" : "bad"}>
          <span className="weir-digits">{smartMoney(row.net_profit_usd)}</span>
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
        const discountPct = data.external_std_cost_usd > 0
          ? ((data.external_revenue_usd / data.external_std_cost_usd) * 100).toFixed(1)
          : null;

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
              <RefreshButton size="sm" variant="ghost" label="刷新毛利核算" onClick={refresh} />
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
                  value: smartMoney(data.external_revenue_usd),
                  delta: discountPct ? `相当于官方标准价 ${discountPct}%` : undefined,
                  tone: "accent",
                },
                {
                  id: "std",
                  label: "官方标准价",
                  value: smartMoney(data.external_std_cost_usd),
                  delta: "按官方目录单价折算",
                  tone: "neutral",
                },
                {
                  id: "upstream",
                  label: "上游进货成本",
                  value: smartMoney(data.upstream_cost_usd),
                  delta: `来源：${sourceLabel}`,
                  tone: "cyan",
                },
                {
                  id: "profit",
                  label: "净毛利",
                  value: smartMoney(data.net_profit_usd),
                  delta: data.profit_margin_pct != null ? `毛利率 ${data.profit_margin_pct.toFixed(1)}%` : "毛利率 —",
                  tone: data.net_profit_usd >= 0 ? "ok" : "bad",
                },
                {
                  id: "self-redeem",
                  label: "自用成本 / 卡密实充",
                  value: smartMoney(data.self_upstream_cost_usd),
                  delta: `自用折合 ${smartMoney(data.self_revenue_usd)} · 卡密实充 ${smartMoney(data.redeem_topup_usd)}`,
                  tone: "neutral",
                },
              ]}
            />

            <Panel
              title="按上游站点拆解"
              subtitle="含有效倍率、进货成本、净毛利与真实可撑时长"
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
