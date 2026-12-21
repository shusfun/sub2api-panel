import {useState} from "react";
import {api} from "@/lib/http";
import {account} from "@/schemas";
import {ledgerAccountSeries, type LedgerAccountSeries} from "@/schemas/ledger";
import {useAction, useResource} from "@/lib/requests";
import {date} from "@/lib/format";
import {fromMicros, money, moneyMicros} from "@/lib/money";
import {Badge, Button, ErrorLine, HeroMetricChart, InlineStack, InsetGroup, InsetRow, Resource, Segmented, toast, useSiteKey, withSiteKey} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";
import {AccountLedgerConnect} from "./account-ledger-connect";
import {AccountLedgerEvents} from "./account-ledger-events";

type Granularity = "hour" | "day";

function bucketLabel(bucket: string, granularity: Granularity) {
  return granularity === "hour" ? bucket.slice(5, 16).replace("T", " ") : bucket.slice(5, 10);
}

function formatRunway(hours: number | null | undefined): string {
  if (hours == null || !Number.isFinite(hours)) return "未知";
  if (hours < 48) return `约 ${Math.max(1, Math.round(hours))} 小时`;
  return `约 ${Math.round(hours / 24)} 天（${Math.round(hours)} 小时）`;
}

// 曲线：上游倍率折算预计花费、实际花费、收入与可撑对比。
function LedgerCurves({value, granularity}: {value: LedgerAccountSeries; granularity: Granularity}) {
  const estimated = value.summary.estimated;
  const s = value.summary;
  const categories = value.points.map(point => bucketLabel(point.bucket, granularity));
  const expectedSeries = value.points.map(point => fromMicros(point.expected_balance_cost_micros + point.expected_subscription_cost_micros));
  const actualSeries = value.points.map(point => fromMicros(point.actual_cost_micros));
  const balanceUsd = fromMicros(s.balance_micros);

  const tabs = [
    {
      id: "ledger",
      label: "折算花费对比",
      value: moneyMicros(s.expected_today_micros),
      categories,
      series: [
        {name: "上游倍率折算预计", kind: "line" as const, values: expectedSeries},
        {name: estimated ? "实际花费（估算）" : "实际花费", kind: "line" as const, values: actualSeries},
        ...(value.show_profit ? [{name: "收入", kind: "line" as const, values: value.points.map(point => fromMicros(point.revenue_micros ?? null))}] : []),
      ],
      format: money,
    },
    ...(balanceUsd != null
      ? [{
          id: "runway",
          label: "真实可撑推算",
          value: formatRunway(s.runway_hours),
          categories,
          series: [
            {
              name: "预计可撑小时",
              kind: "line" as const,
              values: value.points.map((_, idx) => {
                const spend = actualSeries[idx] ?? expectedSeries[idx];
                if (spend == null || spend <= 0 || balanceUsd == null) return null;
                const hourlySpend = granularity === "day" ? spend / 24 : spend;
                return hourlySpend > 0 ? Math.min(8760, Math.round(balanceUsd / hourlySpend)) : null;
              }),
            },
          ],
          format: (v: number | null) => (v == null ? "—" : `${Math.round(v)}h`),
        }]
      : []),
  ];

  return (
    <HeroMetricChart
      tabs={tabs}
      emptyTitle="当前时间窗口暂无账本样本"
    />
  );
}

// 详情「账本」标签：GET /admin/ledger/accounts/{id}?granularity=hour|day。
export function AccountLedger({
  account: acc,
  revision,
  autoExpandConnect,
  onChanged,
}: {
  account: AccountRow;
  revision: number;
  autoExpandConnect?: boolean;
  onChanged: () => void;
}) {
  const siteKey = useSiteKey();
  const [granularity, setGranularity] = useState<Granularity>("day");
  const syncOp = useAction();
  const ledgerPath = withSiteKey(`/admin/ledger/accounts/${acc.id}?granularity=${granularity}`, siteKey);
  const series = useResource(
    () => api(ledgerPath, ledgerAccountSeries),
    ledgerPath,
    true,
    revision,
  );

  return (
    <Resource state={series}>
      {value => {
        const s = value.summary;
        const mismatch = Boolean(s.multiplier_mismatch && s.multiplier != null);
        // 过滤已在指标行直接呈现的同类告警，防止重复徽标。
        const visibleAlerts = s.alerts.filter((alert, index, list) => {
          if (list.findIndex(item => item.kind === alert.kind) !== index) return false;
          if (alert.kind === "deviation" && s.deviation_pct != null) return false;
          if (alert.kind === "runway" && s.runway_hours != null) return false;
          if (alert.kind === "multiplier_change" && mismatch) return false;
          return true;
        });

        return (
          <>
            <InsetGroup title="对账概览">
              {!value.tracked && <InsetRow label="状态"><span className="muted">尚未接入上游账本</span></InsetRow>}
              <InsetRow label="上游余额 / 真实可撑">
                <span className="weir-digits">
                  {moneyMicros(s.balance_micros)}
                  {s.runway_hours != null ? ` · ${formatRunway(s.runway_hours)}` : ""}
                </span>
              </InsetRow>
              <InsetRow label="今日实际 / 折算预计">
                <span className="weir-digits">
                  {moneyMicros(s.actual_today_micros)} / {moneyMicros(s.expected_today_micros)}
                  {s.estimated ? " · 估算" : ""}
                </span>
              </InsetRow>
              {s.deviation_pct != null && (
                <InsetRow label="对账偏差">
                  <InlineStack density="compact">
                    <span className="weir-digits">
                      {s.deviation_micros != null ? `${moneyMicros(s.deviation_micros)} · ` : ""}
                      {(s.deviation_pct > 0 ? "+" : "") + s.deviation_pct.toFixed(1)}%
                    </span>
                    {Math.abs(s.deviation_pct) >= 10 && <Badge variant="soft" tone="bad">偏差偏大</Badge>}
                  </InlineStack>
                </InsetRow>
              )}
              {s.multiplier != null && (
                <InsetRow label="上游 / 本地倍率">
                  <InlineStack wrap density="compact">
                    <span className="weir-digits">×{s.multiplier} / {s.local_multiplier != null ? `×${s.local_multiplier}` : "—"}</span>
                    {mismatch && (
                      <>
                        <Badge variant="soft" tone="warn">本地倍率未同步</Badge>
                        <Button
                          type="button"
                          size="xs"
                          variant="outline"
                          busy={syncOp.busy}
                          onClick={() =>
                            void syncOp.run(async () => {
                              await api(withSiteKey(`/admin/accounts/${acc.id}`, siteKey), account, "PUT", {rate_multiplier: s.multiplier});
                              toast(`已同步本地倍率为 ×${s.multiplier}`);
                              onChanged();
                            })
                          }
                        >
                          一键同步本地倍率
                        </Button>
                      </>
                    )}
                  </InlineStack>
                </InsetRow>
              )}
              {value.show_profit && s.revenue_today_micros != null && s.profit_today_micros != null && (
                <InsetRow label="今日收入 / 毛利">
                  <span className="weir-digits">{moneyMicros(s.revenue_today_micros)} / {moneyMicros(s.profit_today_micros)}</span>
                </InsetRow>
              )}
              {s.sampled_at && <InsetRow label="最近采样"><span className="weir-digits">{date(s.sampled_at)}</span></InsetRow>}
              {visibleAlerts.length > 0 && (
                <InsetRow label="告警">
                  <InlineStack wrap density="compact">
                    {visibleAlerts.map(alert => (
                      <Badge
                        key={alert.kind}
                        variant="soft"
                        tone={alert.kind === "multiplier_change" ? "neutral" : alert.severity === "bad" ? "bad" : alert.severity === "warn" ? "warn" : "neutral"}
                      >
                        {alert.label}
                      </Badge>
                    ))}
                  </InlineStack>
                </InsetRow>
              )}
            </InsetGroup>
            <ErrorLine value={syncOp.error} />

            <InsetGroup title="折算花费与可撑曲线">
              <InsetRow label="统计粒度">
                <Segmented label="账本粒度" value={granularity} options={[["hour", "小时"], ["day", "日"]] as const} onChange={setGranularity} />
              </InsetRow>
            </InsetGroup>
            <LedgerCurves value={value} granularity={granularity} />
            {value.tracked && <AccountLedgerEvents accountID={acc.id} events={value.events} onChanged={onChanged} />}
            {acc.type === "apikey" ? (
              <AccountLedgerConnect account={acc} connection={value.connection} revision={revision} autoExpand={autoExpandConnect} onChanged={onChanged} />
            ) : (
              <InsetGroup title="接入上游账本">
                <InsetRow label="暂不可接入"><span className="muted">仅 API Key 账号支持余额与账本接入</span></InsetRow>
              </InsetGroup>
            )}
          </>
        );
      }}
    </Resource>
  );
}
