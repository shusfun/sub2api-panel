import {Badge, Button, EmptyState, HeroStats, InlineStack, MiniBars, Panel, StatusDot, type HeroStatItem} from "@/ui";
import {durationText} from "@/lib/format";
import {formatMicros, formatRateMicros} from "@/lib/money";
import type {FleetAccountDetail} from "@/schemas/fleet-supply";
import {formatCount, formatPct, formatRunwayDays, hasRateMismatch} from "../supply/supply-helpers";

type AccountTabKey = "overview" | "access" | "models" | "dispatch" | "probe" | "ledger";

export function AccountOverviewTab({
  detail,
  onJumpTab,
}: {
  detail: FleetAccountDetail;
  onJumpTab: (tab: AccountTabKey) => void;
}) {
  const ov = detail.overview;
  const mismatch = hasRateMismatch(ov.rate_micros, ov.upstream_rate_micros, detail.official);
  const officialDiff = detail.official && ov.rate_micros !== null && ov.effective_rate_micros !== null && ov.rate_micros !== ov.effective_rate_micros;

  const stats: HeroStatItem[] = [
    {
      id: "today_cost",
      label: "今日成本",
      value: formatMicros(ov.today_cost_micros),
      delta: mismatch && ov.today_cost_synced_micros !== null
        ? {label: `同步后 ${formatMicros(ov.today_cost_synced_micros)}`, tone: "warn"}
        : undefined,
      hint: ov.today_requests === null ? "请求数未知" : `${formatCount(ov.today_requests)} 次请求`,
    },
    {
      id: "rate",
      label: "账号倍率",
      value: ov.rate_micros === null ? null : formatRateMicros(ov.rate_micros),
      tone: mismatch || officialDiff ? "warn" : "neutral",
      hint: mismatch
        ? `上游实际 ${formatRateMicros(ov.upstream_rate_micros)}`
        : detail.official
          ? (ov.effective_rate_micros !== null ? `实际有效 ${formatRateMicros(ov.effective_rate_micros)}` : "官号按月费折算")
          : ov.upstream_rate_micros !== null
            ? "与上游一致"
            : "上游未提供探测倍率",
    },
    {
      id: "quota",
      label: detail.official ? "5 小时窗口" : "余额",
      value: detail.official
        ? (ov.window_5h_pct === null ? null : formatPct(ov.window_5h_pct))
        : (ov.balance_micros === null ? null : formatMicros(ov.balance_micros)),
      tone: detail.official
        ? (ov.window_5h_pct !== null && ov.window_5h_pct >= 60 ? "warn" : "neutral")
        : (ov.balance_micros !== null && ov.balance_micros < 0 ? "bad" : "neutral"),
      hint: detail.official
        ? [
            ov.window_5h_reset_at ? `${ov.window_5h_reset_at} 重置` : "",
            ov.window_7d_pct !== null && ov.window_7d_pct !== undefined ? `7 天 ${formatPct(ov.window_7d_pct)}` : "",
          ].filter(Boolean).join(" · ") || "按用量窗口计算"
        : ov.balance_micros === null
          ? "未接账本"
          : formatRunwayDays(ov.runway_days),
    },
    {
      id: "success",
      label: "成功率 · 24h",
      value: ov.success_rate_24h_pct === null ? null : formatPct(ov.success_rate_24h_pct, 1),
      tone: ov.success_rate_24h_pct !== null && ov.success_rate_24h_pct < 95 ? "warn" : "neutral",
      hint: `P95 首字 ${durationText(ov.ttft_p95_ms)}`,
    },
  ];

  return (
    <div className="stack">
      <HeroStats items={stats} ariaLabel="账号核心指标" />
      <div className="split-grid-2">
        <Panel
          title="近 24 小时请求"
          subtitle={ov.today_requests === null ? "请求数未知" : `${formatCount(ov.today_requests)} 次`}
        >
          <MiniBars
            values={ov.hourly_requests}
            height={75}
            tone="accent"
            emptyText="没有流量"
            ariaLabel="近 24 小时请求柱状图"
          />
        </Panel>

        <Panel title="最近事件">
          {ov.recent_events.length === 0 ? (
            <EmptyState title="暂无最近事件" description="测活、倍率变更、限流冷却和修改记录会出现在这里。" />
          ) : (
            <div className="stack">
              {ov.recent_events.map((ev, idx) => (
                <InlineStack
                  key={ev.id ?? `${ev.time}-${idx}`}
                  justify="between"
                >
                  <div className="inline-stack min-w-0">
                    <span className="muted code-mono shrink-0">{ev.time}</span>
                    <StatusDot tone={ev.tone === "info" ? "accent" : ev.tone} />
                    <span className="truncate">{ev.message}</span>
                  </div>
                  {ev.action_tab && (
                    <Button size="xs" variant="ghost" onClick={() => onJumpTab(ev.action_tab!)}>
                      去处理
                    </Button>
                  )}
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
