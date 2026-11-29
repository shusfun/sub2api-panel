import {type ReactNode} from "react";
import {ExternalLink} from "lucide-react";
import {count, currencyMoney, smartMoney} from "@/lib/format";
import {navigateTo} from "@/app/route";
import {
  Badge,
  Button,
  Checkbox,
  EllipsisText,
  EntityMeters,
  MeterBar,
  PlatformMonogram,
  StatusDot,
  type EntityCardResult,
} from "@/ui";
import {ActivityWire} from "@/ui/primitives/activity-motion";
import {type AccountRow} from "@/features/pool/shared";
import {
  accountHold,
  accountProblem,
  buildQuotaMeters,
  isQuotaCapable,
  resolveAccountJumpURL,
  type BalanceInfo,
  type CardMode,
  type QuotaDisplay,
  type QuotaInfo,
  type UsageWindow,
  type WindowStat,
} from "./account-helpers";

function runwayText(hours: number | null | undefined) {
  if (hours == null || !Number.isFinite(hours)) return "";
  if (hours < 48) return `可撑 ${Math.max(1, Math.round(hours))}h`;
  return `可撑 ${Math.round(hours / 24)} 天`;
}

function signedPercent(value: number) {
  return (value > 0 ? "+" : "") + value.toFixed(0) + "%";
}

export function AccountCardItem({
  row,
  quota,
  balance,
  win,
  quotaDisplay,
  cachedWin,
  statBusy,
  selected,
  active,
  groups,
  result,
  onSelect,
  onOpen,
  scheduleSwitch,
  recoveryAction,
  actions,
  more,
}: {
  row: AccountRow;
  quota?: QuotaInfo;
  balance?: BalanceInfo;
  mode: CardMode;
  win: UsageWindow;
  quotaDisplay: QuotaDisplay;
  cachedWin?: WindowStat;
  statBusy: boolean;
  selected: boolean;
  active: boolean;
  groups: {id: number; name: string; rate_multiplier?: number}[];
  result?: EntityCardResult;
  onSelect: (next: boolean) => void;
  onOpen: () => void;
  onModeChange: (next: CardMode) => void;
  onWindowChange: (next: UsageWindow) => void;
  scheduleSwitch: ReactNode;
  recoveryAction: ReactNode;
  actions: ReactNode;
  more: ReactNode;
}) {
  const ledger = row.ledger;
  const hasQuota = isQuotaCapable(row, quota);
  const problem = accountProblem(row);
  const hold = accountHold(row);
  const walletBalance = ledger?.balance_usd ?? (balance && balance.kind !== "subscription" ? balance.balance : null);
  const walletCurrency = ledger?.balance_usd != null ? "USD" : balance?.currency ?? "USD";
  const hasWallet = !hasQuota && walletBalance != null;
  const dailyQuota = row.extra?.daily_quota ?? null;
  const stale = Boolean(ledger?.stale || balance?.stale);
  const lowRunway = ledger?.runway_hours != null && ledger.runway_hours < 24;
  const ledgerAlerts = ledger?.alerts ?? [];
  const hasBadAlert = ledgerAlerts.some(a => a.severity === "bad");
  const hasWarnAlert = ledgerAlerts.some(a => a.severity === "warn");

  const cardTone = problem
    ? (problem.tone === "bad" ? "bad" : "warn")
    : hasBadAlert ? "bad" : hasWarnAlert ? "warn" : undefined;

  const statusTone = problem ? (problem.tone === "bad" ? "bad" : "warn") : !row.schedulable ? "neutral" : hold || hasWarnAlert ? "warn" : hasBadAlert ? "bad" : "ok";
  const statusText = problem ? (problem.tone === "bad" ? "异常" : "限流中") : !row.schedulable ? "已停调度" : "正常";

  const reqVal = statBusy ? "…" : cachedWin ? count.format(cachedWin.requests) : "—";
  const costVal = statBusy ? "…" : cachedWin ? smartMoney(cachedWin.cost) : "—";
  const concVal = row.activity_known === false ? "—" : `${row.current_concurrency} / ${row.concurrency || "∞"}`;
  const winLabel = win === "1" ? "今日" : `近 ${win} 天`;

  const originText = [
    groups.length
      ? groups.map(g => (g.rate_multiplier !== undefined ? `${g.name} ×${g.rate_multiplier}` : g.name)).slice(0, 2).join("、") + (groups.length > 2 ? ` +${groups.length - 2}` : "")
      : "未绑组",
    row.proxy_id ? (row.proxy_name || `代理 #${row.proxy_id}`) : "直连",
  ].join(" · ");

  const spent = row.today_cost ?? 0;
  const jumpURL = resolveAccountJumpURL(row);
  const quotaMeters = hasQuota ? buildQuotaMeters(row, quota, quotaDisplay) : [];
  const primaryUsed = hasQuota
    ? (quota?.five_hours?.percent_used ?? row.five_hours_used ?? quota?.week?.percent_used ?? row.week_used ?? quota?.gemini_daily?.percent_used ?? null)
    : null;
  const primaryLabel = (quota?.five_hours || row.five_hours_used !== null)
    ? "5 小时"
    : (quota?.week || row.week_used !== null)
      ? "7 天"
      : quota?.gemini_daily ? "日配额" : "配额";
  const primaryShown = primaryUsed === null ? null : quotaDisplay === "remaining" ? Math.max(0, 100 - primaryUsed) : primaryUsed;
  const primaryTone = primaryUsed === null ? undefined : primaryUsed >= 85 ? "bad" : primaryUsed >= 60 ? "warn" : undefined;

  return (
    <div role="listitem" data-motion-key={row.id}>
      <article
        className="acct-card"
        data-tone={cardTone}
        data-active={active || undefined}
        data-dim={!row.schedulable || undefined}
        onClick={event => {
          if ((event.target as Element).closest("button, a, input, label, [role='switch'], [role='menu']")) return;
          onOpen();
        }}
      >
        <div className="acct-card-head">
          <div className="acct-card-id">
            <PlatformMonogram platform={row.platform} />
            <div className="acct-card-titles">
              {jumpURL ? (
                <a
                  className="acct-card-name acct-card-link"
                  href={jumpURL}
                  target="_blank"
                  rel="noopener noreferrer"
                  title={`打开上游控制台：${jumpURL}`}
                  onClick={event => event.stopPropagation()}
                >
                  <EllipsisText text={row.name} />
                  <ExternalLink className="acct-link-icon" aria-hidden />
                </a>
              ) : (
                <EllipsisText text={row.name} className="acct-card-name" />
              )}
              <span className="acct-card-sub">{row.platform} · {row.type || "apikey"} · #{row.id}</span>
            </div>
          </div>
          <span className="acct-card-status" data-tone={statusTone}>
            <StatusDot tone={statusTone} />
            {statusText}
          </span>
        </div>

        <div className="acct-card-body">
          {problem && (
            <div className="acct-card-problem" data-tone={problem.tone === "bad" ? "bad" : "warn"}>
              <EllipsisText text={problem.label} />
              {recoveryAction}
            </div>
          )}

          {hasQuota ? (
            <div className="acct-wallet">
              <div className="acct-hero-row">
                <div className="acct-hero-primary">
                  <strong className="acct-wallet-value" data-tone={primaryTone}>
                    {primaryShown === null ? "—" : `${primaryShown.toFixed(0)}%`}
                  </strong>
                  <span className="acct-hero-unit">
                    {primaryLabel}{quotaDisplay === "remaining" ? "剩余" : "已用"}
                  </span>
                </div>
                <div className="acct-hero-tags">
                  <span>倍率 ×{row.rate_multiplier}</span>
                  <span>优先级 {row.priority}</span>
                </div>
              </div>
              <div className="acct-well-box">
                <EntityMeters items={quotaMeters} />
              </div>
            </div>
          ) : hasWallet ? (
            <div className="acct-wallet">
              <div className="acct-hero-row">
                <strong className="acct-wallet-value" data-stale={stale || undefined}>
                  {currencyMoney(walletBalance, walletCurrency)}
                </strong>
                <div className="acct-hero-tags">
                  {runwayText(ledger?.runway_hours) && (
                    <span className="acct-runway" data-low={lowRunway || undefined}>{runwayText(ledger?.runway_hours)}</span>
                  )}
                  {ledger?.multiplier != null && (
                    <span className="acct-multiplier" data-drift={ledger.local_multiplier != null && ledger.local_multiplier !== ledger.multiplier || undefined}>
                      上游 ×{ledger.multiplier}
                      {ledger.local_multiplier != null && ledger.local_multiplier !== ledger.multiplier && ` / 本地 ×${ledger.local_multiplier}`}
                    </span>
                  )}
                </div>
              </div>

              {ledger?.reconcile ? (
                <div className="acct-well-strip" data-estimated={ledger.estimated || undefined}>
                  <span>
                    实际 {ledger.actual_today_usd != null ? smartMoney(ledger.actual_today_usd) : "未知"} / 预计 {smartMoney(ledger.expected_today_usd)}
                    {ledger.estimated && " · 估算"}
                  </span>
                  {ledger.deviation_pct != null && (
                    <Badge variant="soft" tone={Math.abs(ledger.deviation_pct) >= 10 ? "bad" : "neutral"}>
                      偏差 {signedPercent(ledger.deviation_pct)}
                    </Badge>
                  )}
                </div>
              ) : (
                <div className="acct-well-strip">
                  <span>{balance?.kind === "key_quota" ? "密钥额度快照" : "上游钱包余额"}</span>
                  <span>倍率 ×{row.rate_multiplier} · 优先级 {row.priority}</span>
                </div>
              )}
            </div>
          ) : (
            <div className="acct-wallet">
              <div className="acct-hero-row">
                <strong className="acct-wallet-value">{smartMoney(spent)}</strong>
                <div className="acct-hero-tags">
                  <span>倍率 ×{row.rate_multiplier}</span>
                  <span>优先级 {row.priority}</span>
                </div>
              </div>
              {dailyQuota != null && dailyQuota > 0 ? (
                <MeterBar
                  size="sm"
                  value={Math.min(100, Math.round((spent / dailyQuota) * 100))}
                  label={`日额度 ${smartMoney(spent)} / ${smartMoney(dailyQuota)}`}
                />
              ) : (
                <div className="acct-well-strip">
                  <span>未接入上游账本</span>
                  <Button
                    size="xs"
                    variant="ghost"
                    onClick={() => navigateTo("accounts", {detail: row.id, tab: "ledger"})}
                  >
                    接入账本 →
                  </Button>
                </div>
              )}
            </div>
          )}

          {ledgerAlerts.length > 0 && (
            <div className="acct-alerts-row">
              {ledgerAlerts.map(alert => (
                <Badge key={alert.kind} variant="soft" tone={alert.severity === "bad" ? "bad" : alert.severity === "warn" ? "warn" : "neutral"}>
                  {alert.label}
                </Badge>
              ))}
            </div>
          )}
        </div>

        <div className="acct-card-metrics">
          <div className="acct-metric"><span>{winLabel}请求</span><strong>{reqVal}</strong></div>
          <div className="acct-metric"><span>{winLabel}扣费</span><strong>{costVal}</strong></div>
          <div className="acct-metric"><span>并发</span><strong>{concVal}</strong></div>
        </div>

        <div className="acct-card-foot">
          <div className="acct-card-origin">
            <Checkbox checked={selected} onChange={onSelect} label={`选择 ${row.name}`} />
            <span className="acct-card-origin-text" title={originText}>{originText}</span>
          </div>
          <div className="acct-card-controls">
            {row.activity_known !== false && row.current_concurrency > 0 && <ActivityWire />}
            {scheduleSwitch}
            {actions}
            {more}
          </div>
        </div>

        {result && (
          <div className="acct-card-result" data-tone={result.tone} role="status">{result.text}</div>
        )}
      </article>
    </div>
  );
}
