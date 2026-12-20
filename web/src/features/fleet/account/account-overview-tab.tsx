import {Badge, Button, EmptyState, HeroStats, InlineStack, MiniBars, Panel, StatusDot, type HeroStatItem} from "@/ui";
import {durationText} from "@/lib/format";
import {formatMicros, formatRateMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {formatCount, formatPct, formatRunwayDays, hasOfficialRateDeviation} from "../supply/supply-helpers";

type AccountTabKey = "overview" | "access" | "models" | "dispatch" | "probe" | "ledger";

export function AccountOverviewTab({
  detail,
  onJumpTab,
}: {
  detail: FleetAccountDetail;
  onJumpTab: (tab: AccountTabKey) => void;
}) {
  const ov = detail.overview;
  const mismatch = detail.model_compare.mismatch;
  const officialDiff = hasOfficialRateDeviation(ov.rate_micros, ov.effective_rate_micros, ov.official);

  const stats: HeroStatItem[] = [
    {
      id: "today_cost",
      label: "今日成本",
      value: formatMicros(ov.today_cost_micros),
      delta: mismatch
        ? {label: `同步后 ${formatMicros(ov.today_cost_synced_micros)}`, tone: "warn"}
        : undefined,
      hint: `${formatCount(ov.today_requests)} 次请求`,
    },
    {
      id: "rate",
      label: "账号倍率",
      value: formatRateMicros(ov.rate_micros),
      tone: mismatch || officialDiff ? "warn" : "neutral",
      hint: mismatch
        ? `上游实际 ${formatRateMicros(ov.upstream_rate_micros)}`
        : ov.official
          ? (ov.effective_rate_micros !== null ? `实际有效 ${formatRateMicros(ov.effective_rate_micros)}` : "官号按月费折算")
          : ov.upstream_rate_micros !== null
            ? "与上游一致"
            : "上游未提供探测倍率",
    },
    {
      id: "quota",
      label: ov.official ? "5 小时窗口" : "余额",
      value: ov.official
        ? (ov.window_5h_pct === null ? null : formatPct(ov.window_5h_pct))
        : (detail.ledger.balance_micros === null ? null : formatMicros(detail.ledger.balance_micros)),
      tone: ov.official
        ? (ov.window_5h_pct !== null && ov.window_5h_pct >= 60 ? "warn" : "neutral")
        : (detail.ledger.balance_micros !== null && detail.ledger.balance_micros < 0 ? "bad" : "neutral"),
      hint: ov.official
        ? "按用量窗口计算"
        : detail.ledger.balance_micros === null
          ? "未接账本"
          : formatRunwayDays(detail.ledger.runway_days),
    },
    {
      id: "cost_7d",
      label: "7 天成本",
      value: formatMicros(detail.ledger.cost_7d_micros),
      hint: detail.ledger.monthly_fee_micros !== null
        ? `月费 ${formatMicros(detail.ledger.monthly_fee_micros)}`
        : `优先级 P${detail.dispatch.priority}`,
    },
  ];

  return (
    <div className="stack">
      <HeroStats items={stats} ariaLabel="账号核心指标" />
      <div className="split-grid-2">
        <Panel
          title="近 24 小时请求"
          subtitle={`${formatCount(ov.today_requests)} 次`}
        >
          <MiniBars
            values={ov.hourly_requests}
            height={75}
            tone="accent"
            emptyText="没有流量"
            ariaLabel="近 24 小时请求柱状图"
          />
        </Panel>

        <Panel title="最近测活">
          {detail.health_tests.length === 0 ? (
            <EmptyState title="暂无测活记录" description="测活记录由站点 Gate 定期上报。" />
          ) : (
            <div className="stack">
              {detail.health_tests.slice(0, 8).map((ev, idx) => (
                <InlineStack
                  key={`${ev.checked_at}-${idx}`}
                  justify="between"
                >
                  <div className="inline-stack min-w-0">
                    <span className="muted code-mono shrink-0">{ev.checked_at}</span>
                    <StatusDot tone={ev.status === "ok" ? "ok" : ev.status === "warn" ? "warn" : "bad"} />
                    <span className="truncate">{ev.status}</span>
                  </div>
                  <span className="muted weir-digits">{durationText(ev.latency_ms)}</span>
                </InlineStack>
              ))}
            </div>
          )}
        </Panel>
      </div>
      {(mismatch || officialDiff) && (
        <InlineStack wrap>
          <Badge variant="soft" tone="warn">
            {mismatch
              ? `账号倍率 ${formatRateMicros(ov.rate_micros)} 与上游 ${formatRateMicros(ov.upstream_rate_micros)} 不一致`
              : `官号实际有效倍率 ${formatRateMicros(ov.effective_rate_micros)} 与当前配置不一致`}
          </Badge>
          <Button size="sm" variant="outline" onClick={() => onJumpTab("dispatch")}>
            前往调度与防封修正
          </Button>
        </InlineStack>
      )}
    </div>
  );
}
