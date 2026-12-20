import {useEffect, useMemo, useRef, useState} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {api, describeError, testAccount, type UsageStreamStatus} from "@/lib/http";
import {account, adminOverview, empty, named} from "@/schemas";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  Button,
  ConfirmDialog,
  DataTable,
  EmptyState,
  RemoteTable,
  WorkspaceStage,
  toast,
  useSiteKey,
  withSiteKey,
  type EntityCardResult,
} from "@/ui";
import {ReorderMotion} from "@/ui/primitives/activity-motion";
import {type AccountRow} from "@/features/pool/shared";
import {AddAccountDialog} from "./account-add-dialog";
import {AccountBatch} from "./account-batch";
import {BatchCreateAccountsDialog} from "./account-batch-create";
import {buildAccountColumns} from "./account-columns";
import {needsAttention, useLedgerTotals} from "./account-ledger-summary";
import {AccountWorkspaceHeader, createAccountRowControls} from "./account-controls";
import {AccountCRS} from "./account-crs";
import {AccountData} from "./account-data";
import {
  accountProblem,
  canRefreshBalance,
  isQuotaCapable,
  sortAccounts,
  sortOptions,
  useAccountTelemetry,
  type AccountSort,
} from "./account-helpers";
import {AccountModelsDialog, BulkBindAccountsDialog} from "./account-overlays";

export {AccountDetailWorkspace} from "./account-detail";

export function AccountsWorkspace({queryString = ""}: {queryString?: string}) {
  const siteKey = useSiteKey();
  const access = usePageAccess("accounts", siteKey);
  const canWrite = access.can("write");
  const initial = useMemo(() => new URLSearchParams(queryString), [queryString]);
  const [groupFilter, setGroupFilter] = useState(() => initial.get("group") ?? "");
  const [proxyFilter, setProxyFilter] = useState(() => initial.get("proxy") ?? "");
  const [platform, setPlatform] = useState(() => initial.get("platform") ?? "");
  const [status, setStatus] = useState(() => initial.get("status") ?? "");
  const [typeFilter, setTypeFilter] = useState(() => initial.get("type") ?? "");
  const [search, setSearch] = useState(() => initial.get("search") ?? "");
  const [sort, setSort] = useState<AccountSort>(() => sortOptions.find(option => option.value === initial.get("sort"))?.value ?? "priority");
  const [rowInteraction, setRowInteraction] = useState(false);
  const [rowMenuOpen, setRowMenuOpen] = useState(false);
  const [liveStatus, setLiveStatus] = useState<UsageStreamStatus>("connecting");

  const [revision, revise] = useState(0);
  const [selected, setSelected] = useState<number[]>([]);
  const [rows, setRows] = useState<AccountRow[]>([]);
  const {quotaMap, balanceMap, driftMap, refreshRowTelemetry} = useAccountTelemetry({rows, revision});
  const [modelsAccount, setModelsAccount] = useState<AccountRow>();
  const [results, setResults] = useState<Record<number, EntityCardResult>>({});
  const [busyID, setBusyID] = useState<number>();
  const [addOpen, setAddOpen] = useState(false);
  const [bulkBindOpen, setBulkBindOpen] = useState(false);
  const [crsOpen, setCRSOpen] = useState(false);
  const [batchCreateOpen, setBatchCreateOpen] = useState(false);
  const [accountData, setAccountData] = useState<"import" | "export">();
  const [batchTargets, setBatchTargets] = useState<z.infer<typeof named>[]>();
  const [deleting, setDeleting] = useState<AccountRow | "batch">();
  const deletionTrigger = useRef<HTMLElement>(null);
  const addTrigger = useRef<HTMLButtonElement>(null);

  const debouncedSearch = useDebouncedValue(search.trim(), 240);
  const refresh = () => revise(v => v + 1);
  const [attentionOnly, setAttentionOnly] = useState(false);
  const ledgerHeader = useLedgerTotals(revision);
  const batchAction = useAction();
  const removeAction = useAction();

  useEffect(() => {
    const params = new URLSearchParams(queryString);
    setGroupFilter(params.get("group") ?? "");
    setProxyFilter(params.get("proxy") ?? "");
    setStatus(params.get("status") ?? "");
    setPlatform(params.get("platform") ?? "");
    setTypeFilter(params.get("type") ?? "");
    setSearch(params.get("search") ?? "");
    setSort(sortOptions.find(option => option.value === params.get("sort"))?.value ?? "priority");
  }, [queryString]);

  const overviewPath = withSiteKey("/admin/overview", siteKey);
  const overview = useResource(() => api(overviewPath, adminOverview), overviewPath, true, revision);
  const totals = overview?.value?.accounts;

  const query = useMemo(() => {
    const p = new URLSearchParams();
    if (debouncedSearch) p.set("search", debouncedSearch);
    if (platform) p.set("platform", platform);
    if (status) p.set("status", status);
    if (typeFilter) p.set("type", typeFilter);
    if (groupFilter) p.set("group", groupFilter);
    if (proxyFilter) p.set("proxy_id", proxyFilter);
    if (sort === "activity") p.set("sort_by", "activity");
    const qs = p.toString();
    return "/admin/accounts" + (qs ? "?" + qs : "");
  }, [debouncedSearch, groupFilter, platform, proxyFilter, status, typeFilter, sort]);

  const filtered = Boolean(debouncedSearch || platform || status || typeFilter || groupFilter || proxyFilter);
  function updateAccountQuery(update: Record<string, string>) {
    navigateTo("accounts", {...Object.fromEntries(new URLSearchParams(location.search)), ...update}, true);
  }
  function openAccount(id: number, tab?: string) {
    const params = Object.fromEntries(new URLSearchParams(location.search));
    delete params.inspect;
    navigateTo("accounts", {...params, detail: id, ...(tab ? {tab} : {})});
  }
  useEffect(() => {
    if (search.trim() !== debouncedSearch) return;
    const urlSearch = new URLSearchParams(location.search).get("search") ?? "";
    if (urlSearch !== debouncedSearch) {
      navigateTo("accounts", {...Object.fromEntries(new URLSearchParams(location.search)), search: debouncedSearch}, true);
    }
  }, [debouncedSearch, search]);
  const resetFilters = () => {
    updateAccountQuery({group: "", proxy: "", platform: "", status: "", type: "", search: ""});
  };

  async function act(row: AccountRow, done: string, work: () => Promise<unknown>) {
    if (busyID !== undefined) return;
    setBusyID(row.id);
    setResults(prev => {
      const next = {...prev};
      delete next[row.id];
      return next;
    });
    try {
      await work();
      setResults(prev => ({...prev, [row.id]: {tone: "ok", text: done}}));
      refresh();
    } catch (failure) {
      setResults(prev => ({...prev, [row.id]: {tone: "bad", text: describeError(failure)}}));
    } finally {
      setBusyID(undefined);
    }
  }

  const post = (row: AccountRow, action: string) => api(withSiteKey(`/admin/accounts/${row.id}/${action}`, siteKey), account, "POST", {});
  const probe = (row: AccountRow) =>
    act(row, "测活通过", async () => {
      let last = "";
      await testAccount(row.id, "", state => {
        last = state;
      }, undefined, siteKey);
      if (last !== "passed") throw new Error("测活失败");
    });

  const refreshRow = (row: AccountRow) =>
    act(
      row,
      canRefreshBalance(row) ? "余额与用量已刷新" : isQuotaCapable(row, quotaMap[row.id]) ? "配额已刷新" : "用量已刷新",
      () => refreshRowTelemetry(row),
    );

  function recoverAccount(row: AccountRow) {
    const problem = accountProblem(row);
    if (!problem) return;
    if (problem.action === "edit") { openAccount(row.id); return; }
    void act(row, "已恢复运行状态", () =>
      problem.action === "revert-proxy-fallback" ? api(withSiteKey("/admin/accounts/" + row.id + "/revert-proxy-fallback", siteKey), empty, "POST", {}) :
      problem.action === "temp-unschedulable" ? api(withSiteKey("/admin/accounts/" + row.id + "/temp-unschedulable", siteKey), empty, "DELETE") : post(row, problem.action),
    );
  }

  const {scheduleSwitch, accountRecovery, syncMultiplier, rowActions, rowMore} = createAccountRowControls({
    siteKey,
    canWrite,
    busyID,
    deletionTrigger,
    setRowMenuOpen,
    setModelsAccount,
    openAccount,
    act,
    post,
    probe,
    refreshRowTelemetry: refreshRow,
    recoverAccount,
    onRequestDelete: row => { removeAction.clearError(); setDeleting(row); },
    onChanged: refresh,
  });

  const columns = buildAccountColumns({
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
  });

  const emptyState = (
    <EmptyState
      title={filtered ? "没有符合筛选条件的账号" : "还没有上游账号"}
      action={
        filtered
          ? <Button size="sm" variant="outline" onClick={resetFilters}>清除筛选</Button>
          : canWrite
            ? <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}><Plus aria-hidden />添加账号</Button>
            : undefined
      }
    />
  );

  return (
    <>
      <WorkspaceStage flush>
        <AccountWorkspaceHeader
          canWrite={canWrite}
          totals={totals}
          ledgerTotals={ledgerHeader?.totals}
          showProfit={ledgerHeader?.showProfit}
          attentionOnly={attentionOnly}
          onToggleAttention={() => setAttentionOnly(value => !value)}
          platform={platform}
          status={status}
          typeFilter={typeFilter}
          search={search}
          groupFilter={groupFilter}
          proxyFilter={proxyFilter}
          sort={sort}
          selected={selected}
          batchBusy={batchAction.busy}
          batchError={batchAction.error}
          addTrigger={addTrigger}
          deletionTrigger={deletionTrigger}
          onResetFilters={resetFilters}
          onSetStatus={next => updateAccountQuery({status: next})}
          onUpdateQuery={updateAccountQuery}
          onRefresh={refresh}
          onAddOpen={() => setAddOpen(true)}
          onSearchChange={setSearch}
          onCRSOpen={() => setCRSOpen(true)}
          onBatchCreateOpen={() => setBatchCreateOpen(true)}
          onAccountData={setAccountData}
          onBatchFiltered={() => void batchAction.run(async () => {
            const matching = await api(withSiteKey(query.replace("/admin/accounts", "/admin/accounts/batch-targets"), siteKey), z.array(named));
            if (matching.length === 0) throw new Error("没有符合当前筛选条件的账号");
            setBatchTargets(matching);
          })}
          onClearSelected={() => setSelected([])}
          onBulkBindOpen={() => setBulkBindOpen(true)}
          onBatchRun={work => void batchAction.run(work)}
          onDeleteBatch={() => { removeAction.clearError(); setDeleting("batch"); }}
        />

        <div
          className="swift-pane-table account-results"
          onFocusCapture={() => setRowInteraction(true)}
          onBlurCapture={event => { if (!event.currentTarget.contains(event.relatedTarget)) setRowInteraction(false); }}
          onPointerDownCapture={() => setRowInteraction(true)}
          onPointerLeave={() => { if (!document.activeElement?.closest(".account-results")) setRowInteraction(false); }}
        >
          <RemoteTable
            path={query}
            schema={account}
            columns={columns}
            rowID={row => row.id}
            label="上游账号"
            revision={revision}
            onItemsLoaded={setRows}
            livePath="/admin/accounts/stream"
            onLiveStatus={setLiveStatus}
            holdLiveUpdates={rowInteraction || rowMenuOpen || selected.length > 0 || addOpen || batchCreateOpen || bulkBindOpen || crsOpen || !!accountData || !!batchTargets || !!modelsAccount || !!deleting || busyID !== undefined || batchAction.busy}
            empty={emptyState}
            renderItems={(items, stale) => {
              const activityAvailable = liveStatus !== "reconnecting" && liveStatus !== "denied";
              const visible = attentionOnly ? items.filter(needsAttention) : items;
              const ordered = sortAccounts(activityAvailable ? visible : visible.map(row => ({...row, activity_known: false})), sort);
              return (
                <ReorderMotion order={ordered.map(item => item.id).join(",")}>
                  <DataTable
                    label="上游账号"
                    rows={ordered}
                    columns={columns}
                    rowID={row => row.id}
                    onRowClick={row => openAccount(row.id)}
                    selection={canWrite ? {selected, onChange: setSelected} : undefined}
                    stale={stale}
                    motion
                    pinActions
                  />
                </ReorderMotion>
              );
            }}
          />
        </div>
      </WorkspaceStage>

      <AccountModelsDialog accountRow={modelsAccount} onClose={() => setModelsAccount(undefined)} />
      {batchTargets && <AccountBatch targets={batchTargets} onClose={() => setBatchTargets(undefined)} onChanged={refresh} />}
      {crsOpen && <AccountCRS onClose={() => setCRSOpen(false)} onChanged={refresh} />}
      {batchCreateOpen && <BatchCreateAccountsDialog open onClose={() => setBatchCreateOpen(false)} onCreated={refresh} />}
      {accountData && <AccountData mode={accountData} selected={selected} onClose={() => setAccountData(undefined)} onChanged={refresh} />}

      <AddAccountDialog
        open={addOpen}
        revision={revision}
        defaultGroupID={groupFilter ? Number(groupFilter) : undefined}
        defaultProxyID={proxyFilter ? Number(proxyFilter) : undefined}
        onClose={() => setAddOpen(false)}
        onCreated={createdID => { setAddOpen(false); refresh(); if (createdID) openAccount(createdID); }}
        onInlineResourceCreated={refresh}
      />

      <BulkBindAccountsDialog
        open={bulkBindOpen}
        ids={selected}
        revision={revision}
        onClose={() => setBulkBindOpen(false)}
        onSaved={() => { setBulkBindOpen(false); setSelected([]); toast("已更新所选账号的分组与代理"); refresh(); }}
      />

      <ConfirmDialog
        open={!!deleting}
        title="删除上游账号"
        description={
          deleting === "batch"
            ? `确定删除选中的 ${selected.length} 个上游账号吗？删除后无法恢复。`
            : `确定删除「${deleting?.name ?? ""}」吗？删除后无法恢复。`
        }
        confirm="删除"
        busy={removeAction.busy}
        error={removeAction.error}
        finalFocus={() => deletionTrigger.current?.isConnected ? deletionTrigger.current : addTrigger.current}
        onClose={() => setDeleting(undefined)}
        onConfirm={() =>
          void removeAction.run(async () => {
            if (deleting === "batch") {
              await api(withSiteKey("/admin/accounts/batch-delete", siteKey), z.object({deleted: z.number()}), "POST", {ids: selected});
              setSelected([]);
            } else if (deleting) {
              await api(withSiteKey(`/admin/accounts/${deleting.id}`, siteKey), empty, "DELETE");
            }
            setDeleting(undefined);
            refresh();
          })
        }
      />
    </>
  );
}
