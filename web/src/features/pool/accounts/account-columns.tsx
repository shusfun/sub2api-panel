import {type ReactNode} from "react";
import {ExternalLink} from "lucide-react";
import {count, currencyMoney, percent, smartMoney} from "@/lib/format";
import {
  Badge,
  EntityLink,
  EntityResult,
  InlineStack,
  PlanSummary,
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
  resolveAccountJumpURL,
  type BalanceInfo,
} from "./account-helpers";

function runwayShort(hours: number | null | undefined) {
  if (hours == null || !Number.isFinite(hours)) return "";
  if (hours < 48) return `${Math.max(1, Math.round(hours))}h`;
  return `${Math.round(hours / 24)}天`;
}

export function buildAccountColumns({
  results,
  balanceMap,
  groupsOf,
  accountRecovery,
  scheduleSwitch,
  rowActions,
  rowMore,
}: {
  results: Record<number, EntityCardResult>;
  balanceMap: Record<number, BalanceInfo>;
  groupsOf: (row: AccountRow) => {id: number; name: string}[];
  accountRecovery: (row: AccountRow) => ReactNode;
  scheduleSwitch: (row: AccountRow) => ReactNode;
  rowActions: (row: AccountRow, card?: boolean) => ReactNode;
  rowMore: (row: AccountRow, card?: boolean) => ReactNode;
}): Column<AccountRow>[] {
  const columns: Column<AccountRow>[] = [
    {
      id: "name",
      title: "上游账号",
      render: row => {
        const jumpURL = resolveAccountJumpURL(row);
        return (
          <div>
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
            {(results[row.id] || row.notes) && <EntityResult result={results[row.id]} fallback={row.notes} />}
          </div>
        );
      },
    },
    {
      id: "platform",
      title: "平台与接入",
      hideWhenCompact: true,
      render: row => <PlatformBadge platform={row.platform} type={row.type} />,
    },
    {
      id: "relations",
      title: "分组",
      hideWhenNarrow: true,
      render: row => (
        <InlineStack density="compact" className="table-relations" onClick={event => event.stopPropagation()}>
          <PlanSummary label="分组" empty="未绑组" items={groupsOf(row)} />
          {row.proxy_id ? <EntityLink kind="proxy" id={row.proxy_id} label={row.proxy_name || `代理 #${row.proxy_id}`} /> : null}
        </InlineStack>
      ),
    },
    {
      id: "today",
      title: "今日用量",
      hideWhenNarrow: true,
      align: "number",
      render: row =>
        row.today_cost === undefined ? (
          <span className="muted">—</span>
        ) : (
          <span className="weir-digits">
            {count.format(row.today_requests ?? 0)} 次 · {smartMoney(row.today_cost)}
          </span>
        ),
    },
    {
      id: "balance",
      title: "余额 / 对账",
      hideWhenNarrow: true,
      align: "number",
      render: row => {
        const ledger = row.ledger;
        const bal = row.balance?.kind ? row.balance : balanceMap[row.id] ?? row.balance;
        const value = ledger?.balance_usd ?? (bal && bal.kind !== "subscription" ? bal.balance : null);
        const currency = ledger?.balance_usd != null ? "USD" : bal?.currency ?? "USD";
        const runway = runwayShort(ledger?.runway_hours);
        const dev = ledger?.reconcile ? ledger.deviation_pct : null;
        if (value == null && !ledger?.reconcile) return <span className="muted">—</span>;
        return (
          <span className="weir-digits" data-stale={ledger?.stale || bal?.stale || undefined}>
            {value != null ? (
              <>{currencyMoney(value, currency)}{runway && <span className="muted"> · {runway}</span>}</>
            ) : (
              <>{ledger?.actual_today_usd != null ? smartMoney(ledger.actual_today_usd) : "未知"}</>
            )}
            {dev != null && (
              <> <Badge variant="soft" tone={Math.abs(dev) >= 10 ? "bad" : "neutral"}>{(dev > 0 ? "+" : "") + dev.toFixed(0)}%</Badge></>
            )}
          </span>
        );
      },
    },
    {
      id: "watermark",
      title: "配额",
      hideWhenNarrow: true,
      align: "number",
      render: row =>
        row.five_hours_used === null && row.week_used === null ? (
          <span className="muted">—</span>
        ) : (
          <span className="weir-digits">
            {percent(row.five_hours_used)} / {percent(row.week_used)}
          </span>
        ),
    },
    {id: "conc", title: "并发", align: "number", render: row => <span className="weir-digits">{concurrencyLabel(row)}</span>},
    {
      id: "status",
      title: "状态",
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
            ) : (
              <Status value={row.status} />
            )}
            {row.activity_known !== false && row.current_concurrency > 0 && <ActivityWire />}
          </div>
        );
      },
    },
    {id: "sched", title: "调度", align: "center", hideWhenNarrow: true, render: row => <span onClick={event => event.stopPropagation()}>{scheduleSwitch(row)}</span>},
    {id: "ops", title: "", align: "end", render: row => <RowActions>{rowActions(row)}{rowMore(row)}</RowActions>},
  ];
  return columns;
}
