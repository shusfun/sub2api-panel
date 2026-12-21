import {useEffect, useMemo, useState} from "react";
import {Bell, ShieldAlert} from "lucide-react";
import {z} from "zod";
import {api, describeError, streamOps, type UsageStreamStatus} from "@/lib/http";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {
  adminOverview, opsAlertEventSchema, opsConcurrencySchema, opsErrorDetailSchema,
  opsErrorRowSchema, opsLiveSchema, opsOverviewSchema, opsRequestRowSchema,
} from "@/schemas";
import {withQuery} from "@/lib/navigation";
import {navigatePath, navigateTo} from "@/app/route";
import {
  AccountSelect, Badge, Button, DashboardSkeleton, FilterBar, FilterSlot, GroupSelect, InlineStack,
  PlatformSelect, QuickPills, RefreshButton, RemoteTable, SearchInput, Segmented, SiteScopeEmptyState, StatusDot, Switch,
  UserSelect, WorkspaceContent, WorkspaceStage, toast, useSiteKey, withSiteKey,
} from "@/ui";
import {OpsAlertsAndSettings} from "./ops-alerts";
import {opsErrorColumns, OpsErrorInspector, opsRequestColumns, type OpsErrorRow, type OpsRequestRow} from "./ops-inspector";
import {OpsLiveOverview} from "./ops-live";
import {OpsSystemLogsPanel} from "./ops-system-logs";
import {OpsSecurityHealthPanel} from "./ops-security-health";

type OpsTab = "live" | "errors" | "alerts" | "logs" | "health";
type ErrorSourceTab = "upstream-errors" | "request-errors" | "requests";

const timeRanges = [
  {value: "5m", label: "5m"},
  {value: "30m", label: "30m"},
  {value: "1h", label: "1h"},
  {value: "6h", label: "6h"},
  {value: "24h", label: "24h"},
] as const;

const statusCodePresets = [
  {value: "", label: "全部状态码"},
  {value: "401", label: "401"},
  {value: "403", label: "403"},
  {value: "429", label: "429"},
  {value: "500,502,503,504,529", label: "5xx"},
] as const;

const streamLabel: Record<UsageStreamStatus, string> = {
  connecting: "连接中",
  live: "实时更新",
  reconnecting: "正在重连",
  paused: "后台已暂停",
  denied: "实时流不可用",
};

interface AccountErrorHotspot {
  key: string;
  accountID: number;
  accountName: string;
  statusCode: number;
  count: number;
  sample: OpsErrorRow;
}

export function OpsWorkspace({
  siteKey: siteKeyProp,
  queryString = "",
  showUpstreamRules = true,
}: {
  siteKey?: string;
  stepUpEnabled?: boolean;
  queryString?: string;
  showUpstreamRules?: boolean;
}) {
  const ambientSiteKey = useSiteKey();
  const siteKey = siteKeyProp ?? ambientSiteKey;
  const initial = useMemo(() => new URLSearchParams(queryString), [queryString]);
  const [tab, setTab] = useState<OpsTab>(() => {
    const t = initial.get("tab");
    if (t === "errors" || t === "requests" || initial.has("request_id") || initial.has("account_id") || initial.has("user_id")) return "errors";
    if (t === "alerts") return "alerts";
    if (t === "logs") return "logs";
    if (t === "health") return "health";
    return "live";
  });
  const [errorSource, setErrorSource] = useState<ErrorSourceTab>(() => {
    if (initial.get("tab") === "requests" || initial.has("request_id")) return "requests";
    if (initial.get("source") === "request-errors") return "request-errors";
    return "upstream-errors";
  });
  const [timeRange, setTimeRange] = useState("1h");
  const [platform, setPlatform] = useState("");
  const [groupID, setGroupID] = useState(() => initial.get("group_id") ?? "");
  const [accountID, setAccountID] = useState(() => initial.get("account_id") ?? "");
  const [userID, setUserID] = useState(() => initial.get("user_id") ?? "");
  const [statusCodes, setStatusCodes] = useState("");
  const [unresolvedOnly, setUnresolvedOnly] = useState(true);
  const [search, setSearch] = useState(() => initial.get("request_id") ?? "");
  const [revision, revise] = useState(0);
  const [live, setLive] = useState<{scope: string; snapshot: z.infer<typeof opsLiveSchema>}>();
  const [streamState, setStreamState] = useState<UsageStreamStatus>("connecting");
  const [inspectedError, setInspectedError] = useState<OpsErrorRow>();
  const [inspectedFromRequests, setInspectedFromRequests] = useState(false);
  const [errorRows, setErrorRows] = useState<OpsErrorRow[]>([]);
  const debouncedSearch = useDebouncedValue(search.trim(), 240);

  useEffect(() => {
    const params = new URLSearchParams(queryString);
    if (params.has("request_id")) {
      setTab("errors");
      setErrorSource("requests");
      setSearch(params.get("request_id") ?? "");
    } else if (params.has("account_id")) {
      setTab("errors");
      setErrorSource("upstream-errors");
      setAccountID(params.get("account_id") ?? "");
    } else if (params.has("user_id")) {
      setTab("errors");
      setUserID(params.get("user_id") ?? "");
    }
  }, [queryString]);

  const scopeParams = useMemo(() => {
    const p = new URLSearchParams({time_range: timeRange});
    if (platform) p.set("platform", platform);
    if (groupID) p.set("group_id", groupID);
    if (siteKey) p.set("site_key", siteKey);
    return p.toString();
  }, [groupID, platform, siteKey, timeRange]);

  const overview = useResource(() => api(withSiteKey("/admin/overview", siteKey), adminOverview), `admin-overview:${siteKey}`, true, revision);
  const opsOverview = useResource(() => api("/admin/ops/overview?" + scopeParams, opsOverviewSchema), "ops-overview:" + scopeParams, true, revision);
  const initialConc = useResource(() => api("/admin/ops/concurrency?" + scopeParams, opsConcurrencySchema), "ops-conc:" + scopeParams, true, revision);
  const events = useResource(
    () => api(withSiteKey("/admin/ops/alert-events?status=firing", siteKey), z.array(opsAlertEventSchema)),
    `ops-firing-alerts:${siteKey}`,
    Boolean(siteKey),
    revision,
  );

  useEffect(() => {
    const controller = new AbortController();
    void streamOps("/admin/ops/stream?" + scopeParams, snapshot => setLive({scope: scopeParams, snapshot}), setStreamState, controller.signal);
    return () => controller.abort();
  }, [scopeParams, revision]);

  const snapshot = live?.scope === scopeParams ? live.snapshot : undefined;
  const conc = snapshot ?? (initialConc?.stale ? undefined : initialConc?.value);
  const dash = overview?.value;
  const ops = snapshot?.charts ?? (opsOverview?.stale ? undefined : opsOverview?.value);
  const firingCount = events?.value?.length ?? 0;
  const badAccounts = (dash?.accounts.error ?? 0) + (dash?.accounts.rate_limited ?? 0) + (dash?.accounts.overloaded ?? 0);

  const errorListPath = useMemo(() => {
    const p = new URLSearchParams({time_range: timeRange});
    if (platform) p.set("platform", platform);
    if (groupID) p.set("group_id", groupID);
    if (accountID) p.set("account_id", accountID);
    if (userID) p.set("user_id", userID);
    if (errorSource !== "requests") {
      if (statusCodes) p.set("status_codes", statusCodes);
      if (unresolvedOnly) p.set("resolved", "false");
    }
    if (debouncedSearch) {
      if (errorSource === "requests") p.set("request_id", debouncedSearch);
      else p.set("q", debouncedSearch);
    }
    return withSiteKey(`/admin/ops/${errorSource}?${p.toString()}`, siteKey);
  }, [accountID, debouncedSearch, errorSource, groupID, platform, siteKey, statusCodes, timeRange, unresolvedOnly, userID]);

  const hotspots = useMemo<AccountErrorHotspot[]>(() => {
    if (errorSource === "requests" || errorRows.length === 0) return [];
    const map = new Map<string, AccountErrorHotspot>();
    for (const row of errorRows) {
      if (!row.account_id) continue;
      const code = row.upstream_status_code ?? row.status_code;
      const key = `${row.account_id}:${code}`;
      const existing = map.get(key);
      if (existing) {
        existing.count += 1;
      } else {
        map.set(key, {
          key,
          accountID: row.account_id,
          accountName: row.account_name || `上游账号 ${row.account_id}`,
          statusCode: code,
          count: 1,
          sample: row,
        });
      }
    }
    return [...map.values()].sort((a, b) => b.count - a.count || a.accountID - b.accountID).slice(0, 4);
  }, [errorRows, errorSource]);

  const inspectStatusCode = (code: number) => {
    setTab("errors");
    setErrorSource("upstream-errors");
    setStatusCodes(code >= 500 ? "500,502,503,504,529" : String(code));
    setInspectedError(undefined);
  };

  const openRequestError = async (row: OpsRequestRow) => {
    if (!row.error_id) {
      toast("该请求正常完成，无关联报错记录");
      return;
    }
    try {
      const detail = await api(withSiteKey(`/admin/ops/request-errors/${row.error_id}`, siteKey), opsErrorDetailSchema);
      setInspectedFromRequests(true);
      setInspectedError(detail);
    } catch (err) {
      toast(describeError(err), "error");
    }
  };

  const errIdx = !inspectedFromRequests && inspectedError ? errorRows.findIndex(r => r.id === inspectedError.id) : -1;
  const inspectorOpen = tab === "errors" && !!siteKey && !!inspectedError;

  return (
    <WorkspaceStage
      flush
      inspectorOpen={inspectorOpen}
      inspector={
        <OpsErrorInspector
          siteKey={siteKey}
          open={inspectorOpen}
          errorRow={inspectedError}
          errorSource={inspectedFromRequests ? "request-errors" : errorSource}
          onClose={() => { setInspectedError(undefined); setInspectedFromRequests(false); }}
          onPrev={errIdx > 0 ? () => setInspectedError(errorRows[errIdx - 1]) : undefined}
          onNext={errIdx >= 0 && errIdx < errorRows.length - 1 ? () => setInspectedError(errorRows[errIdx + 1]) : undefined}
          onUpdated={next => { setInspectedError(next); revise(v => v + 1); }}
          onRefresh={() => revise(v => v + 1)}
        />
      }
    >
      <FilterBar sticky>
        <div className="obs-filter-row">
          <Segmented
            label="监控视图切换"
            value={tab}
            options={[["live", "运行态势"], ["errors", "故障处置"], ["alerts", "告警与策略"], ["logs", "系统日志"], ["health", "入口与缓存"]] as const}
            onChange={next => {
              setTab(next);
              setInspectedError(undefined);
              const nextParams = Object.fromEntries(new URLSearchParams(queryString));
              if (next === "live") delete nextParams.tab;
              else nextParams.tab = next;
              navigatePath(withQuery(location.pathname, nextParams), true);
            }}
          />
          {tab !== "alerts" && (
            <>
              <QuickPills label="时间窗" value={timeRange} options={timeRanges} onChange={setTimeRange} />
              {(tab === "live" || tab === "errors") && (
                <>
                  <FilterSlot><PlatformSelect value={platform} onChange={setPlatform} /></FilterSlot>
                  <FilterSlot><GroupSelect value={groupID} onChange={setGroupID} /></FilterSlot>
                </>
              )}
            </>
          )}
          <div className="obs-filter-spacer">
            <InlineStack density="compact" className="text-fine muted" role="status">
              <StatusDot tone={streamState === "live" ? "ok" : streamState === "denied" ? "bad" : "warn"} />
              {streamLabel[streamState]}
            </InlineStack>
            {showUpstreamRules && (
              <Button variant="ghost" size="sm" onClick={() => navigateTo("upstream-rules")}>
                <ShieldAlert aria-hidden />上游规则
              </Button>
            )}
            {tab !== "live" && badAccounts > 0 && (
              <Button variant="outline" size="sm" onClick={() => navigateTo("accounts", {status: "error"})}>异常账号 {badAccounts}</Button>
            )}
            {tab !== "live" && firingCount > 0 && (
              <Button variant="outline" size="sm" onClick={() => setTab("alerts")}><Bell aria-hidden />活跃告警 {firingCount}</Button>
            )}
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新监控" onClick={() => revise(v => v + 1)} />
          </div>
        </div>

        {tab === "errors" && (
          <div className="obs-filter-row">
            <Segmented
              label="日志数据源"
              value={errorSource}
              options={[["upstream-errors", "上游报错"], ["request-errors", "客户端报错"], ["requests", "全量请求"]] as const}
              onChange={next => { setErrorSource(next); setInspectedError(undefined); setInspectedFromRequests(false); }}
            />
            {errorSource !== "requests" && (
              <>
                <QuickPills label="状态码筛选" value={statusCodes} options={statusCodePresets} onChange={setStatusCodes} />
                <label className="inline-stack cursor-pointer" data-density="compact">
                  <Switch label="仅看未处理" checked={unresolvedOnly} onChange={setUnresolvedOnly} />
                  <span className="text-meta whitespace-nowrap">仅看未处理</span>
                </label>
              </>
            )}
            <SearchInput value={search} onChange={setSearch} placeholder="搜请求编号或模型…" ariaLabel="搜索请求编号或模型" />
            <FilterSlot><AccountSelect value={accountID} onChange={setAccountID} /></FilterSlot>
            <FilterSlot><UserSelect value={userID} onChange={v => setUserID(v)} /></FilterSlot>
          </div>
        )}

        {tab === "errors" && hotspots.length > 0 && (
          <div className="obs-filter-row">
            <span className="text-fine muted">高频炸号速查：</span>
            <InlineStack density="compact" wrap>
              {hotspots.map(h => (
                <Button
                  key={h.key}
                  size="xs"
                  variant={accountID === String(h.accountID) ? "default" : "outline"}
                  onClick={() => {
                    setAccountID(String(h.accountID));
                    setInspectedFromRequests(false);
                    setInspectedError(h.sample);
                  }}
                >
                  {h.accountName}
                  <Badge variant="soft" tone={h.statusCode >= 500 ? "bad" : "warn"}>HTTP {h.statusCode}</Badge>
                  <span className="whitespace-nowrap weir-digits">×{h.count}</span>
                </Button>
              ))}
              {accountID && (
                <Button size="xs" variant="ghost" onClick={() => setAccountID("")}>清除账号筛选</Button>
              )}
            </InlineStack>
          </div>
        )}
      </FilterBar>

      {tab === "live" && (
        <WorkspaceContent>
          {!ops && !dash ? (
            <DashboardSkeleton />
          ) : (
            <OpsLiveOverview
              siteKey={siteKey}
              conc={conc}
              dash={dash}
              ops={ops}
              timeRange={timeRange}
              firingEvents={events?.value ?? []}
              badAccounts={badAccounts}
              onOpenTab={setTab}
              onInspectStatus={inspectStatusCode}
            />
          )}
        </WorkspaceContent>
      )}

      {tab === "errors" && (
        siteKey ? (
          <div className="swift-pane-table">
            {errorSource === "requests" ? (
              <RemoteTable
                key={errorListPath}
                path={errorListPath}
                schema={opsRequestRowSchema}
                columns={opsRequestColumns}
                rowID={row => row.request_id || `${row.created_at}-${row.model}`}
                label="请求追踪"
                revision={revision}
                activeRowID={inspectedFromRequests ? inspectedError?.request_id : undefined}
                onRowClick={row => void openRequestError(row)}
              />
            ) : (
              <RemoteTable
                key={errorListPath}
                path={errorListPath}
                schema={opsErrorRowSchema}
                columns={opsErrorColumns}
                rowID={row => row.id}
                label="故障记录"
                revision={revision}
                activeRowID={inspectedError?.id}
                onRowClick={row => { setInspectedFromRequests(false); setInspectedError(row); }}
                onItemsLoaded={setErrorRows}
              />
            )}
          </div>
        ) : (
          <WorkspaceContent>
            <SiteScopeEmptyState
              feature="故障处置"
              description="报错日志与请求追踪明细按单站查询。请在顶部范围选择器中切换到具体站点。"
            />
          </WorkspaceContent>
        )
      )}

      {tab === "alerts" && (
        <WorkspaceContent>
          <OpsAlertsAndSettings siteKey={siteKey} revision={revision} onChanged={() => revise(v => v + 1)} />
        </WorkspaceContent>
      )}

      {tab === "logs" && (
        <WorkspaceContent>
          <OpsSystemLogsPanel siteKey={siteKey} timeRange={timeRange} revision={revision} onChanged={() => revise(v => v + 1)} />
        </WorkspaceContent>
      )}

      {tab === "health" && (
        <WorkspaceContent>
          <OpsSecurityHealthPanel siteKey={siteKey} timeRange={timeRange} revision={revision} />
        </WorkspaceContent>
      )}
    </WorkspaceStage>
  );
}
