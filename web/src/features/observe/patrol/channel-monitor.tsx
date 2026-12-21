import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {durationText, entityLabel} from "@/lib/format";
import {useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {Button, DataTable, EllipsisText, EmptyState, InsetGroup, PlatformBadge, RefreshButton, Resource, Status, WorkspaceContent, useSiteKey, withSiteKey} from "@/ui";
import {ChannelRules} from "./channel-rules";

const active = z.object({id: z.number(), name: z.string(), provider: z.string(), group_name: z.string(), primary_model: z.string(),
  primary_status: z.string(), primary_latency_ms: z.number().nullable(), availability_7d: z.number()}).strict();
const health = z.object({platform: z.string(), group_id: z.number().optional(), group_name: z.string(),
  health: z.object({overall: z.string(), score: z.number().nullable()}).strict()}).strict();
const monitor = z.object({enabled: z.boolean(), mode: z.enum(["v1", "v2"]), active: z.array(active), health: z.array(health)}).strict();

export function ChannelMonitor({canWrite}: {canWrite: boolean}) {
  const siteKey = useSiteKey();
  const [revision, revise] = useState(0);
  const path = withSiteKey("/channel-monitor", siteKey);
  const data = useResource(() => api(path, monitor), path, true, revision);
  return <WorkspaceContent><Resource state={data}>{rows => rows.enabled ? <>
    <InsetGroup
      title={rows.mode === "v1" ? "主动探测" : "真实流量健康度"}
      actions={<RefreshButton size="sm" busy={data?.loading} onClick={() => revise(value => value + 1)} />}>
      {rows.mode === "v1" ? rows.active.length ?
        <DataTable label="主动探测" rows={rows.active} rowID={row => row.id} columns={[
          {id: "name", title: "渠道", width: "primary", render: row => <EllipsisText text={row.name} />},
          {id: "platform", title: "平台", width: "status", hideWhenCompact: true, render: row => <PlatformBadge platform={row.provider} />},
          {id: "model", title: "模型", width: "text", hideWhenCompact: true, render: row => row.primary_model ? <EllipsisText text={row.primary_model} mono /> : "—"},
          {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.primary_status} />},
          {id: "latency", title: "延迟", width: "number", align: "number", hideWhenNarrow: true, render: row => durationText(row.primary_latency_ms)},
          {id: "uptime", title: "7 天可用率", width: "number", align: "number", render: row => row.availability_7d.toFixed(2) + "%"},
        ]} /> : <EmptyState title="暂无主动探测记录" /> : rows.health.length ?
        <DataTable label="真实流量" rows={rows.health} rowID={row => row.platform + ":" + (row.group_id ?? row.group_name)} columns={[
          {id: "group", title: "分组", width: "primary", render: row => <EllipsisText text={row.group_id ? entityLabel(row.group_name) : (row.group_name || "—")} />},
          {id: "platform", title: "平台", width: "status", hideWhenCompact: true, render: row => <PlatformBadge platform={row.platform} />},
          {id: "state", title: "健康状态", width: "status", align: "center", render: row => <Status value={row.health.overall} />},
          {id: "score", title: "健康分", width: "number", align: "number", render: row => row.health.score?.toFixed(1) ?? "样本不足"},
        ]} /> : <EmptyState title="暂无真实流量样本" />}
    </InsetGroup>
    {canWrite && <ChannelRules />}
  </> : <InsetGroup
    title="官方渠道监控"
    actions={
      <>
        <RefreshButton size="sm" busy={data?.loading} onClick={() => revise(value => value + 1)} />
        {canWrite && <Button size="sm" disabled>新增监控规则</Button>}
      </>
    }>
    <EmptyState
      title="官方渠道监控未启用"
      description="当前站点尚未开启官方渠道监控功能，监控数据与主动监控规则均不可用。请在系统设置中启用后再查看。"
      action={
        <Button
          size="sm"
          variant="outline"
          onClick={() => navigateTo("site-settings", siteKey ? {site: siteKey} : undefined)}
        >
          前往系统设置
        </Button>
      }
    />
  </InsetGroup>}</Resource></WorkspaceContent>;
}
