import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {count, currencyMoney, enumLabel} from "@/lib/format";
import {useResource} from "@/lib/requests";
import {paymentDashboardSchema} from "@/schemas";
import {
  DataTable,
  EmptyState,
  EntityLink,
  MetricStrip,
  Panel,
  QuickPills,
  RefreshButton,
  Resource,
  Stack,
  useSiteKey,
  withSiteKey,
  type Column,
} from "@/ui";

type DashboardData = z.infer<typeof paymentDashboardSchema>;

function formatCurrencyMap(m: Record<string, number>): string {
  const entries = Object.entries(m);
  if (entries.length === 0) return currencyMoney(0, "USD");
  return entries.map(([cur, val]) => currencyMoney(val, cur)).join(" · ");
}

const dayOptions = [
  {value: "7", label: "7 天"},
  {value: "30", label: "30 天"},
  {value: "90", label: "90 天"},
] as const;

const methodLabels: Record<string, string> = {
  alipay: "支付宝",
  alipay_direct: "支付宝直连",
  wxpay: "微信支付",
  wxpay_direct: "微信直连",
  easypay: "易支付",
  stripe: "Stripe",
  airwallex: "Airwallex",
};

export function PaymentDashboardPanel() {
  const siteKey = useSiteKey();
  const [days, setDays] = useState("30");
  const [revision, revise] = useState(0);
  const path = withSiteKey(`/admin/payment/dashboard?days=${days}`, siteKey);
  const state = useResource(() => api(path, paymentDashboardSchema), path, true, revision);

  const dailyCols: Column<DashboardData["daily_series"][number]>[] = [
    {id: "date", title: "日期", width: "time", render: r => <span className="code-mono">{r.date}</span>},
    {id: "count", title: "订单数", width: "number", align: "number", render: r => <span className="weir-digits">{count.format(r.count)}</span>},
    {id: "amount", title: "金额", width: "primary", align: "number", render: r => <span className="weir-digits">{formatCurrencyMap(r.amount)}</span>},
  ];

  const methodCols: Column<DashboardData["payment_methods"][number]>[] = [
    {id: "type", title: "支付方式", width: "primary", render: r => methodLabels[r.type] ?? enumLabel(r.type)},
    {id: "count", title: "订单数", width: "number", align: "number", render: r => <span className="weir-digits">{count.format(r.count)}</span>},
    {id: "amount", title: "金额", width: "number", align: "number", render: r => <span className="weir-digits">{formatCurrencyMap(r.amount)}</span>},
  ];

  const topUserCols: Column<{currency: string; user_id: number; email: string; amount: number}>[] = [
    {id: "user", title: "用户", width: "primary", render: r => <EntityLink kind="user" id={r.user_id} label={r.email || `用户 #${r.user_id}`} />},
    {id: "currency", title: "币种", width: "short", render: r => r.currency},
    {id: "amount", title: "支付总额", width: "number", align: "number", render: r => <span className="weir-digits">{currencyMoney(r.amount, r.currency)}</span>},
  ];

  return (
    <Stack>
      <div className="obs-filter-row">
        <QuickPills label="统计周期" value={days} options={dayOptions} onChange={setDays} />
        <div className="obs-filter-spacer">
          <RefreshButton iconOnly size="default" variant="ghost" label="刷新看板" onClick={() => revise(v => v + 1)} />
        </div>
      </div>

      <Resource state={state}>
        {data => {
          const topRows = Object.entries(data.top_users).flatMap(([currency, list]) =>
            list.map(u => ({currency, ...u})),
          );
          return (
            <Stack>
              <MetricStrip
                items={[
                  {id: "today", label: "今日收入", value: formatCurrencyMap(data.today_amount)},
                  {id: "total", label: `近 ${days} 天收入`, value: formatCurrencyMap(data.total_amount)},
                  {id: "avg", label: "客单均价", value: formatCurrencyMap(data.avg_amount)},
                  {id: "counts", label: "今日 / 总单数", value: `${count.format(data.today_count)} / ${count.format(data.total_count)}`},
                  {id: "pending", label: "待支付订单", value: count.format(data.pending_orders)},
                ]}
              />

              <Panel title="支付方式分布">
                <DataTable
                  label="支付方式分布"
                  rows={data.payment_methods}
                  rowID={r => r.type}
                  columns={methodCols}
                  empty={<EmptyState title="暂无支付方式统计" />}
                />
              </Panel>

              <Panel title="每日成交趋势">
                <DataTable
                  label="每日成交趋势"
                  rows={data.daily_series}
                  rowID={r => r.date}
                  columns={dailyCols}
                  empty={<EmptyState title="暂无每日成交数据" />}
                />
              </Panel>

              <Panel title="高额付款用户">
                <DataTable
                  label="高额付款用户"
                  rows={topRows}
                  rowID={r => `${r.currency}-${r.user_id}`}
                  columns={topUserCols}
                  empty={<EmptyState title="暂无用户付款记录" />}
                />
              </Panel>
            </Stack>
          );
        }}
      </Resource>
    </Stack>
  );
}
