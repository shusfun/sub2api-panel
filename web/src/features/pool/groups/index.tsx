import {useEffect, useMemo, useState} from "react";
import {ArrowDown, ArrowUp, Plus} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {adminGroupRow, empty, groupLiveCapabilitySchema} from "@/schemas";
import {count, statusLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {invalidateResourceCache, useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  Badge,
  Button,
  EmptyState,
  FilterBar,
  FilterSlot,
  InlineStack,
  PlatformBadge,
  PlatformSelect,
  RefreshButton,
  RemoteTable,
  RouteChain,
  RowActions,
  SearchInput,
  SegmentBar,
  Status,
  WorkspaceStage,
  toast,
  useSiteKey,
  withSiteKey,
  type Column,
} from "@/ui";
import {groupBriefSchema, type GroupRow} from "@/features/pool/shared";
import {CreateGroupDialog} from "./group-dialogs";
import {GroupDetailWorkspace} from "./group-detail";

function healthBadge(row: GroupRow) {
  const tone = row.health === "healthy" ? "ok" : row.health === "critical" ? "bad" : row.health === "warning" ? "warn" : "neutral";
  if (row.health_score !== null) {
    return <Badge variant="soft" tone={tone}>{Math.round(row.health_score)} 分</Badge>;
  }
  if (row.health && row.health !== "unknown" && row.health !== "unavailable") {
    return <Badge variant="soft" tone={tone}>{statusLabel(row.health)}</Badge>;
  }
  return <span className="muted">无样本</span>;
}

export function GroupsWorkspace({queryString = ""}: {queryString?: string}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("groups", siteKey).can("write");
  const initial = useMemo(() => new URLSearchParams(queryString), [queryString]);
  const [platform, setPlatform] = useState(() => initial.get("platform") ?? "");
  const [search, setSearch] = useState(() => initial.get("search") ?? "");
  const [revision, revise] = useState(0);
  const [groupRows, setGroupRows] = useState<GroupRow[]>([]);
  const [createOpen, setCreateOpen] = useState(false);
  const [deletedID, setDeletedID] = useState<number>();

  const debouncedSearch = useDebouncedValue(search.trim(), 240);
  const refresh = () => revise(v => v + 1);
  const reorderOp = useAction();

  const inspectGroupFromURL = useMemo(() => {
    const id = Number(initial.get("inspect") ?? 0);
    return id > 0 ? id : 0;
  }, [initial]);

  useEffect(() => {
    if (inspectGroupFromURL > 0) return;
    const params = new URLSearchParams(queryString);
    setPlatform(params.get("platform") ?? "");
    setSearch(params.get("search") ?? "");
  }, [queryString, inspectGroupFromURL]);

  function updateGroupQuery(update: Record<string, string>) {
    const params = Object.fromEntries(new URLSearchParams(location.search));
    delete params.inspect;
    delete params.tab;
    const next = {...params, ...update};
    if (!("search" in update)) next.search = search.trim();
    navigateTo("groups", next, true);
  }

  useEffect(() => {
    if (inspectGroupFromURL > 0) return;
    if (search.trim() !== debouncedSearch) return;
    const urlSearch = new URLSearchParams(location.search).get("search") ?? "";
    if (urlSearch !== debouncedSearch) {
      updateGroupQuery({search: debouncedSearch});
    }
  }, [debouncedSearch, search, inspectGroupFromURL]);

  const backToList = () => {
    const p = Object.fromEntries(new URLSearchParams(location.search));
    delete p.inspect;
    delete p.tab;
    navigateTo("groups", p);
  };

  const groupsPath = withSiteKey("/admin/groups/all", siteKey);
  const allGroups = useResource(() => api(groupsPath, z.array(groupBriefSchema)), groupsPath, true, revision);
  const liveCapPath = withSiteKey("/admin/groups/live-capability", siteKey);
  const liveCap = useResource(() => api(liveCapPath, groupLiveCapabilitySchema), liveCapPath, true, revision);
  const groupNameByID = useMemo(() => new Map((allGroups?.value ?? []).map(g => [g.id, g.name])), [allGroups?.value]);

  async function moveGroup(rowID: number, dir: -1 | 1) {
    const idx = groupRows.findIndex(r => r.id === rowID);
    const swapIdx = idx + dir;
    if (idx < 0 || swapIdx < 0 || swapIdx >= groupRows.length) return;
    const next = [...groupRows];
    const [moved] = next.splice(idx, 1);
    next.splice(swapIdx, 0, moved);
    await reorderOp.run(async () => {
      await api(withSiteKey("/admin/groups/sort-order", siteKey), empty, "PUT", {
        updates: next.map((g, i) => ({id: g.id, sort_order: i + 1})),
      });
      toast("分组排序已更新");
      invalidateResourceCache("/admin/groups");
      refresh();
    });
  }

  const groupQuery = useMemo(() => {
    const p = new URLSearchParams();
    if (debouncedSearch) p.set("search", debouncedSearch);
    if (platform) p.set("platform", platform);
    const qs = p.toString();
    return "/admin/groups" + (qs ? "?" + qs : "");
  }, [debouncedSearch, platform]);

  if (inspectGroupFromURL > 0 && inspectGroupFromURL !== deletedID) {
    return (
      <GroupDetailWorkspace
        key={`grp-page-${inspectGroupFromURL}`}
        id={inspectGroupFromURL}
        queryString={queryString}
        revision={revision}
        onBack={backToList}
        onChanged={() => {
          invalidateResourceCache("/admin/groups");
          refresh();
        }}
        onDeleted={() => {
          setDeletedID(inspectGroupFromURL);
          invalidateResourceCache("/admin/groups");
          backToList();
          refresh();
        }}
      />
    );
  }

  const groupCols: Column<GroupRow>[] = [
    {
      id: "group",
      title: "调度分组",
      width: "primary",
      render: row => (
        <InlineStack density="compact">
          <strong className="compact-text" title={row.description ? `${row.name} · ${row.description}` : row.name}>{row.name}</strong>
          {row.is_exclusive && <Badge variant="tag">私有</Badge>}
          {row.subscription_type === "subscription" && <Badge variant="soft" tone="info">订阅</Badge>}
        </InlineStack>
      ),
    },
    {id: "platform", title: "平台", width: "short", hideWhenCompact: true, render: row => <PlatformBadge platform={row.platform} />},
    {id: "rate", title: "倍率", width: "number", align: "number", render: row => <span className="weir-digits">{row.rate_multiplier}×</span>},
    {
      id: "capacity",
      title: "账号",
      width: "meter",
      hideWhenNarrow: true,
      render: row => (
        <Button size="xs" variant="ghost" onClick={event => { event.stopPropagation(); navigateTo("accounts", {site: siteKey, group: row.id}); }}>
          <SegmentBar
            compact
            segments={[
              {label: "可用", value: row.active_account_count, tone: "ok"},
              {label: "限流", value: row.rate_limited_account_count, tone: "warn"},
              {label: "异常", value: row.error_account_count, tone: "bad"},
            ]}
          />
          <span className="weir-digits">{count.format(row.account_count)}</span>
        </Button>
      ),
    },
    {
      id: "health",
      title: "24h 健康",
      width: "status",
      hideWhenNarrow: true,
      align: "center",
      render: healthBadge,
    },
    {
      id: "route",
      title: "兜底链",
      width: "text",
      hideWhenNarrow: true,
      render: row => {
        const nodes: string[] = [row.name];
        if (row.fallback_group_id) nodes.push(groupNameByID.get(row.fallback_group_id) ?? "兜底分组");
        if (row.fallback_group_id_on_invalid_request) nodes.push(`无效:${groupNameByID.get(row.fallback_group_id_on_invalid_request) ?? "兜底分组"}`);
        return nodes.length > 1 ? <RouteChain nodes={nodes} /> : <span className="muted">直出</span>;
      },
    },
    {
      id: "load",
      title: "并发 / RPM",
      width: "number",
      hideWhenCompact: true,
      align: "number",
      render: row => (
        <span className="weir-digits">
          {row.concurrency_used}/{row.concurrency_max || "∞"}
          {row.rpm_max > 0 ? ` · ${row.rpm_used}/${row.rpm_max}` : ""}
        </span>
      ),
    },
    {
      id: "cost",
      title: "今日 / 累计",
      width: "number",
      align: "number",
      hideWhenCompact: true,
      render: row => (
        <span className="weir-digits">
          {moneyMicros(row.today_cost_micros)} / {moneyMicros(row.total_cost_micros)}
        </span>
      ),
    },
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
    ...(canWrite ? [{
      id: "sort",
      title: "排序",
      width: "action" as const,
      align: "end" as const,
      render: (row: GroupRow) => (
        <RowActions>
          <Button size="icon-xs" variant="ghost" title="上移" aria-label={`上移 ${row.name}`} busy={reorderOp.busy} onClick={() => void moveGroup(row.id, -1)}><ArrowUp /></Button>
          <Button size="icon-xs" variant="ghost" title="下移" aria-label={`下移 ${row.name}`} busy={reorderOp.busy} onClick={() => void moveGroup(row.id, 1)}><ArrowDown /></Button>
        </RowActions>
      ),
    }] : []),
  ];

  return (
    <>
      <WorkspaceStage flush>
        <FilterBar sticky>
          <div className="obs-filter-row">
            <SearchInput value={search} onChange={setSearch} placeholder="搜索名称" ariaLabel="搜索分组" />
            <FilterSlot><PlatformSelect value={platform} includeComposite onChange={next => updateGroupQuery({platform: next})} /></FilterSlot>
            {liveCap?.value && (
              <Badge
                variant="soft"
                tone={liveCap.value.supported ? "ok" : "neutral"}
                title={liveCap.value.reason || undefined}
              >
                {liveCap.value.supported ? "支持实时能力校验" : "不支持实时能力校验"}
              </Badge>
            )}
            <div className="obs-filter-spacer">
              <RefreshButton iconOnly size="default" variant="ghost" label="刷新" onClick={refresh} />
              {canWrite && <Button onClick={() => setCreateOpen(true)}><Plus aria-hidden />新建分组</Button>}
            </div>
          </div>
        </FilterBar>

        <div className="swift-pane-table">
          <RemoteTable
            key={groupQuery}
            path={groupQuery}
            schema={adminGroupRow}
            columns={groupCols}
            rowID={row => row.id}
            label="调度分组"
            revision={revision}
            onRowClick={row => {
              const p = Object.fromEntries(new URLSearchParams(location.search));
              delete p.tab;
              navigateTo("groups", {...p, inspect: row.id});
            }}
            onItemsLoaded={setGroupRows}
            empty={<EmptyState title="还没有调度分组" action={canWrite ? <Button size="sm" variant="outline" onClick={() => setCreateOpen(true)}><Plus aria-hidden />新建分组</Button> : undefined} />}
          />
        </div>
      </WorkspaceStage>

      {createOpen && (
        <CreateGroupDialog
          open
          revision={revision}
          onClose={() => setCreateOpen(false)}
          onCreated={grp => {
            setCreateOpen(false);
            toast(`已创建分组「${grp.name}」`);
            invalidateResourceCache("/admin/groups");
            refresh();
            const p = Object.fromEntries(new URLSearchParams(location.search));
            delete p.tab;
            navigateTo("groups", {...p, inspect: grp.id});
          }}
        />
      )}
    </>
  );
}
