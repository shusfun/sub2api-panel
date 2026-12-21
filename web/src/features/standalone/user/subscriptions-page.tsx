import {api} from "@/lib/http";
import {date, entityLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useResource} from "@/lib/requests";
import {
  userSubscriptionProgressListSchema,
  userSubscriptionsListSchema,
} from "@/schemas/user";
import {
  Badge,
  EmptyState,
  InlineStack,
  MeterBar,
  PlatformBadge,
  Resource,
  Stack,
  Status,
} from "@/ui";
import {
  formatUserStatusLabel,
} from "./logic";
import type {UserWindowProgressItem} from "./user-types";

function WindowMeter({label, win}: {label: string; win: UserWindowProgressItem}) {
  return (
    <div className="fleet-kv-cell">
      <InlineStack density="compact" wrap>
        <span className="fleet-kv-k">{label}</span>
        <span className="fleet-spacer" />
        <span className="fleet-sec-hint">
          {moneyMicros(win.used_micros)} / {moneyMicros(win.limit_micros)}
        </span>
      </InlineStack>
      <MeterBar value={win.percentage} label={`${Math.round(win.percentage)}%`} />
      <span className="fleet-sec-hint">
        剩余 {moneyMicros(win.remaining_micros)} · 下次重置 {date(win.resets_at)}
      </span>
    </div>
  );
}

export function StandaloneUserSubscriptionsPage() {
  const progressState = useResource(
    () => api("/user/subscriptions/progress", userSubscriptionProgressListSchema),
    "standalone-user-subscriptions-progress",
  );
  const listState = useResource(
    () => api("/user/subscriptions", userSubscriptionsListSchema),
    "standalone-user-subscriptions-list",
  );

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>我的订阅</h1>
          <p className="fleet-page-summary">
            查看当前生效订阅的到期时间与日、周、月额度使用进度。
          </p>
        </div>
      </header>

      <section className="fleet-section" aria-label="订阅进度">
        <div className="fleet-sec-head">
          <h2>生效订阅与额度进度</h2>
        </div>
        <Resource state={progressState}>
          {data => data.items.length === 0 ? (
            <EmptyState
              title="暂无生效订阅"
              description="当前账号没有生效中的订阅计划，可通过卡密兑换开通。"
            />
          ) : (
            <Stack>
              {data.items.map(item => (
                <article key={item.subscription.id} className="fleet-card fleet-card-pad">
                  <InlineStack density="compact" wrap>
                    {item.subscription.group?.platform && (
                      <PlatformBadge platform={item.subscription.group.platform} />
                    )}
                    <h3>{item.progress.group_name}</h3>
                    <Status
                      value={item.subscription.status}
                      label={formatUserStatusLabel(item.subscription.status)}
                    />
                    <Badge variant="soft" tone="neutral">
                      剩余 {item.progress.expires_in_days} 天
                    </Badge>
                    <span className="fleet-spacer" />
                    <span className="fleet-sec-hint">
                      到期：{date(item.progress.expires_at)}
                    </span>
                  </InlineStack>

                  {(item.progress.daily || item.progress.weekly || item.progress.monthly) ? (
                    <div className="fleet-kv-grid">
                      {item.progress.daily && <WindowMeter label="日额度" win={item.progress.daily} />}
                      {item.progress.weekly && <WindowMeter label="周额度" win={item.progress.weekly} />}
                      {item.progress.monthly && <WindowMeter label="月额度" win={item.progress.monthly} />}
                    </div>
                  ) : (
                    <p className="fleet-sec-hint">该订阅未设置日 / 周 / 月滚动限额。</p>
                  )}
                </article>
              ))}
            </Stack>
          )}
        </Resource>
      </section>

      <section className="fleet-section" aria-label="全部订阅记录">
        <div className="fleet-sec-head">
          <h2>全部订阅记录</h2>
        </div>
        <Resource state={listState}>
          {data => data.items.length === 0 ? (
            <EmptyState title="暂无订阅记录" />
          ) : (
            <Stack>
              {data.items.map(sub => (
                <article key={sub.id} className="fleet-card fleet-card-pad">
                  <InlineStack density="compact" wrap>
                    <strong>{entityLabel(sub.group?.name)}</strong>
                    <Status value={sub.status} label={formatUserStatusLabel(sub.status)} />
                    <span className="fleet-spacer" />
                    <span className="fleet-sec-hint">
                      {date(sub.starts_at)} 至 {date(sub.expires_at)}
                    </span>
                  </InlineStack>
                  <div className="fleet-kv-grid">
                    <div className="fleet-kv-cell">
                      <span className="fleet-kv-k">当日已用</span>
                      <strong>{moneyMicros(sub.daily_usage_micros)}</strong>
                    </div>
                    <div className="fleet-kv-cell">
                      <span className="fleet-kv-k">本周已用</span>
                      <strong>{moneyMicros(sub.weekly_usage_micros)}</strong>
                    </div>
                    <div className="fleet-kv-cell">
                      <span className="fleet-kv-k">本月已用</span>
                      <strong>{moneyMicros(sub.monthly_usage_micros)}</strong>
                    </div>
                    <div className="fleet-kv-cell">
                      <span className="fleet-kv-k">最近更新</span>
                      <span className="fleet-sec-hint">{date(sub.updated_at)}</span>
                    </div>
                  </div>
                </article>
              ))}
            </Stack>
          )}
        </Resource>
      </section>
    </div>
  );
}
