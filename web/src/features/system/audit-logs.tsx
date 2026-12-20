import {useState} from "react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {adminAuditEntrySchema, type AdminAuditEntry} from "@/schemas";
import {fleetSitesResponseSchema} from "@/schemas/fleet-sites";
import {roleDisplayName} from "@/features/fleet/shared";
import {
  Badge, Button, EllipsisText, EmptyState, FilterBar, FilterSlot, Input, InsetGroup, InsetRow,
  Overlay, RefreshButton, RemoteTable, Resource, Select, TraceId, WorkspaceStage, type Column,
} from "@/ui";
import {formatAuditAction} from "./audit-action-labels";

const base = "/admin/audit-logs";

const resultMeta: Record<AdminAuditEntry["result"], {label: string; tone: "ok" | "warn" | "bad"}> = {
  success: {label: "成功", tone: "ok"},
  denied: {label: "已拒绝", tone: "warn"},
  error: {label: "失败", tone: "bad"},
};

export function AuditLogs({fixedSiteKey}: {fixedSiteKey?: string} = {}) {
  const [revision, revise] = useState(0);
  const [siteKeyFilter, setSiteKeyFilter] = useState("");
  const [actionFilter, setActionFilter] = useState("");
  const [selected, select] = useState<number>();
  const debouncedAction = useDebouncedValue(actionFilter.trim());
  const effectiveSiteKey = fixedSiteKey || siteKeyFilter;
  const sitesState = useResource(() => api("/fleet/sites", fleetSitesResponseSchema), "audit-sites", !fixedSiteKey);
  const detail = useResource(() => api(base + "/" + selected, adminAuditEntrySchema), selected ?? "", selected !== undefined);

  const columns: Column<AdminAuditEntry>[] = [
    {
      id: "action",
      title: "操作",
      width: "primary",
      render: row => <EllipsisText text={formatAuditAction(row.action, row.method)} />,
    },
    {
      id: "site",
      title: "站点",
      width: "short",
      hideWhenCompact: true,
      render: row => row.site_key ? <EllipsisText text={row.site_key} mono /> : <span className="muted">全局</span>,
    },
    {
      id: "actor",
      title: "操作者",
      width: "text",
      hideWhenCompact: true,
      render: row => row.actor_email ? <EllipsisText text={row.actor_email} /> : "—",
    },
    {id: "path", title: "请求路径", width: "text", hideWhenCompact: true, render: row => <EllipsisText text={row.path} mono />},
    {
      id: "result",
      title: "结果",
      width: "status",
      align: "center",
      render: row => {
        const meta = resultMeta[row.result];
        return <Badge variant="soft" tone={meta.tone}>{meta.label}</Badge>;
      },
    },
    {id: "status", title: "状态码", width: "short", align: "center", hideWhenNarrow: true, render: row => <Badge variant="soft" tone={row.status_code >= 400 ? "bad" : "ok"}>{row.status_code}</Badge>},
    {id: "time", title: "时间", width: "time", hideWhenNarrow: true, render: row => date(row.created_at)},
    {id: "detail", title: "详情", width: "action", align: "end", render: row => <Button variant="ghost" size="sm" onClick={() => select(row.id)}>查看</Button>},
  ];

  const query = new URLSearchParams();
  if (effectiveSiteKey) query.set("site_key", effectiveSiteKey);
  if (debouncedAction) query.set("action", debouncedAction);
  const queryString = query.toString();

  return (
    <WorkspaceStage flush>
      <FilterBar sticky>
        <div className="obs-filter-row">
          {!fixedSiteKey && (
            <FilterSlot>
              <Select aria-label="站点筛选" value={siteKeyFilter} onChange={event => setSiteKeyFilter(event.target.value)}>
                <option value="">全部站点</option>
                {(sitesState?.value?.items ?? []).map(site => (
                  <option key={site.site_key} value={site.site_key}>{site.name} ({site.site_key})</option>
                ))}
              </Select>
            </FilterSlot>
          )}
          <FilterSlot>
            <Input
              aria-label="操作类型筛选"
              value={actionFilter}
              placeholder="按操作名筛选"
              onChange={event => setActionFilter(event.target.value)}
            />
          </FilterSlot>
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新审计" onClick={() => revise(v => v + 1)} />
          </div>
        </div>
      </FilterBar>
      <div className="swift-pane-table">
        <RemoteTable
          path={queryString ? `${base}?${queryString}` : base}
          schema={adminAuditEntrySchema}
          columns={columns}
          rowID={row => row.id}
          onRowClick={row => select(row.id)}
          pinActions
          label="操作审计"
          revision={revision}
          empty={<EmptyState title="暂无符合条件的审计日志" />}
        />
      </div>

      {selected !== undefined && (
        <Overlay open drawer title="审计详情" onClose={() => select(undefined)}>
          <Resource state={detail}>{item => item.id === selected && (
            <InsetGroup>
              <InsetRow label="操作" hint={item.action && formatAuditAction(item.action, item.method) !== item.action ? item.action : undefined}>
                {formatAuditAction(item.action, item.method)}
              </InsetRow>
              <InsetRow label="时间"><span className="weir-digits">{date(item.created_at)}</span></InsetRow>
              <InsetRow label="站点">{item.site_key ? <span className="code-mono">{item.site_key}</span> : "全局"}</InsetRow>
              <InsetRow label="请求"><span className="code-mono">{item.method} {item.path}</span></InsetRow>
              <InsetRow label="操作账号">{item.actor_email || "—"}</InsetRow>
              <InsetRow label="角色">{roleDisplayName(item.actor_role)}</InsetRow>
              {(item.target_type || item.target_key) && (
                <InsetRow label="目标">
                  <span className="code-mono">{[item.target_type, item.target_key].filter(Boolean).join(" / ")}</span>
                </InsetRow>
              )}
              <InsetRow label="结果">
                <Badge variant="soft" tone={resultMeta[item.result].tone}>{resultMeta[item.result].label}</Badge>
              </InsetRow>
              <InsetRow label="状态码"><Badge variant="soft" tone={item.status_code >= 400 ? "bad" : "ok"}>{item.status_code}</Badge></InsetRow>
              {item.reason && <InsetRow label="原因">{item.reason}</InsetRow>}
              <InsetRow label="来源 IP"><span className="code-mono">{item.client_ip || "—"}</span></InsetRow>
              {item.request_id && <InsetRow label="请求追踪号"><TraceId value={item.request_id} linkToOps /></InsetRow>}
            </InsetGroup>
          )}</Resource>
        </Overlay>
      )}
    </WorkspaceStage>
  );
}
