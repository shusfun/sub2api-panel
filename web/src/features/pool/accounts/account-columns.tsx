import {type ReactNode} from "react";
import {ExternalLink} from "lucide-react";
import {type AccountModelDrift} from "@/schemas";
import {count, percent} from "@/lib/format";
import {money, moneyMicros} from "@/lib/money";
import {
  Badge,
  Button,
  EntityResult,
  InlineStack,
  PlatformBadge,
  PlatformDot,
  RowActions,
  SecondaryTableAction,
  Status,
  type Column,
  type EntityCardResult,
} from "@/ui";
import {ActivityWire} from "@/ui/primitives/activity-motion";
import {type AccountRow} from "@/features/pool/shared";
import {
  accountProblem,
  concurrencyLabel,
  isQuotaCapable,
  resolveAccountJumpURL,
  type BalanceInfo,
  type QuotaInfo,
} from "./account-helpers";

function runwayShort(hours: number | null | undefined) {
  if (hours == null || !Number.isFinite(hours)) return "";
  if (hours < 48) return `约 ${Math.max(1, Math.round(hours))}h`;
  return `约 ${Math.round(hours / 24)} 天`;
}

export function buildAccountColumns({
  canWrite,
  results,
  quotaMap,
  balanceMap,
  driftMap,
  openAccount,
  accountRecovery,
  syncMultiplier,
  scheduleSwitch,
  rowActions,
  rowMore,
}: {
  canWrite: boolean;
  results: Record<number, EntityCardResult>;
  quotaMap: Record<number, QuotaInfo>;
  balanceMap: Record<number, BalanceInfo>;
  driftMap: Record<number, AccountModelDrift>;
  openAccount: (id: number, tab?: string) => void;
  accountRecovery: (row: AccountRow) => ReactNode;
  syncMultiplier: (row: AccountRow, multiplier: number) => ReactNode;
  scheduleSwitch: (row: AccountRow) => ReactNode;
  rowActions: (row: AccountRow) => ReactNode;
  rowMore: (row: AccountRow) => ReactNode;
}): Column<AccountRow>[] {
  return [
    {
      id: "name",
      title: "上游站点",
      width: "primary",
      render: row => {
        const jumpURL = resolveAccountJumpURL(row);
        const drift = driftMap[row.id];
        return (
          <div>
            <InlineStack density="compact">
              {jumpURL ? (
                <a
                  className="compact-text acct-table-link"
                  href={jumpURL}
                  target="_blank"
                  rel="noopener noreferrer"
                  title={`打开上游控制台：${jumpURL}`}
                  onClick={event => event.stopPropagation()}
                >
                  <PlatformDot platform={row.platform} />
                  <span className="acct-table-link-text">{row.name}</span>
                  <ExternalLink className="acct-link-icon" aria-hidden />
                </a>
              ) : (
                <strong className="compact-text" title={row.name}><PlatformDot platform={row.platform} />{row.name}</strong>
              )}
              {drift && drift.missing_upstream.length > 0 && (
                <Button size="xs" variant="ghost" onClick={event => { event.stopPropagation(); openAccount(row.id, "config"); }}>
                  <Badge variant="soft" tone="bad">下线 {drift.missing_upstream.length}</Badge>
                </Button>
              )}
              {drift && drift.missing_upstream.length === 0 && drift.new_upstream.length > 0 && (
                <Button size="xs" variant="ghost" onClick={event => { event.stopPropagation(); openAccount(row.id, "config"); }}>
                  <Badge variant="soft" tone="ok">新模型 +{drift.new_upstream.length}</Badge>
                </Button>
              )}
            </InlineStack>
            {(results[row.id] || row.notes) && <EntityResult result={results[row.id]} fallback={row.notes} />}
          </div>
        );
      },
    },
    {
      id: "platform",
      title: "平台",
      width: "short",
      hideWhenCompact: true,
      render: row => <PlatformBadge platform={row.platform} type={row.type} />,
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      align: "center",
      render: row => {
        const problem = accountProblem(row);
        return (
          <div className="account-status-cell" onClick={event => event.stopPropagation()}>
            {problem ? (
              <>
                <Badge variant="soft" tone={problem.tone}>{problem.label}</Badge>
                <SecondaryTableAction>{accountRecovery(row)}</SecondaryTableAction>
              </>
            ) : !row.schedulable ? (
              <Status value="suspended" label="已停调度" />
            ) : (
              <Status value={row.status} />
            )}
            {row.activity_known !== false && row.current_concurrency > 0 && <ActivityWire />}
          </div>
        );
      },
    },
    {
      id: "balance",
      title: "上游余额 / 可撑",
      width: "number",
      hideWhenNarrow: true,
      align: "number",
      render: row => {
        const ledger = row.ledger;
        const bal = row.balance?.kind ? row.balance : balanceMap[row.id] ?? row.balance;
        const walletText = ledger?.balance_micros != null
          ? moneyMicros(ledger.balance_micros)
          : bal && bal.kind !== "subscription"
            ? moneyMicros(bal.balance_micros)
            : null;
        const runway = runwayShort(ledger?.runway_hours);
        if (walletText != null) {
          return (
            <span className="weir-digits" data-stale={ledger?.stale || bal?.stale || undefined}>
              {walletText}
              {runway && <span className="muted"> · {runway}</span>}
            </span>
          );
        }
        if (row.type === "apikey" && !ledger?.provider) {
          return canWrite ? (
            <Button size="xs" variant="outline" onClick={event => { event.stopPropagation(); openAccount(row.id, "ledger"); }}>
              未接入 · 接入
            </Button>
          ) : (
            <span className="muted">未接入</span>
          );
        }
        const quota = quotaMap[row.id];
        if (isQuotaCapable(row, quota)) {
          const fiveH = quota?.five_hours?.percent_used ?? row.five_hours_used;
          const week = quota?.week?.percent_used ?? row.week_used;
          if (fiveH !== null || week !== null) {
            return <span className="weir-digits">{percent(fiveH)} / {percent(week)}</span>;
          }
        }
        return <span className="muted">—</span>;
      },
    },
    {
      id: "today",
      title: "今日成本 / 偏差",
      width: "number",
      hideWhenNarrow: true,
      align: "number",
      render: row => {
        const ledger = row.ledger;
        const dev = ledger?.reconcile ? ledger.deviation_pct : null;
        if (row.today_cost_micros === undefined && dev == null) return <span className="muted">—</span>;
        return (
          <InlineStack density="compact">
            <span className="weir-digits">
              {row.today_requests != null ? `${count.format(row.today_requests)}次 · ` : ""}
              {moneyMicros(row.today_cost_micros)}
            </span>
            {dev != null && (
              <Badge variant="soft" tone={Math.abs(dev) >= 10 ? "bad" : "neutral"}>
                {(dev > 0 ? "+" : "") + dev.toFixed(0)}%
              </Badge>
            )}
          </InlineStack>
        );
      },
    },
    {
      id: "conc",
      title: "并发",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{concurrencyLabel(row)}</span>,
    },
    {
      id: "priority_rate",
      title: "优先级 / 倍率",
      width: "number",
      hideWhenNarrow: true,
      align: "number",
      render: row => {
        const ledger = row.ledger;
        const mismatch = Boolean(ledger?.multiplier_mismatch && ledger.multiplier != null);
        return (
          <div onClick={event => event.stopPropagation()}>
            <div className="weir-digits">P{row.priority} · ×{row.rate_multiplier}</div>
            {mismatch && ledger?.multiplier != null && (
              <InlineStack density="compact" justify="end">
                <Badge variant="soft" tone="warn">未同步</Badge>
                {syncMultiplier(row, ledger.multiplier)}
              </InlineStack>
            )}
          </div>
        );
      },
    },
    {
      id: "sched",
      title: "调度",
      width: "status",
      align: "center",
      hideWhenNarrow: true,
      render: row => <span onClick={event => event.stopPropagation()}>{scheduleSwitch(row)}</span>,
    },
    {
      id: "ops",
      title: "",
      width: "action",
      align: "end",
      render: row => <RowActions>{rowActions(row)}{rowMore(row)}</RowActions>,
    },
  ];
}
