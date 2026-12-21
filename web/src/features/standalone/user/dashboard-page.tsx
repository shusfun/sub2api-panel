import {useMemo} from "react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {fromMicros, moneyMicros} from "@/lib/money";
import {useResource} from "@/lib/requests";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {
  userProfileSchema,
  userSubscriptionProgressListSchema,
  userUsageStatsSchema,
  userUsageTrendSchema,
  type UserAnnouncement,
  type UserWindowProgressItem,
} from "./user-types";
import {navigatePath, STANDALONE_USER_PATHS} from "@/app/route";
import {
  AreaTrend,
  Badge,
  Button,
  EmptyState,
  HeroStats,
  InlineStack,
  KpiStrip,
  MeterBar,
  MiniBars,
  Resource,
  Stack,
  Status,
  type HeroStatItem,
  type KpiItem,
} from "@/ui";
import {
  buildUsageQuery,
  countUnreadAnnouncements,
  formatUserCount,
  formatUserStatusLabel,
  localIsoDate,
} from "./logic";

function WindowProgressRow({label, win}: {label: string; win: UserWindowProgressItem}) {
  return (
    <div className="fleet-kv-cell">
      <span className="fleet-kv-k">
        {label} · {moneyMicros(win.used_micros)} / {moneyMicros(win.limit_micros)}
      </span>
      <MeterBar
        value={win.percentage}
        label={`${Math.round(win.percentage)}%`}
        size="sm"
      />
      <span className="fleet-sec-hint">
        剩余 {moneyMicros(win.remaining_micros)} · 重置 {date(win.resets_at)}
      </span>
    </div>
  );
}

export function StandaloneUserDashboardPage({
  config,
  session,
  announcements,
  onOpenAnnouncements,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo;
  announcements: readonly UserAnnouncement[];
  onOpenAnnouncements: () => void;
}) {
  const today = useMemo(() => localIsoDate(0), []);
  const start7d = useMemo(() => localIsoDate(-6), []);
  const todayQuery = useMemo(() => buildUsageQuery({startDate: today, endDate: today}), [today]);
  const weekQuery = useMemo(() => buildUsageQuery({startDate: start7d, endDate: today}), [start7d, today]);
  const trendQuery = useMemo(
    () => buildUsageQuery({startDate: start7d, endDate: today, granularity: "day"}),
    [start7d, today],
  );

  const profileState = useResource(
    () => api("/user/profile", userProfileSchema),
    "standalone-user-profile",
  );
  const todayStats = useResource(
    () => api(`/user/usage/stats${todayQuery}`, userUsageStatsSchema),
    `standalone-user-stats-today:${todayQuery}`,
  );
  const weekStats = useResource(
    () => api(`/user/usage/stats${weekQuery}`, userUsageStatsSchema),
    `standalone-user-stats-7d:${weekQuery}`,
  );
  const trendState = useResource(
    () => api(`/user/usage/trend${trendQuery}`, userUsageTrendSchema),
    `standalone-user-trend-7d:${trendQuery}`,
  );
  const subProgress = useResource(
    () => api("/user/subscriptions/progress", userSubscriptionProgressListSchema),
    "standalone-user-sub-progress",
    Boolean(config.features.subscription),
  );

  const unreadCount = countUnreadAnnouncements(announcements);
  const trendPoints = trendState?.value?.trend ?? [];
  const costSeries = trendPoints.map(p => fromMicros(p.actual_cost_micros) ?? 0);
  const totalCostSeries = trendPoints.map(p => fromMicros(p.cost_micros) ?? 0);
  const requestSeries = trendPoints.map(p => p.requests);

  const heroItems: HeroStatItem[] = [
    {
      id: "balance",
      label: "当前余额",
      value: moneyMicros(session.balance_micros),
      hint: profileState?.value
        ? `累计充值 ${moneyMicros(profileState.value.total_recharged_micros)}`
        : "实时账户余额",
      tone: "accent",
    },
    {
      id: "today-cost",
      label: "今日消耗",
      value: todayStats?.value ? moneyMicros(todayStats.value.total_actual_cost_micros) : (todayStats?.loading ? "…" : "未知"),
      hint: todayStats?.value ? `${formatUserCount(todayStats.value.total_requests)} 次请求` : undefined,
      trend: costSeries.length >= 2 ? costSeries : undefined,
    },
    {
      id: "week-cost",
      label: "近 7 天消耗",
      value: weekStats?.value ? moneyMicros(weekStats.value.total_actual_cost_micros) : (weekStats?.loading ? "…" : "未知"),
      hint: weekStats?.value ? `${formatUserCount(weekStats.value.total_requests)} 次请求` : undefined,
      trend: costSeries.length >= 2 ? costSeries : undefined,
    },
    {
      id: "week-tokens",
      label: "近 7 天 Token",
      value: weekStats?.value ? formatUserCount(weekStats.value.total_tokens) : (weekStats?.loading ? "…" : "未知"),
      hint: weekStats?.value ? `均耗 ${Math.round(weekStats.value.average_duration_ms)} ms` : undefined,
      onClick: () => navigatePath(STANDALONE_USER_PATHS.usage),
    },
  ];

  const kpiItems: KpiItem[] = [
    {
      id: "today-tokens",
      label: "今日 Token",
      value: todayStats?.value ? formatUserCount(todayStats.value.total_tokens) : "未知",
      delta: todayStats?.value
        ? `输入 ${formatUserCount(todayStats.value.total_input_tokens)} / 输出 ${formatUserCount(todayStats.value.total_output_tokens)}`
        : undefined,
    },
    {
      id: "frozen",
      label: "冻结余额",
      value: profileState?.value ? moneyMicros(profileState.value.frozen_balance_micros) : "未知",
    },
    {
      id: "limits",
      label: "并发 / RPM 上限",
      value: profileState?.value
        ? `${formatUserCount(profileState.value.concurrency)} / ${formatUserCount(profileState.value.rpm_limit)}`
        : "未知",
    },
    {
      id: "unread",
      label: "未读公告",
      value: formatUserCount(unreadCount),
      tone: unreadCount > 0 ? "accent" : "neutral",
      onClick: onOpenAnnouncements,
      actionLabel: "打开公告列表",
    },
  ];

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>仪表盘</h1>
          <p className="fleet-page-summary">
            账户余额、近 7 天消耗趋势、未读公告与订阅进度。
          </p>
        </div>
        <div className="fleet-page-actions">
          {!config.backend_mode_enabled && (
            <Button onClick={() => navigatePath(STANDALONE_USER_PATHS.keys)}>管理密钥</Button>
          )}
          <Button variant="outline" onClick={() => navigatePath(STANDALONE_USER_PATHS.redeem)}>卡密兑换</Button>
        </div>
      </header>

      <HeroStats items={heroItems} ariaLabel="账户核心指标" />
      <KpiStrip items={kpiItems} />

      <div className="fleet-grid-2">
        <section className="fleet-card fleet-card-pad" aria-label="近 7 天费用与请求趋势">
          <div className="fleet-sec-head">
            <h2>近 7 天趋势</h2>
            <span className="fleet-sec-hint">{start7d} 至 {today}</span>
            <span className="fleet-spacer" />
            <Button variant="ghost" size="sm" onClick={() => navigatePath(STANDALONE_USER_PATHS.usage)}>
              查看明细
            </Button>
          </div>
          <Resource state={trendState}>
            {data => (
              <Stack>
                <div className="fleet-kv-cell">
                  <span className="fleet-kv-k">实扣费用（实线）与原价（虚线）</span>
                  <AreaTrend
                    primary={costSeries}
                    secondary={totalCostSeries}
                    height={91}
                    ariaLabel="近 7 天费用趋势"
                  />
                </div>
                <div className="fleet-kv-cell">
                  <span className="fleet-kv-k">每日请求次数</span>
                  <MiniBars
                    values={requestSeries}
                    height={61}
                    emptyText="近 7 天暂无请求"
                    ariaLabel="近 7 天请求次数柱状图"
                  />
                </div>
                {data.trend.length === 0 && (
                  <p className="fleet-sec-hint">近 7 天暂无用量记录。</p>
                )}
              </Stack>
            )}
          </Resource>
        </section>

        <div className="fleet-side-stack">
          <section className="fleet-card fleet-card-pad" aria-label="未读公告摘要">
            <div className="fleet-sec-head">
              <h2>站点公告</h2>
              {unreadCount > 0 && <Badge variant="soft" tone="info">{unreadCount} 未读</Badge>}
              <span className="fleet-spacer" />
              <Button variant="ghost" size="sm" onClick={onOpenAnnouncements}>
                查看全部
              </Button>
            </div>
            {announcements.length === 0 ? (
              <p className="fleet-sec-hint">暂无站点公告。</p>
            ) : (
              <Stack>
                {announcements.slice(0, 3).map(item => (
                  <div key={item.id} className="fleet-kv-cell">
                    <InlineStack density="compact" wrap>
                      <strong>{item.title}</strong>
                      {!item.read_at && <Badge variant="soft" tone="info">未读</Badge>}
                    </InlineStack>
                    <span className="fleet-sec-hint">{date(item.created_at)}</span>
                  </div>
                ))}
              </Stack>
            )}
          </section>

          {config.features.subscription && (
            <section className="fleet-card fleet-card-pad" aria-label="订阅进度">
              <div className="fleet-sec-head">
                <h2>订阅进度</h2>
                <span className="fleet-spacer" />
                <Button variant="ghost" size="sm" onClick={() => navigatePath(STANDALONE_USER_PATHS.subscriptions)}>
                  全部订阅
                </Button>
              </div>
              <Resource state={subProgress}>
                {res => res.items.length === 0 ? (
                  <EmptyState title="暂无生效订阅" description="可使用卡密兑换或联系管理员开通订阅。" />
                ) : (
                  <Stack>
                    {res.items.slice(0, 2).map(item => (
                      <div key={item.subscription.id} className="fleet-kv-cell">
                        <InlineStack density="compact" wrap>
                          <strong>{item.progress.group_name}</strong>
                          <Status
                            value={item.subscription.status}
                            label={formatUserStatusLabel(item.subscription.status)}
                          />
                          <span className="fleet-sec-hint">剩余 {item.progress.expires_in_days} 天</span>
                        </InlineStack>
                        {item.progress.daily && <WindowProgressRow label="日额度" win={item.progress.daily} />}
                        {item.progress.weekly && <WindowProgressRow label="周额度" win={item.progress.weekly} />}
                        {item.progress.monthly && <WindowProgressRow label="月额度" win={item.progress.monthly} />}
                      </div>
                    ))}
                  </Stack>
                )}
              </Resource>
            </section>
          )}
        </div>
      </div>
    </div>
  );
}
