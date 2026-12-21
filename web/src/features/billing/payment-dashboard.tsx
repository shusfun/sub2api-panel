import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {count, entityLabel, enumLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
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
  unknown: "未知",
};

function moneyOrUnknown(micros: number | null): string {
  return micros === null ? "未知" : moneyMicros(micros);
}

export function PaymentDashboardPanel() {
  const siteKey = useSiteKey();
  const [days, setDays] = useState("30");
  const [revision, revise] = useState(0);
  const path = withSiteKey(`/admin/payment/dashboard?days=${days}`, siteKey);
  const state = useResource(() => api(path, paymentDashboardSchema), path, true, revision);

  const dailyCols: Column<DashboardData["daily_series"][number]>[] = [
    {id: "date", title: "日期", width: "time", render: r => <span className="code-mono">{r.date}</span>},
    {id: "count", title: "订单数", width: "number", align: "number", render: r => <span className="weir-digits">{count.format(r.count)}</span>},
    {id: "amount", title: "到账金额", width: "primary", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.amount_micros)}</span>},
    {id: "bonus", title: "其中赠送", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.bonus_amount_micros)}</span>},
    {id: "pay", title: "其中实付（网关）", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.pay_amount_micros)}</span>},
    {id: "refund", title: "退款", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.refund_amount_micros)}</span>},
  ];

  const methodCols: Column<DashboardData["payment_methods"][number]>[] = [
    {id: "type", title: "支付方式", width: "primary", render: r => methodLabels[r.type] ?? enumLabel(r.type)},
    {id: "count", title: "订单数", width: "number", align: "number", render: r => <span className="weir-digits">{count.format(r.count)}</span>},
    {id: "amount", title: "到账金额", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.amount_micros)}</span>},
    {id: "bonus", title: "其中赠送", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.bonus_amount_micros)}</span>},
    {id: "pay", title: "其中实付（网关）", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.pay_amount_micros)}</span>},
  ];

  const topUserCols: Column<DashboardData["top_users"][number]>[] = [
    {id: "user", title: "用户", width: "primary", render: r => <EntityLink kind="user" id={r.user_id} label={entityLabel(r.email)} />},
    {id: "count", title: "订单数", width: "number", align: "number", render: r => <span className="weir-digits">{count.format(r.count)}</span>},
    {id: "amount", title: "到账金额", width: "number", align: "number", render: r => <span className="weir-digits">{moneyMicros(r.amount_micros)}</span>},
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
        {data => (
          <Stack>
            <MetricStrip
              items={[
                {id: "today", label: "今日到账", value: moneyOrUnknown(data.today_amount_micros)},
                {id: "total", label: `近 ${days} 天累计到账`, value: moneyOrUnknown(data.total_amount_micros)},
                {id: "avg", label: "平均到账", value: moneyOrUnknown(data.avg_amount_micros)},
                {id: "bonus", label: "其中赠送", value: moneyOrUnknown(data.bonus_amount_micros)},
                {id: "pay", label: "其中实付（网关）", value: moneyOrUnknown(data.pay_amount_micros)},
                {id: "refund", label: "累计退款", value: moneyOrUnknown(data.refund_amount_micros)},
                {id: "pending", label: "待支付订单", value: data.pending_orders === null ? "未知" : count.format(data.pending_orders)},
              ]}
            />

            <Panel title="支付方式分布">
              <DataTable
                label="支付方式分布"
                rows={data.payment_methods}
                rowID={r => r.type}
                columns={methodCols}
                empty={<EmptyState title="暂无支付方式汇总" />}
              />
            </Panel>

            <Panel title="每日到账序列">
              <DataTable
                label="每日到账序列"
                rows={data.daily_series}
                rowID={r => r.date}
                columns={dailyCols}
                empty={<EmptyState title="暂无每日到账数据" />}
              />
            </Panel>

            <Panel title="高额用户">
              <DataTable
                label="高额用户"
                rows={data.top_users}
                rowID={r => `${r.site_key}:${r.user_id}`}
                columns={topUserCols}
                empty={<EmptyState title="暂无高额用户记录" />}
              />
            </Panel>
          </Stack>
        )}
      </Resource>
    </Stack>
  );
}
