import {Badge, BatchBar, Button, Checkbox, DataCard, DataCardGrid, DataTable, EmptyState, InlineStack, MeterBar, MiniBars, Resource, Status, Switch, type Column, type ListLayout} from "@/ui";
import {formatRateMicros, moneyMicros} from "@/lib/money";
import type {ResourceState} from "@/lib/requests";
import {type CenterSessionInfo} from "@/schemas/auth";
import {canActionAt} from "@/app/page-permissions";
import type {FleetAccount} from "@/schemas/fleet-supply";
import {formatCount, formatPct, hasOfficialRateDeviation, hasRateMismatch, healthLabel, healthToStatusValue} from "./supply-helpers";

export function accountRowKey(row: Pick<FleetAccount, "site_key" | "account_id">): string {
  return `${row.site_key}:${row.account_id}`;
}

export type AccountBatchOperation = "account_test" | "account_sync_rate" | "account_move_group" | "account_disable";

function accountStatusDisplay(row: FleetAccount): {value: string; label: string} {
  const mismatch = hasRateMismatch(row.rate_micros, row.upstream_rate_micros, row.official);
  if (row.status === "ok" && mismatch) return {value: "warn", label: "倍率不一致"};
  const officialDeviation = hasOfficialRateDeviation(row.rate_micros, row.effective_rate_micros, row.official);
  if (row.status === "ok" && officialDeviation) return {value: "warn", label: "倍率偏差"};
  return {value: healthToStatusValue(row.status), label: row.status_text || healthLabel(row.status)};
}

function renderRemain(row: FleetAccount) {
  if (row.official) {
    if (row.window_5h_pct === null) return <span className="muted">未知</span>;
    const tone = row.window_5h_pct >= 85 ? "bad" : row.window_5h_pct >= 60 ? "warn" : "ok";
    return <MeterBar value={row.window_5h_pct} tone={tone} size="sm" label={`5h ${formatPct(row.window_5h_pct)}`} />;
  }
  if (row.balance_micros === null) return <span className="muted">未接账本</span>;
  return (
    <span className={row.balance_micros < 0 ? "feedback" : "weir-digits"} data-tone={row.balance_micros < 0 ? "error" : undefined}>
      {moneyMicros(row.balance_micros)}
    </span>
  );
}

export function AccountsView({
  state,
  layout,
  singleSite,
  session,
  selectedKeys,
  onSelectedKeysChange,
  onOpenAccount,
  onToggleSchedulable,
  togglingKey,
  onBatchAction,
}: {
  state?: ResourceState<{items: FleetAccount[]}>;
  layout: ListLayout;
  singleSite: boolean;
  session?: CenterSessionInfo | null;
  selectedKeys: string[];
  onSelectedKeysChange: (keys: string[]) => void;
  onOpenAccount: (account: FleetAccount) => void;
  onToggleSchedulable: (account: FleetAccount, next: boolean) => void;
  togglingKey: string;
  onBatchAction: (op: AccountBatchOperation, accounts: FleetAccount[]) => void;
}) {
  const canWriteAccount = (row: FleetAccount) => canActionAt(session, "pool.write", row.site_key);

  const toggleOne = (key: string, checked: boolean) => {
    onSelectedKeysChange(
      checked ? [...new Set([...selectedKeys, key])] : selectedKeys.filter(item => item !== key),
    );
  };

  const columns: Column<FleetAccount>[] = [
    {
      id: "name",
      title: "上游账号",
      width: "primary",
      grow: true,
      render: row => (
        <div className="min-w-0">
          <InlineStack density="compact">
            <span className="font-semibold truncate">{row.name}</span>
            {row.official && <Badge variant="secondary">官号</Badge>}
          </InlineStack>
          <div className="muted text-xs truncate">{row.official ? `${row.platform} · 官号` : row.platform}</div>
        </div>
      ),
    },
    ...(singleSite ? [] : [{
      id: "site",
      title: "站点",
      width: "text" as const,
      render: (row: FleetAccount) => <span className="truncate">{row.site_name}</span>,
    }]),
    {
      id: "group",
      title: "分组",
      width: "text",
      render: row => row.group_name || <span className="muted">未分组</span>,
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => {
        const st = accountStatusDisplay(row);
        return <Status value={st.value} label={st.label} />;
      },
    },
    {
      id: "rate",
      title: "账号倍率",
      width: "number",
      align: "number",
      render: row => {
        const mismatch = hasRateMismatch(row.rate_micros, row.upstream_rate_micros, row.official);
        const officialDeviation = hasOfficialRateDeviation(row.rate_micros, row.effective_rate_micros, row.official);
        return (
          <div className="grid justify-items-end">
            <span className={mismatch || officialDeviation ? "weir-digits fleet-tone-warn" : "weir-digits"}>
              {formatRateMicros(row.rate_micros)}
            </span>
            {mismatch && (
              <span className="feedback text-xs" data-tone="neutral">上游 {formatRateMicros(row.upstream_rate_micros)}</span>
            )}
            {!mismatch && row.official && row.effective_rate_micros !== null && (
              <span className={officialDeviation ? "fleet-tone-warn text-xs" : "muted text-xs"}>
                实际 {formatRateMicros(row.effective_rate_micros)}
              </span>
            )}
          </div>
        );
      },
    },
    {
      id: "today_cost",
      title: "今日成本",
      width: "number",
      align: "number",
      render: row => {
        const mismatch = hasRateMismatch(row.rate_micros, row.upstream_rate_micros, row.official);
        return (
          <div className="grid justify-items-end">
            <span className="weir-digits">{moneyMicros(row.today_cost_micros)}</span>
            {mismatch && row.today_cost_synced_micros !== null && (
              <span className="muted text-xs weir-digits">同步后 {moneyMicros(row.today_cost_synced_micros)}</span>
            )}
          </div>
        );
      },
    },
    {
      id: "requests",
      title: "承载请求",
      width: "number",
      align: "number",
      render: row => row.today_requests === null
        ? <span className="muted">未知</span>
        : <span className="weir-digits">{formatCount(row.today_requests)} 次</span>,
    },
    {
      id: "remain",
      title: "剩余",
      width: "meter",
      render: renderRemain,
    },
    {
      id: "priority",
      title: "优先级",
      width: "short",
      align: "center",
      render: row => <Badge variant="tag" className="weir-digits">P{row.priority}</Badge>,
    },
    {
      id: "schedulable",
      title: "调度",
      width: "action",
      align: "center",
      render: row => {
        const key = accountRowKey(row);
        return (
          <Switch
            hideLabel
            checked={row.schedulable}
            disabled={!canWriteAccount(row) || togglingKey === key}
            label={`${row.name} 调度开关`}
            onChange={next => onToggleSchedulable(row, next)}
          />
        );
      },
    },
  ];

  const empty = <EmptyState title="暂无上游账号" description="调整筛选条件或切换站点范围后再试。" />;

  return (
    <Resource
      state={state}
      fallback={layout === "cards" ? <DataCardGrid loading>{null}</DataCardGrid> : undefined}
    >
      {(data, {stale}) => {
        if (!data.items.length) return empty;
        const canSelectAccount = (row: FleetAccount) => canActionAt(session, "batch.execute", row.site_key);
        const canSelectAny = data.items.some(canSelectAccount);
        const selectedSet = new Set(selectedKeys);
        const selectedAccounts = data.items.filter(item => canSelectAccount(item) && selectedSet.has(accountRowKey(item)));
        const canBatchSelected = selectedAccounts.length > 0 && selectedAccounts.every(canSelectAccount);
        const batchBar = canSelectAny ? (
          <BatchBar count={selectedAccounts.length} onClear={() => onSelectedKeysChange([])}>
            <Button size="sm" variant="outline" disabled={!canBatchSelected} onClick={() => onBatchAction("account_test", selectedAccounts)}>
              测活
            </Button>
            <Button size="sm" variant="outline" disabled={!canBatchSelected} onClick={() => onBatchAction("account_sync_rate", selectedAccounts)}>
              同步倍率
            </Button>
            <Button size="sm" variant="outline" disabled={!canBatchSelected} onClick={() => onBatchAction("account_move_group", selectedAccounts)}>
              移到分组
            </Button>
            <Button size="sm" variant="destructive" disabled={!canBatchSelected} onClick={() => onBatchAction("account_disable", selectedAccounts)}>
              停用调度
            </Button>
            {!canBatchSelected && selectedAccounts.length > 0 && (
              <span className="muted text-xs">所选账号包含无批量执行权限的站点</span>
            )}
          </BatchBar>
        ) : null;

        if (layout === "cards") {
          return (
            <div className="stack">
              {batchBar}
              <DataCardGrid ariaLabel="上游账号卡片列表">
                {data.items.map(row => {
                  const key = accountRowKey(row);
                  const selectable = canSelectAccount(row);
                  const checked = selectable && selectedSet.has(key);
                  const st = accountStatusDisplay(row);
                  const mismatch = hasRateMismatch(row.rate_micros, row.upstream_rate_micros, row.official);
                  const officialDeviation = hasOfficialRateDeviation(row.rate_micros, row.effective_rate_micros, row.official);
                  const remainValue = row.official
                    ? (row.window_5h_pct === null ? "未知" : `5h ${formatPct(row.window_5h_pct)}`)
                    : row.balance_micros === null
                      ? "未接账本"
                      : moneyMicros(row.balance_micros);
                  const remainTone = row.official
                    ? (row.window_5h_pct === null ? "muted" : row.window_5h_pct >= 60 ? "warn" : "neutral")
                    : row.balance_micros === null
                      ? "muted"
                      : row.balance_micros < 0
                        ? "bad"
                        : "neutral";
                  return (
                    <DataCard
                      key={key}
                      selected={checked}
                      onClick={() => onOpenAccount(row)}
                      ariaLabel={`查看账号 ${row.name}`}
                      leading={
                        canSelectAny ? (
                          <Checkbox
                            checked={checked}
                            disabled={!selectable}
                            label={`选择账号 ${row.name}`}
                            onChange={next => {
                              if (selectable) toggleOne(key, next);
                            }}
                          />
                        ) : undefined
                      }
                      title={
                        <InlineStack density="compact">
                          <span className="truncate">{row.name}</span>
                          {row.official && <Badge variant="secondary">官号</Badge>}
                        </InlineStack>
                      }
                      subtitle={singleSite ? (row.group_name || "未分组") : `${row.site_name} · ${row.group_name || "未分组"}`}
                      status={<Status value={st.value} label={st.label} />}
                      chartLabel="近 24 小时请求"
                      chartSummary={row.today_requests === null ? "未知" : `${formatCount(row.today_requests)} 次`}
                      chart={
                        <MiniBars
                          values={row.hourly_requests}
                          tone="accent"
                          emptyText="没有流量"
                          ariaLabel={`${row.name} 近 24 小时请求`}
                        />
                      }
                      stats={[
                        {
                          label: "账号倍率",
                          value: formatRateMicros(row.rate_micros),
                          tone: mismatch || officialDeviation ? "warn" : "neutral",
                        },
                        {
                          label: "今日成本",
                          value: moneyMicros(row.today_cost_micros),
                          tone: row.today_cost_micros === null ? "muted" : "neutral",
                        },
                        {
                          label: row.official ? "用量窗口" : "余额",
                          value: remainValue,
                          tone: remainTone,
                        },
                      ]}
                      tags={
                        <>
                          <Badge variant="tag" className="weir-digits">P{row.priority}</Badge>
                          {mismatch && (
                            <Badge variant="soft" tone="warn">
                              上游 {formatRateMicros(row.upstream_rate_micros)}
                              {row.today_cost_synced_micros !== null ? ` · 同步后 ${moneyMicros(row.today_cost_synced_micros)}` : ""}
                            </Badge>
                          )}
                          {!mismatch && row.official && row.effective_rate_micros !== null && (
                            <Badge variant="soft" tone={officialDeviation ? "warn" : "neutral"}>实际 {formatRateMicros(row.effective_rate_micros)}</Badge>
                          )}
                        </>
                      }
                      actions={
                        <InlineStack density="compact">
                          <Switch
                            hideLabel
                            checked={row.schedulable}
                            disabled={!canWriteAccount(row) || togglingKey === key}
                            label={`${row.name} 调度开关`}
                            onChange={next => onToggleSchedulable(row, next)}
                          />
                          <span className="muted text-xs">调度</span>
                        </InlineStack>
                      }
                    />
                  );
                })}
              </DataCardGrid>
            </div>
          );
        }

        return (
          <div className="obs-panel obs-panel-flush">
            {batchBar}
            <DataTable
              columns={columns}
              rows={data.items}
              rowID={accountRowKey}
              label="上游账号列表"
              stale={stale}
              selection={canSelectAny ? {
                selected: selectedKeys,
                onChange: next => onSelectedKeysChange(next),
                canSelectRow: canSelectAccount,
              } : undefined}
              onRowClick={onOpenAccount}
              empty={empty}
            />
          </div>
        );
      }}
    </Resource>
  );
}
