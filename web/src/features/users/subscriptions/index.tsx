import {useMemo, useState} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {count, date, relativeUntil, statusLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {adminSubscriptionRow, empty, subscriptionProgressSchema} from "@/schemas";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  BatchBar, Button, EmptyState, EntityLink, ErrorLine, FilterBar, FilterChips, FilterSlot,
  GroupSelect, InsetGroup, InsetRow, MenuItem, MeterBar, MetricStrip, MoreActions, Overlay, PlanIdentity, QuickPills,
  RefreshButton, RemoteTable, Resource, RowActions, SearchInput, Stack, Status, StepUpDialog, WorkspaceStage,
  toast, useGroups, useSiteKey, withSiteKey, type Column, type FilterChip,
} from "@/ui";
import {AssignSubscriptionDialog, ExtendSubscription} from "./subscription-dialogs";

type SubRow = z.infer<typeof adminSubscriptionRow>;

const bulkResult = z.object({success_count: z.number(), failed_count: z.number()});

export function SubscriptionsWorkspace({queryString = ""}: {queryString?: string}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("subscriptions", siteKey).can("write");
  const initial = useMemo(() => new URLSearchParams(queryString), [queryString]);
  const [search, setSearch] = useState(initial.get("search") ?? "");
  const [status, setStatus] = useState(initial.get("status") ?? "");
  const [groupID, setGroupID] = useState(initial.get("group_id") ?? "");
  const [revision, revise] = useState(0);
  const [selected, setSelected] = useState<number[]>([]);
  const [subTotal, setSubTotal] = useState<number>();
  const [assignOpen, setAssignOpen] = useState(false);
  const [renewing, setRenewing] = useState<SubRow>();
  const [progressTarget, setProgressTarget] = useState<SubRow>();
  const [deleting, setDeleting] = useState<SubRow>();

  const groupCatalog = useGroups({subscriptionOnly: true}, true);
  const debouncedSearch = useDebouncedValue(search.trim(), 240);
  const refresh = () => revise(v => v + 1);
  const action = useAction();

  const listPath = useMemo(() => {
    const p = new URLSearchParams();
    if (debouncedSearch) p.set("search", debouncedSearch);
    if (status) p.set("status", status);
    if (groupID) p.set("group_id", groupID);
    const qs = p.toString();
    return "/admin/subscriptions" + (qs ? "?" + qs : "");
  }, [debouncedSearch, groupID, status]);

  const rowAction = (path: string, message: string) => () => void action.run(async () => {
    await api(withSiteKey(path, siteKey), empty, "POST", {});
    toast(message);
    refresh();
  });

  const bulk = (body: Record<string, unknown>, message: string) => () => void action.run(async () => {
    const result = await api(withSiteKey("/admin/subscriptions/bulk-action", siteKey), bulkResult, "POST", {
      subscription_ids: selected, ...body, operation_id: crypto.randomUUID(),
    });
    toast(result.failed_count > 0 ? `成功 ${result.success_count} 条，失败 ${result.failed_count} 条` : message);
    setSelected([]);
    refresh();
  });

  const columns: Column<SubRow>[] = [
    {
      id: "user",
      title: "订阅用户",
      width: "primary",
      render: row => (
        <EntityLink
          kind="user"
          id={row.user_id}
          label={row.user_email || `用户 #${row.user_id}`}
          onClick={() => navigateTo("users", siteKey ? {site: siteKey} : undefined)}
        />
      ),
    },
    {id: "group", title: "订阅分组", width: "text", render: row => <PlanIdentity item={{id: row.group_id, name: row.group || `分组 #${row.group_id}`, platform: row.platform}} />},
    {
      id: "usage",
      title: "日 / 周 / 月消耗",
      width: "number",
      align: "number",
      render: row => `${moneyMicros(row.daily_usage_micros)} / ${moneyMicros(row.weekly_usage_micros)} / ${moneyMicros(row.monthly_usage_micros)}`,
    },
    {
      id: "exp",
      title: "到期时间",
      width: "time",
      render: row => {
        const rel = relativeUntil(row.expires_at);
        const full = date(row.expires_at);
        return <span className="code-mono text-fine" title={rel ? `${full} · ${rel}` : full}>{full}</span>;
      },
    },
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        <RowActions>
          <Button size="xs" variant="ghost" onClick={() => setProgressTarget(row)}>进度</Button>
          {canWrite && (
            <>
              {row.status === "active" ? (
                <Button size="xs" variant="outline" onClick={() => setRenewing(row)}>续期</Button>
              ) : (
                <Button size="xs" variant="outline" busy={action.busy} onClick={rowAction(`/admin/subscriptions/${row.id}/restore`, "已恢复该订阅")}>恢复</Button>
              )}
              <MoreActions label={`订阅 #${row.id} 更多操作`} busy={action.busy}>
                {row.status === "active" && (
                  <>
                    <MenuItem disabled={action.busy} onSelect={rowAction(`/admin/subscriptions/${row.id}/reset-quota`, "已清零订阅周期用量")}>清零周期用量</MenuItem>
                    <MenuItem tone="bad" disabled={action.busy} onSelect={rowAction(`/admin/subscriptions/${row.id}/revoke`, "已撤销该订阅")}>撤销订阅</MenuItem>
                  </>
                )}
                <MenuItem tone="bad" disabled={action.busy} onSelect={() => { action.clearError(); setDeleting(row); }}>删除订阅</MenuItem>
              </MoreActions>
            </>
          )}
        </RowActions>
      ),
    },
  ];

  const chips: FilterChip[] = [];
  if (debouncedSearch) chips.push({id: "search", label: "搜索", value: debouncedSearch, onRemove: () => setSearch("")});
  if (status) chips.push({id: "status", label: "状态", value: statusLabel(status), onRemove: () => setStatus("")});
  if (groupID) {
    const groupLabel = (groupCatalog?.value ?? []).find(g => String(g.id) === groupID)?.name ?? `#${groupID}`;
    chips.push({id: "group", label: "分组", value: groupLabel, onRemove: () => setGroupID("")});
  }

  const filtered = Boolean(debouncedSearch || status || groupID);

  return (
    <>
      <WorkspaceStage flush>
        <MetricStrip
          flush
          items={[
            {id: "s-total", label: filtered ? "筛选结果" : "全部订阅", value: subTotal === undefined ? null : count.format(subTotal), unit: "份"},
          ]}
        />
        <FilterBar sticky>
          <div className="obs-filter-row">
            <SearchInput value={search} onChange={setSearch} placeholder="搜索用户邮箱" ariaLabel="搜索订阅用户" />
            <QuickPills
              label="订阅状态"
              value={status}
              options={[
                {value: "", label: "全部", tone: "neutral"},
                {value: "active", label: "有效", tone: "ok"},
                {value: "expired", label: "已过期", tone: "warn"},
                {value: "revoked", label: "已撤销", tone: "bad"},
              ]}
              onChange={setStatus}
            />
            <FilterSlot><GroupSelect value={groupID} subscriptionOnly placeholder="全部订阅组" onChange={setGroupID} /></FilterSlot>
            <div className="obs-filter-spacer">
              <RefreshButton iconOnly size="default" variant="ghost" label="刷新订阅" onClick={refresh} />
              {canWrite && <Button onClick={() => setAssignOpen(true)}><Plus aria-hidden />分配订阅</Button>}
            </div>
          </div>
          <FilterChips chips={chips} onReset={() => { setSearch(""); setStatus(""); setGroupID(""); }} />
          <ErrorLine value={action.error} />
        </FilterBar>

        {canWrite && (
          <BatchBar count={selected.length} onClear={() => setSelected([])}>
            <Button size="xs" variant="outline" busy={action.busy} onClick={bulk({action: "extend", days: 30}, `已为 ${selected.length} 条订阅批量续期 30 天`)}>批量续期 +30 天</Button>
            <Button size="xs" variant="outline" busy={action.busy} onClick={bulk({action: "reset_quota", daily: true, weekly: true, monthly: true}, "已批量重置所选订阅的日/周/月消耗进度")}>批量重置周期配额</Button>
            <Button size="xs" variant="destructive" busy={action.busy} onClick={bulk({action: "revoke"}, "已批量撤销所选订阅")}>批量撤销</Button>
          </BatchBar>
        )}

        <div className="swift-pane-table">
          <RemoteTable
            key={listPath}
            path={listPath}
            schema={adminSubscriptionRow}
            columns={columns}
            rowID={row => row.id}
            label="订阅总表"
            revision={revision}
            onTotalLoaded={setSubTotal}
            selection={canWrite ? {selected, onChange: setSelected} : undefined}
            empty={<EmptyState title="暂无订阅记录" action={canWrite ? <Button size="sm" variant="outline" onClick={() => setAssignOpen(true)}><Plus aria-hidden />分配订阅</Button> : undefined} />}
          />
        </div>
      </WorkspaceStage>

      <AssignSubscriptionDialog
        open={assignOpen}
        revision={revision}
        onClose={() => setAssignOpen(false)}
        onSaved={() => { setAssignOpen(false); toast("订阅已分配"); refresh(); }}
      />
      {renewing && (
        <ExtendSubscription
          id={renewing.id}
          onClose={() => setRenewing(undefined)}
          onSaved={() => { setRenewing(undefined); toast("订阅已续期"); refresh(); }}
        />
      )}
      {progressTarget && (
        <SubscriptionProgressOverlay
          sub={progressTarget}
          siteKey={siteKey}
          onClose={() => setProgressTarget(undefined)}
        />
      )}
      {deleting && (
        <StepUpDialog
          title="删除订阅"
          critical
          labels={[deleting.user_email || `用户 #${deleting.user_id}`, deleting.group || `分组 #${deleting.group_id}`]}
          actionLabel="删除"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => { action.clearError(); setDeleting(undefined); }}
          onConfirm={({totp}) => void action.run(async () => {
            await api(withSiteKey(`/admin/subscriptions/${deleting.id}`, siteKey), empty, "DELETE", totp ? {totp} : undefined);
            setDeleting(undefined);
            toast("已删除该订阅");
            refresh();
          })}
        />
      )}
    </>
  );
}

function SubscriptionProgressOverlay({
  sub,
  siteKey,
  onClose,
}: {
  sub: SubRow;
  siteKey: string;
  onClose: () => void;
}) {
  const path = withSiteKey(`/admin/subscriptions/${sub.id}/progress`, siteKey);
  const state = useResource(() => api(path, subscriptionProgressSchema), path, true, 0);
  const windows = [
    ["daily", "日配额窗口"],
    ["weekly", "周配额窗口"],
    ["monthly", "月配额窗口"],
  ] as const;
  return (
    <Overlay open title={`订阅进度 · #${sub.id}`} onClose={onClose}>
      <Resource state={state}>
        {prog => (
          <Stack>
            <InsetGroup title="订阅信息">
              <InsetRow label="订阅分组" hint={prog.group_name} />
              <InsetRow label="到期时间" hint={`${date(prog.expires_at)}（剩余 ${prog.expires_in_days} 天）`} />
            </InsetGroup>
            {windows.map(([key, label]) => {
              const win = prog[key];
              if (!win) return null;
              const pct = Math.max(0, Math.min(100, win.percentage));
              return (
                <InsetGroup key={key} title={label}>
                  <InsetRow
                    label={`${moneyMicros(win.used_micros)} / ${moneyMicros(win.limit_micros)}`}
                    hint={`剩余 ${moneyMicros(win.remaining_micros)} · 重置于 ${date(win.resets_at)}`}
                  >
                    <span className="code-mono text-fine weir-digits">{pct.toFixed(1)}%</span>
                  </InsetRow>
                  <div className="px-3 pb-3">
                    <MeterBar value={pct} label={`${label}使用率`} />
                  </div>
                </InsetGroup>
              );
            })}
          </Stack>
        )}
      </Resource>
    </Overlay>
  );
}
