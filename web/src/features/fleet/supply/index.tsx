import {useMemo, useState} from "react";
import {
  Button,
  FilterBar,
  FilterSlot,
  RefreshButton,
  SearchInput,
  Segmented,
  Select,
  StageHeader,
  ViewToggle,
  WorkspaceStage,
  toast,
  useListLayout,
} from "@/ui";
import {api, describeError} from "@/lib/http";
import {navigatePath, withQuery} from "@/lib/navigation";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {centerSessionSchema, type CenterSessionInfo} from "@/schemas/auth";
import {canActionAny, canActionAt} from "@/app/page-permissions";
import {
  fleetAccountsResponseSchema,
  fleetCommandDispatchSchema,
  fleetGroupsResponseSchema,
  fleetSuppliersResponseSchema,
  type FleetAccount,
  type FleetSupplier,
} from "@/schemas/fleet-supply";
import {AccountsView, accountRowKey, type AccountBatchOperation} from "./accounts-view";
import {GroupsView} from "./groups-view";
import {SuppliersView} from "./suppliers-view";
import {SupplyBatchDialog} from "./supply-batch-dialog";
import {buildScopeParams, hasRateMismatch, useUrlSearchParams} from "./supply-helpers";

export type SupplyViewKey = "supplier" | "accounts" | "groups";

function parseView(raw: string | null | undefined, singleSite: boolean): SupplyViewKey {
  if (raw === "accounts" || raw === "groups") return raw;
  if (raw === "supplier" && !singleSite) return "supplier";
  return singleSite ? "accounts" : "supplier";
}

export function SupplyPage({
  session: sessionProp,
  site: siteProp,
  tag: tagProp,
  view: viewProp,
  onNavigateAccount,
  onViewChange,
}: {
  session?: CenterSessionInfo | null;
  site?: string;
  tag?: string;
  view?: SupplyViewKey;
  onNavigateAccount?: (account: FleetAccount) => void;
  onViewChange?: (next: SupplyViewKey) => void;
} = {}) {
  const urlParams = useUrlSearchParams();
  const site = (siteProp ?? urlParams.get("site") ?? "").trim();
  const tag = site ? "" : (tagProp ?? urlParams.get("tag") ?? "").trim();
  const singleSite = site.length > 0;
  const activeView = parseView(viewProp ?? urlParams.get("view"), singleSite);

  const sessionState = useResource(() => api("/session", centerSessionSchema), "fleet-session", sessionProp === undefined);
  const session = sessionProp ?? sessionState?.value ?? null;

  const [supplierLayout, setSupplierLayout] = useListLayout("supplier", "cards");
  const [accountsLayout, setAccountsLayout] = useListLayout("accounts", "table");
  const [groupsLayout, setGroupsLayout] = useListLayout("groups", "table");

  const [query, setQuery] = useState("");
  const debouncedQuery = useDebouncedValue(query.trim(), 240);
  const [platformFilter, setPlatformFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [revision, setRevision] = useState(0);
  const [selectedKeys, setSelectedKeys] = useState<string[]>([]);
  const [togglingKey, setTogglingKey] = useState("");
  const [batchOp, setBatchOp] = useState<{op: AccountBatchOperation; accounts: FleetAccount[]} | null>(null);

  const scopeQuery = useMemo(() => buildScopeParams(site, tag), [site, tag]);
  const supplierPath = withQuery("/fleet/suppliers", scopeQuery);
  const accountsPath = withQuery("/fleet/accounts", {
    ...scopeQuery,
    q: debouncedQuery || undefined,
    status: statusFilter || undefined,
    platform: platformFilter || undefined,
  });
  const groupsPath = withQuery("/fleet/groups", {
    ...scopeQuery,
    q: debouncedQuery || undefined,
    platform: platformFilter || undefined,
  });

  const suppliers = useResource(
    () => api(supplierPath, fleetSuppliersResponseSchema),
    supplierPath,
    activeView === "supplier",
    revision,
  );
  const accounts = useResource(
    () => api(accountsPath, fleetAccountsResponseSchema),
    accountsPath,
    activeView === "accounts",
    revision,
  );
  const groups = useResource(
    () => api(groupsPath, fleetGroupsResponseSchema),
    groupsPath,
    activeView === "groups",
    revision,
  );

  const currentLayout = activeView === "supplier"
    ? supplierLayout
    : activeView === "accounts"
      ? accountsLayout
      : groupsLayout;

  const handleLayoutChange = (next: "table" | "cards") => {
    if (activeView === "supplier") setSupplierLayout(next);
    else if (activeView === "accounts") setAccountsLayout(next);
    else setGroupsLayout(next);
  };

  const handleViewChange = (next: SupplyViewKey) => {
    setSelectedKeys([]);
    if (onViewChange) {
      onViewChange(next);
      return;
    }
    navigatePath(withQuery("/supply", {...scopeQuery, view: next}), true);
  };

  const handleOpenAccount = (account: FleetAccount) => {
    if (onNavigateAccount) {
      onNavigateAccount(account);
      return;
    }
    navigatePath(`/supply/accounts/${encodeURIComponent(account.site_key)}/${encodeURIComponent(account.account_id)}`);
  };

  const handleToggleSchedulable = async (account: FleetAccount, next: boolean) => {
    const key = accountRowKey(account);
    setTogglingKey(key);
    try {
      await api(
        `/fleet/accounts/${encodeURIComponent(account.site_key)}/${encodeURIComponent(account.account_id)}/actions`,
        fleetCommandDispatchSchema,
        "POST",
        {action: next ? "enable" : "disable"},
      );
      toast(`${account.name} 已提交${next ? "启用" : "停用"}调度指令`);
      setRevision(v => v + 1);
    } catch (error) {
      toast(describeError(error), "error");
    } finally {
      setTogglingKey("");
    }
  };

  const mismatchedAccounts = useMemo(
    () => (accounts?.value?.items ?? []).filter(a => hasRateMismatch(a.rate_micros, a.upstream_rate_micros, a.official)),
    [accounts?.value?.items],
  );
  const canBatchAny = canActionAny(session, "batch.execute");
  const canBatchMismatched = mismatchedAccounts.length === 0
    ? canBatchAny
    : mismatchedAccounts.every(a => canActionAt(session, "batch.execute", a.site_key));

  const handleSyncSupplierRate = (supplier: FleetSupplier) => {
    const matched = mismatchedAccounts.filter(item => item.name.includes(supplier.host));
    if (matched.length > 0) {
      if (!matched.every(item => canActionAt(session, "batch.execute", item.site_key))) {
        handleViewChange("accounts");
        setQuery(supplier.host);
        toast("所选供应商包含无批量执行权限的站点，请筛选后勾选已授权站点账号", "error");
        return;
      }
      setBatchOp({op: "account_sync_rate", accounts: matched});
      return;
    }
    handleViewChange("accounts");
    setQuery(supplier.host);
    toast(`已筛选 ${supplier.host} 账号，勾选后可批量同步倍率`);
  };

  const mismatchCount = useMemo(() => {
    if (activeView === "accounts") {
      return (accounts?.value?.items ?? []).filter(a => hasRateMismatch(a.rate_micros, a.upstream_rate_micros, a.official)).length;
    }
    return (suppliers?.value?.items ?? []).filter(s => s.mismatch).length;
  }, [accounts?.value?.items, activeView, suppliers?.value?.items]);

  const viewOptions = singleSite
    ? ([["accounts", "按账号"], ["groups", "分组"]] as const)
    : ([["supplier", "按供应商"], ["accounts", "按账号"], ["groups", "分组"]] as const);

  const summaryText = singleSite
    ? `${accounts?.value ? `${accounts.value.items.length} 个账号` : "单站货源"}${mismatchCount > 0 ? ` · ${mismatchCount} 个倍率偏差` : ""}`
    : `${suppliers?.value ? `${suppliers.value.items.length} 个供应商` : "跨站货源"}${mismatchCount > 0 ? ` · ${mismatchCount} 项倍率偏差` : ""}`;

  const refreshing = Boolean(suppliers?.loading || accounts?.loading || groups?.loading);

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <StageHeader
        title={singleSite ? "本站上游" : "货源"}
        meta={<span>{summaryText}</span>}
        actions={
          <>
            <RefreshButton busy={refreshing} onClick={() => setRevision(v => v + 1)} />
            {canBatchAny && activeView === "accounts" && (
              <Button
                size="sm"
                disabled={mismatchedAccounts.length > 0 && !canBatchMismatched}
                onClick={() => {
                  if (!mismatchedAccounts.length) {
                    toast("当前列表没有倍率不一致的账号");
                    return;
                  }
                  setBatchOp({op: "account_sync_rate", accounts: mismatchedAccounts});
                }}
              >
                同步倍率
              </Button>
            )}
          </>
        }
      />

      <WorkspaceStage>
        <FilterBar trailing={<ViewToggle value={currentLayout} onChange={handleLayoutChange} label="货源视图布局" />}>
          <Segmented
            label="货源视图"
            value={activeView}
            options={viewOptions}
            onChange={handleViewChange}
          />
          {activeView !== "supplier" && (
            <>
              <SearchInput
                value={query}
                onChange={next => {
                  setQuery(next);
                  setSelectedKeys([]);
                }}
                placeholder="搜索上游、账号、分组"
                ariaLabel="搜索上游、账号、分组"
              />
              <FilterSlot>
                <Select
                  aria-label="平台筛选"
                  value={platformFilter}
                  onChange={e => {
                    setPlatformFilter(e.target.value);
                    setSelectedKeys([]);
                  }}
                >
                  <option value="">平台：全部</option>
                  <option value="openai">OpenAI</option>
                  <option value="anthropic">Anthropic</option>
                  <option value="gemini">Gemini</option>
                  <option value="grok">Grok</option>
                </Select>
              </FilterSlot>
              {activeView === "accounts" && (
                <FilterSlot>
                  <Select
                    aria-label="状态筛选"
                    value={statusFilter}
                    onChange={e => {
                      setStatusFilter(e.target.value);
                      setSelectedKeys([]);
                    }}
                  >
                    <option value="">状态：全部</option>
                    <option value="ok">正常</option>
                    <option value="warn">需关注</option>
                    <option value="bad">故障</option>
                    <option value="off">已停用</option>
                  </Select>
                </FilterSlot>
              )}
            </>
          )}
        </FilterBar>

        {activeView === "supplier" && (
          <SuppliersView
            state={suppliers}
            layout={supplierLayout}
            canSyncRate={canBatchAny}
            onSyncRate={handleSyncSupplierRate}
          />
        )}

        {activeView === "accounts" && (
          <AccountsView
            state={accounts}
            layout={accountsLayout}
            singleSite={singleSite}
            session={session}
            selectedKeys={selectedKeys}
            onSelectedKeysChange={setSelectedKeys}
            onOpenAccount={handleOpenAccount}
            onToggleSchedulable={handleToggleSchedulable}
            togglingKey={togglingKey}
            onBatchAction={(op, rows) => setBatchOp({op, accounts: rows})}
          />
        )}

        {activeView === "groups" && (
          <GroupsView
            state={groups}
            layout={groupsLayout}
            singleSite={singleSite}
          />
        )}
      </WorkspaceStage>

      <SupplyBatchDialog
        operation={batchOp?.op ?? null}
        accounts={batchOp?.accounts ?? []}
        onClose={() => setBatchOp(null)}
        onDone={() => {
          setSelectedKeys([]);
          setRevision(v => v + 1);
        }}
      />
    </div>
  );
}
