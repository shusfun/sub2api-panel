import {useEffect, useMemo, useState} from "react";
import {z} from "zod";
import {Plus} from "lucide-react";
import {api} from "@/lib/http";
import {enumLabel} from "@/lib/format";
import {channelRowSchema} from "@/schemas";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, EmptyState, EntityLink, FilterBar, InlineStack, Inspector, RefreshButton,
  RemoteTable, SearchInput, Status, WorkspaceStage, toast, useSiteKey, withSiteKey, type Column,
} from "@/ui";
import {groupBriefSchema, type ChannelRow} from "@/features/pool/shared";
import {ChannelInspector} from "./channel-inspector";
import {CreateChannelDialog} from "./channel-dialogs";

function billingSourceLabel(source: string) {
  if (source === "upstream") return "上游模型";
  if (source === "response_model") return "响应模型";
  if (source === "requested") return "请求模型";
  return enumLabel(source);
}

function parsePositiveID(raw: string | null): number | undefined {
  const id = Number(raw ?? 0);
  return Number.isSafeInteger(id) && id > 0 ? id : undefined;
}

export function ChannelsWorkspace({queryString = ""}: {queryString?: string}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("channels", siteKey).can("write");
  const initial = useMemo(() => new URLSearchParams(queryString), [queryString]);
  const [search, setSearch] = useState(() => initial.get("search") ?? "");
  const [revision, revise] = useState(0);
  const [rows, setRows] = useState<ChannelRow[]>([]);
  const [createOpen, setCreateOpen] = useState(false);
  const [deletedID, setDeletedID] = useState<number>();

  const urlInspectID = useMemo(() => parsePositiveID(initial.get("inspect")), [initial]);
  const inspectID = urlInspectID && urlInspectID !== deletedID ? urlInspectID : undefined;
  const debouncedSearch = useDebouncedValue(search.trim(), 240);
  const refresh = () => revise(v => v + 1);

  useEffect(() => {
    const params = new URLSearchParams(queryString);
    setSearch(params.get("search") ?? "");
  }, [queryString]);

  function updateChannelQuery(update: Record<string, string | number | undefined>, replace = true) {
    const current = Object.fromEntries(new URLSearchParams(location.search));
    const next: Record<string, string> = {};
    for (const [k, v] of Object.entries(current)) {
      if (v) next[k] = v;
    }
    for (const [k, v] of Object.entries(update)) {
      if (v === undefined || String(v) === "") delete next[k];
      else next[k] = String(v);
    }
    navigateTo("channels", next, replace);
  }

  useEffect(() => {
    if (search.trim() !== debouncedSearch) return;
    const urlSearch = new URLSearchParams(location.search).get("search") ?? "";
    if (urlSearch !== debouncedSearch) {
      updateChannelQuery({search: debouncedSearch}, true);
    }
  }, [debouncedSearch, search]);

  const groupsPath = withSiteKey("/admin/groups/all", siteKey);
  const allGroups = useResource(() => api(groupsPath, z.array(groupBriefSchema)), groupsPath, true, revision);

  const columns: Column<ChannelRow>[] = [
    {
      id: "name",
      title: "调价模板",
      width: "primary",
      render: row => (
        <div>
          <strong className="compact-text" title={row.name}>{row.name}</strong>
          {row.description && <div className="muted text-fine">{row.description}</div>}
        </div>
      ),
    },
    {
      id: "groups",
      title: "作用分组",
      width: "text",
      hideWhenNarrow: true,
      grow: true,
      render: row => (
        <InlineStack density="compact" wrap>
          {row.group_ids.length ? row.group_ids.map(gid => {
            const g = allGroups?.value?.find(item => item.id === gid);
            return <EntityLink key={gid} kind="group" id={gid} label={g?.name ?? "分组"} onClick={() => navigateTo("groups", {site: siteKey, inspect: gid})} />;
          }) : <span className="muted">全部分组</span>}
        </InlineStack>
      ),
    },
    {id: "rules", title: "自定义价目", width: "number", align: "number", render: row => `${row.model_pricing.length} 组`},
    {
      id: "source",
      title: "计费模型",
      width: "short",
      render: row => <Badge variant="tag">{billingSourceLabel(row.billing_model_source)}</Badge>,
    },
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
  ];

  const index = inspectID ? rows.findIndex(row => row.id === inspectID) : -1;
  const activeRow = index >= 0 ? rows[index] : undefined;

  return (
    <>
      <WorkspaceStage
        flush
        inspectorOpen={!!inspectID}
        inspector={
          <Inspector
            open={!!inspectID}
            title={activeRow?.name ?? "调价模板"}
            subtitle={activeRow ? `按${billingSourceLabel(activeRow.billing_model_source)}计费 · ${activeRow.model_pricing.length} 组价目` : undefined}
            onClose={() => updateChannelQuery({inspect: undefined}, false)}
            onPrev={index > 0 ? () => updateChannelQuery({inspect: rows[index - 1].id}, true) : undefined}
            onNext={index >= 0 && index < rows.length - 1 ? () => updateChannelQuery({inspect: rows[index + 1].id}, true) : undefined}
          >
            {inspectID && (
              <ChannelInspector
                key={`chn-${inspectID}`}
                id={inspectID}
                revision={revision}
                onChanged={refresh}
                onDeleted={() => {
                  setDeletedID(inspectID);
                  updateChannelQuery({inspect: undefined}, true);
                  refresh();
                }}
              />
            )}
          </Inspector>
        }
      >
        <FilterBar sticky>
          <div className="obs-filter-row">
            <SearchInput value={search} onChange={setSearch} placeholder="搜索名称" ariaLabel="搜索调价模板" />
            <div className="obs-filter-spacer">
              <RefreshButton iconOnly size="default" variant="ghost" label="刷新" onClick={refresh} />
              {canWrite && <Button onClick={() => setCreateOpen(true)}><Plus aria-hidden />新建调价模板</Button>}
            </div>
          </div>
        </FilterBar>

        <div className="swift-pane-table">
          <RemoteTable
            key={debouncedSearch}
            path={"/admin/channels" + (debouncedSearch ? "?search=" + encodeURIComponent(debouncedSearch) : "")}
            schema={channelRowSchema}
            columns={columns}
            rowID={row => row.id}
            label="调价模板"
            revision={revision}
            activeRowID={inspectID}
            onRowClick={row => updateChannelQuery({inspect: row.id}, false)}
            onItemsLoaded={setRows}
            empty={
              <EmptyState
                title="没有调价模板"
                description="未配置时按分组倍率和官方单价计费。"
                action={canWrite ? <Button size="sm" variant="outline" onClick={() => setCreateOpen(true)}><Plus aria-hidden />新建调价模板</Button> : undefined}
              />
            }
          />
        </div>
      </WorkspaceStage>

      {createOpen && (
        <CreateChannelDialog
          open
          revision={revision}
          onClose={() => setCreateOpen(false)}
          onCreated={ch => {
            setCreateOpen(false);
            toast(`已创建调价模板「${ch.name}」`);
            refresh();
            updateChannelQuery({inspect: ch.id}, false);
          }}
        />
      )}
    </>
  );
}
