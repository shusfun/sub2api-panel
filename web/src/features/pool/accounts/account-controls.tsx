import {type MutableRefObject, type RefObject} from "react";
import {Boxes, Copy as DuplicateIcon, PanelRight, Plus, Trash2, Wrench, Zap} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {account, empty, type adminOverview} from "@/schemas";
import {count} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {type LedgerSummary} from "@/schemas/ledger";
import {navigateTo} from "@/app/route";
import {
  Badge,
  BatchBar,
  Button,
  ErrorLine,
  FilterBar,
  FilterSlot,
  GroupSelect,
  MenuItem,
  MenuSeparator,
  MetricStrip,
  MoreActions,
  PlatformSelect,
  ProxySelect,
  QuickPills,
  RefreshButton,
  RefreshMorphIcon,
  SearchInput,
  SecondaryTableAction,
  Select,
  Status,
  Switch,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {type AccountRow} from "@/features/pool/shared";
import {AccountPrivacyAction, ShadowAccountAction} from "./account-privacy";
import {
  accountProblem,
  canRefreshBalance,
  recoveryLabel,
  sortOptions,
  type AccountSort,
} from "./account-helpers";

const accountStatusPills = [
  {value: "", label: "全部"},
  {value: "error", label: "异常"},
  {value: "rate_limited", label: "限流"},
  {value: "unschedulable", label: "已停调度"},
  {value: "active", label: "正常"},
];

const accountTypeOptions = [
  {value: "", label: "全部类型"},
  {value: "oauth", label: "OAuth"},
  {value: "setup-token", label: "Setup Token"},
  {value: "apikey", label: "API Key"},
  {value: "upstream", label: "上游转发"},
  {value: "bedrock", label: "Bedrock"},
  {value: "service_account", label: "服务账号"},
];

type OverviewAccounts = z.infer<typeof adminOverview>["accounts"];

export function AccountWorkspaceHeader({
  canWrite,
  totals,
  ledgerTotals,
  showProfit = false,
  attentionOnly = false,
  onToggleAttention,
  platform,
  status,
  typeFilter = "",
  search,
  groupFilter,
  proxyFilter,
  sort,
  selected,
  batchBusy,
  batchError,
  addTrigger,
  deletionTrigger,
  onResetFilters,
  onSetStatus,
  onUpdateQuery,
  onRefresh,
  onAddOpen,
  onSearchChange,
  onCRSOpen,
  onBatchCreateOpen,
  onAccountData,
  onBatchFiltered,
  onClearSelected,
  onBulkBindOpen,
  onBatchRun,
  onDeleteBatch,
}: {
  canWrite: boolean;
  totals?: OverviewAccounts;
  ledgerTotals?: LedgerSummary["totals"];
  showProfit?: boolean;
  attentionOnly?: boolean;
  onToggleAttention: () => void;
  platform: string;
  status: string;
  typeFilter?: string;
  search: string;
  groupFilter: string;
  proxyFilter: string;
  sort: AccountSort;
  selected: number[];
  batchBusy: boolean;
  batchError: string;
  addTrigger: RefObject<HTMLButtonElement | null>;
  deletionTrigger: MutableRefObject<HTMLElement | null>;
  onResetFilters: () => void;
  onSetStatus: (next: string) => void;
  onUpdateQuery: (update: Record<string, string>) => void;
  onRefresh: () => void;
  onAddOpen: () => void;
  onSearchChange: (next: string) => void;
  onCRSOpen: () => void;
  onBatchCreateOpen: () => void;
  onAccountData: (mode: "import" | "export") => void;
  onBatchFiltered: () => void;
  onClearSelected: () => void;
  onBulkBindOpen: () => void;
  onBatchRun: (work: () => Promise<void>) => void;
  onDeleteBatch: () => void;
}) {
  const siteKey = useSiteKey();
  const issueCount = totals ? totals.error + totals.rate_limited + totals.overloaded : null;
  return (
    <>
      <MetricStrip
        flush
        items={[
          {id: "total", label: "总账号", value: totals ? count.format(totals.total) : null, onClick: onResetFilters},
          {id: "normal", label: "可调度", value: totals ? count.format(totals.normal) : null, tone: "ok", onClick: () => onSetStatus("active")},
          {
            id: "health",
            label: "异常限流",
            value: issueCount !== null ? count.format(issueCount) : null,
            hint: issueCount && issueCount > 0 ? `异常 ${totals!.error} · 限流 ${totals!.rate_limited} · 过载 ${totals!.overloaded}` : undefined,
            tone: totals && totals.error > 0 ? "bad" : totals && (totals.rate_limited + totals.overloaded) > 0 ? "warn" : "ok",
            onClick: () => onSetStatus(totals && totals.error > 0 ? "error" : "rate_limited"),
          },
          {id: "balance", label: "已接账本总余额", value: ledgerTotals ? moneyMicros(ledgerTotals.balance_micros) : null},
          {id: "upstream-cost", label: "今日上游成本", value: ledgerTotals ? moneyMicros(ledgerTotals.upstream_cost_today_micros) : null},
          ...(showProfit && ledgerTotals?.profit_today_micros != null
            ? [{id: "profit", label: "今日毛利", value: moneyMicros(ledgerTotals.profit_today_micros), tone: (ledgerTotals.profit_today_micros < 0 ? "bad" : "ok") as "bad" | "ok"}]
            : []),
        ]}
      />
      <FilterBar sticky>
        <div className="obs-filter-row">
          <QuickPills label="状态筛选" value={status} options={accountStatusPills} onChange={value => onUpdateQuery({status: value})} />
          <Button size="sm" variant={attentionOnly ? "outline" : "ghost"} aria-pressed={attentionOnly} onClick={onToggleAttention}>需要处理</Button>
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新账号" onClick={onRefresh} />
            <MoreActions label={canWrite ? "导入导出与批量" : "导出"}>
              {canWrite && <MenuItem onSelect={onBatchCreateOpen}>批量创建账号</MenuItem>}
              {canWrite && <MenuItem onSelect={() => onAccountData("import")}>导入配置</MenuItem>}
              <MenuItem onSelect={() => onAccountData("export")}>导出配置</MenuItem>
              {canWrite && (
                <>
                  <MenuSeparator />
                  <MenuItem onSelect={onCRSOpen}>同步 CRS</MenuItem>
                  <MenuItem disabled={batchBusy} onSelect={onBatchFiltered}>批量处理筛选结果</MenuItem>
                </>
              )}
            </MoreActions>
            {canWrite && <Button ref={addTrigger} onClick={onAddOpen}><Plus aria-hidden />添加账号</Button>}
          </div>
        </div>
        <div className="obs-filter-row">
          <SearchInput value={search} onChange={onSearchChange} placeholder="搜索名称或备注" ariaLabel="搜索上游账号" />
          <FilterSlot><PlatformSelect value={platform} onChange={value => onUpdateQuery({platform: value})} /></FilterSlot>
          <FilterSlot><GroupSelect value={groupFilter} placeholder="全部分组" onChange={value => onUpdateQuery({group: value})} /></FilterSlot>
          <FilterSlot><ProxySelect value={proxyFilter} placeholder="全部代理" onChange={value => onUpdateQuery({proxy: value})} /></FilterSlot>
          <FilterSlot>
            <Select aria-label="账号类型" value={typeFilter} onChange={event => onUpdateQuery({type: event.target.value})}>
              {accountTypeOptions.map(item => <option key={item.value} value={item.value}>{item.label}</option>)}
            </Select>
          </FilterSlot>
          <FilterSlot>
            <Select aria-label="账号排序" value={sort} onChange={event => onUpdateQuery({sort: event.target.value})}>
              {sortOptions.map(item => <option key={item.value} value={item.value}>{item.label}</option>)}
            </Select>
          </FilterSlot>
        </div>
        <ErrorLine value={batchError} />
      </FilterBar>

      {canWrite && (
        <BatchBar count={selected.length} onClear={onClearSelected}>
          <Button size="xs" variant="outline" onClick={onBulkBindOpen}>批量参数 / 分组</Button>
          {(
            [
              ["batch-clear-error", "清错", {ids: selected}, "已清错"],
              ["batch-refresh", "刷新凭据", {ids: selected}, "已刷新凭据"],
              ["bulk-update", "暂停调度", {account_ids: selected, schedulable: false}, "已暂停调度"],
              ["bulk-update", "恢复调度", {account_ids: selected, schedulable: true}, "已恢复调度"],
              ["bulk-update", "批量启用", {account_ids: selected, status: "active"}, "已启用"],
              ["bulk-update", "批量停用", {account_ids: selected, status: "inactive"}, "已停用"],
            ] as const
          ).map(([path, label, body, done]) => (
            <Button
              key={label}
              size="xs"
              variant="outline"
              busy={batchBusy}
              onClick={() =>
                onBatchRun(async () => {
                  await api(withSiteKey(`/admin/accounts/${path}`, siteKey), z.object({success: z.number(), failed: z.number()}), "POST", body);
                  toast(`${selected.length} 个账号${done}`);
                  onRefresh();
                })
              }
            >
              {label}
            </Button>
          ))}
          <Button size="xs" variant="destructive" onClick={event => { deletionTrigger.current = event.currentTarget; onDeleteBatch(); }}>
            <Trash2 aria-hidden />删除
          </Button>
        </BatchBar>
      )}
    </>
  );
}

export function createAccountRowControls({
  siteKey = "",
  canWrite,
  busyID,
  deletionTrigger,
  setRowMenuOpen,
  setModelsAccount,
  openAccount,
  act,
  post,
  probe,
  refreshRowTelemetry,
  recoverAccount,
  onRequestDelete,
  onChanged,
}: {
  siteKey?: string;
  canWrite: boolean;
  busyID?: number;
  deletionTrigger: MutableRefObject<HTMLElement | null>;
  setRowMenuOpen: (open: boolean) => void;
  setModelsAccount: (row: AccountRow) => void;
  openAccount: (id: number, tab?: string) => void;
  act: (row: AccountRow, done: string, work: () => Promise<unknown>) => Promise<void>;
  post: (row: AccountRow, action: string) => Promise<unknown>;
  probe: (row: AccountRow) => Promise<void>;
  refreshRowTelemetry: (row: AccountRow) => Promise<void>;
  recoverAccount: (row: AccountRow) => void;
  onRequestDelete: (row: AccountRow) => void;
  onChanged?: () => void;
}) {
  const scheduleSwitch = (row: AccountRow) => canWrite ? (
    <Switch
      hideLabel
      label={`${row.schedulable ? "暂停" : "开启"} ${row.name} 调度`}
      checked={row.schedulable}
      disabled={busyID !== undefined}
      onChange={checked =>
        void act(row, checked ? "已开启调度" : "已暂停调度", () =>
          api(withSiteKey(`/admin/accounts/${row.id}/scheduling`, siteKey), empty, "PUT", {schedulable: checked}),
        )
      }
    />
  ) : (
    <Status value={row.schedulable ? "active" : "suspended"} label={row.schedulable ? "开启" : "暂停"} />
  );

  const accountRecovery = (row: AccountRow) => canWrite ? (
    <Button size="xs" variant="ghost" disabled={busyID !== undefined} onClick={() => recoverAccount(row)}>
      {recoveryLabel(row)}
    </Button>
  ) : null;

  const syncMultiplier = (row: AccountRow, multiplier: number) => canWrite ? (
    <Button
      size="xs"
      variant="outline"
      disabled={busyID !== undefined}
      onClick={() =>
        void act(row, `已同步本地倍率 ×${multiplier}`, () =>
          api(withSiteKey(`/admin/accounts/${row.id}`, siteKey), account, "PUT", {rate_multiplier: multiplier}),
        )
      }
    >
      同步 ×{multiplier}
    </Button>
  ) : null;

  const rowActions = (row: AccountRow) => {
    if (!canWrite) return null;
    const busy = busyID === row.id;
    const blocked = busyID !== undefined && !busy;
    return (
      <Button size="icon-sm" variant="ghost" title="测活" aria-label={`测活 ${row.name}`} busy={busy} disabled={blocked} onClick={() => void probe(row)}>
        <Zap />
      </Button>
    );
  };

  const rowMore = (row: AccountRow) => {
    const problem = accountProblem(row);
    const detail = (
      <Button size="icon-sm" variant="ghost" title="详情" aria-label={`打开 ${row.name} 的详情`} onClick={() => openAccount(row.id)}>
        <PanelRight />
      </Button>
    );
    return (
      <>
        <SecondaryTableAction>{detail}</SecondaryTableAction>
        <MoreActions keepMounted onOpenChange={(open, trigger) => {
          setRowMenuOpen(open);
          if (open) deletionTrigger.current = trigger;
        }} label={`${row.name} 的更多操作`}>
          <MenuItem onSelect={() => openAccount(row.id)}><PanelRight aria-hidden />打开详情</MenuItem>
          <MenuItem onSelect={() => setModelsAccount(row)}><Boxes aria-hidden />查看模型</MenuItem>
          {canWrite && (
            <>
              <MenuItem disabled={busyID !== undefined} onSelect={() => void refreshRowTelemetry(row)}>
                <RefreshMorphIcon />{canRefreshBalance(row) ? "刷新余额与用量" : "刷新配额与用量"}
              </MenuItem>
              <MenuItem disabled={busyID !== undefined} onSelect={() => void act(row, "凭据已刷新", () => post(row, "refresh"))}>刷新凭据</MenuItem>
              {problem && problem.action !== "recover" && problem.action !== "edit" && <MenuItem disabled={busyID !== undefined} onSelect={() => recoverAccount(row)}>{recoveryLabel(row)}</MenuItem>}
              <MenuItem disabled={busyID !== undefined} onSelect={() => void act(row, "已清错并恢复", () => post(row, "recover"))}><Wrench aria-hidden />清错并恢复</MenuItem>
            </>
          )}
          <MenuSeparator />
          <MenuItem onSelect={() => navigateTo("usage", {...(siteKey ? {site: siteKey} : {}), account: row.id})}>查看调用明细</MenuItem>
          {canWrite && (
            <>
              <MenuItem onSelect={() => void act(row, "已复制为新账号", () => post(row, "duplicate"))}><DuplicateIcon aria-hidden />复制账号</MenuItem>
              <MenuItem onSelect={() => void act(row, "已清除限流", () => post(row, "clear-rate-limit"))}>清除限流</MenuItem>
              <MenuItem onSelect={() => void act(row, "已重置配额", () => post(row, "reset-quota"))}>重置配额</MenuItem>
              <AccountPrivacyAction accountId={row.id} onChanged={onChanged} />
              <ShadowAccountAction accountId={row.id} platform={row.platform} type={row.type} onChanged={onChanged} />
              <MenuSeparator />
              <MenuItem tone="bad" onSelect={() => onRequestDelete(row)}><Trash2 aria-hidden />删除账号</MenuItem>
            </>
          )}
        </MoreActions>
      </>
    );
  };

  return {scheduleSwitch, accountRecovery, syncMultiplier, rowActions, rowMore};
}
