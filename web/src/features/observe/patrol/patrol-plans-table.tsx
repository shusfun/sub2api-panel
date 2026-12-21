import {useMemo, useState} from "react";
import {Play, Plus, Settings2, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {compactTokens} from "@/lib/format";
import {money} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {empty, patrolPolicySchema, patrolRunDetailSchema} from "@/schemas";
import {
  Badge, Button, ConfirmDialog, DataTable, EmptyState, EntityLink, ErrorLine, InlineStack,
  Panel, PlatformBadge, RefreshButton, Resource, SearchInput, Segmented, Stack, Switch,
  withSiteKey, type Column, type SiteGateStatus, type SiteScope,
} from "@/ui";
import {PatrolSiteWriteGate} from "./index";
import {effortLabel, engineLabel} from "./patrol-board";
import {PatrolRunDetailDialog} from "./patrol-details";
import {buildPatrolPath, formatPatrolSiteLabel, patrolSingleSiteKey} from "./patrol-scope";

type PatrolPolicy = z.infer<typeof patrolPolicySchema>;

function formatPlanInterval(mins: number) {
  if (mins >= 1440) return `每 ${Math.round(mins / 1440)} 天`;
  if (mins >= 60 && mins % 60 === 0) return `每 ${mins / 60} 小时`;
  return `每 ${mins} 分钟`;
}

export function PatrolPlansTable({
  scope,
  sites = [],
  fixedSiteKey,
  revision,
  canCreate = false,
  onNew,
  onEdit,
  onOpenTemplates,
  onChanged,
}: {
  scope?: SiteScope;
  sites?: readonly SiteGateStatus[];
  fixedSiteKey?: string;
  revision: number;
  canCreate?: boolean;
  onNew: () => void;
  onEdit: (policyID: number, siteKey: string) => void;
  onOpenTemplates: () => void;
  onChanged: () => void;
}) {
  const singleSite = patrolSingleSiteKey(scope, fixedSiteKey);
  const isSingleSite = Boolean(singleSite);
  const [localRev, bump] = useState(0);
  const [targetFilter, setTargetFilter] = useState<"all" | "group" | "account">("all");
  const [statusFilter, setStatusFilter] = useState<"all" | "enabled" | "paused">("all");
  const [search, setSearch] = useState("");
  const [deleting, setDeleting] = useState<PatrolPolicy>();
  const [detailTarget, setDetailTarget] = useState<{id: number; siteKey: string}>();

  const listPath = buildPatrolPath("/admin/patrol/policies", scope, fixedSiteKey);
  const act = useAction();
  const list = useResource(
    () => api(listPath, z.array(patrolPolicySchema)),
    listPath,
    true,
    revision + localRev,
  );

  const reload = () => {
    bump(v => v + 1);
    onChanged();
  };

  const toggleEnabled = (row: PatrolPolicy, next: boolean) => {
    void act.run(async () => {
      await api(withSiteKey(`/admin/patrol/policies/${row.id}`, row.site_key), patrolPolicySchema, "PUT", {
        site_key: row.site_key,
        name: row.name,
        target_type: row.target_type,
        group_id: row.group_id,
        group_name: row.group_name,
        account_id: row.account_id,
        account_name: row.account_name,
        platform: row.platform,
        rate_multiplier: row.rate_multiplier,
        enabled: next,
        public_visible: row.public_visible,
        active_only: row.active_only,
        engine: row.engine,
        ...(row.template_id ? {template_id: row.template_id} : {}),
        model: row.model,
        protocol: row.protocol,
        effort: row.effort,
        inspector_preset: row.inspector_preset,
        window_minutes: row.window_minutes,
        min_active_users: row.min_active_users,
        min_window_requests: row.min_window_requests,
        peak_active_users: row.peak_active_users,
        interval_minutes: row.interval_minutes,
        peak_interval_minutes: row.peak_interval_minutes,
        recheck_minutes: row.recheck_minutes,
        daily_token_limit: row.daily_token_limit,
        daily_budget_cents: row.daily_budget_cents,
      });
      reload();
    });
  };

  const columns = useMemo<Column<PatrolPolicy>[]>(() => {
    const cols: Column<PatrolPolicy>[] = [];
    if (!isSingleSite) {
      cols.push({
        id: "site",
        title: "站点",
        width: "status",
        render: row => <Badge variant="tag">{formatPatrolSiteLabel(row.site_key, undefined, sites)}</Badge>,
      });
    }
    cols.push(
      {
        id: "plan",
        title: "计划名称与目标",
        width: "primary",
        render: row => {
          const isAccount = row.target_type === "account";
          const targetLabel = isAccount ? (row.account_name || `上游账号 ${row.account_id}`) : (row.group_name || `渠道分组 ${row.group_id}`);
          return (
            <Stack>
              <InlineStack density="compact" wrap>
                <PlatformBadge platform={row.platform} />
                <Badge variant="soft" tone={isAccount ? "info" : "neutral"}>{isAccount ? "上游账号" : "渠道分组"}</Badge>
                <strong>{row.name || targetLabel}</strong>
              </InlineStack>
              <InlineStack density="compact" className="text-fine muted">
                {isAccount && row.account_id > 0 ? (
                  <EntityLink kind="account" id={row.account_id} label={targetLabel} />
                ) : row.group_id > 0 ? (
                  <EntityLink kind="group" id={row.group_id} label={targetLabel} />
                ) : (
                  <span>{targetLabel}</span>
                )}
                {!isAccount && <span>· 倍率 {row.rate_multiplier}×</span>}
              </InlineStack>
            </Stack>
          );
        },
      },
      {
        id: "engine",
        title: "引擎与模型",
        width: "text",
        render: row => (
          <Stack>
            <span className="code-mono">{row.model || "默认模型"}</span>
            <span className="text-fine muted">
              {engineLabel(row.engine)}
              {row.effort ? ` · ${effortLabel(row.effort)}` : ""}
            </span>
          </Stack>
        ),
      },
      {
        id: "schedule",
        title: "周期与在用门控",
        width: "text",
        render: row => {
          const isAccount = row.target_type === "account";
          return (
            <Stack>
              <InlineStack density="compact" wrap>
                <span>{formatPlanInterval(row.interval_minutes)}</span>
                <Badge variant="soft" tone={row.active_only ? "ok" : "neutral"}>
                  {row.active_only ? "仅在用触发" : "固定周期"}
                </Badge>
              </InlineStack>
              <span className="text-fine muted">
                {row.active_only
                  ? isAccount
                    ? `近 ${row.window_minutes}m ≥ ${row.min_window_requests} 次调用唤醒`
                    : `近 ${row.window_minutes}m ≥ ${row.min_active_users} 人或 ${row.min_window_requests} 次调用`
                  : "不判断流量，按固定间隔执行"}
              </span>
            </Stack>
          );
        },
      },
      {
        id: "budget",
        title: "日熔断与凭据",
        width: "number",
        render: row => (
          <Stack>
            <span className="weir-digits text-fine">
              {money(row.daily_budget_cents / 100)} · {compactTokens(row.daily_token_limit)} Tok
            </span>
            <span className="text-fine muted">
              {row.target_type === "account"
                ? "单号临时隔离沙箱"
                : row.has_patrol_key
                  ? (row.patrol_key_mask ? `已绑定 ${row.patrol_key_mask}` : "已绑定限额巡检 Key")
                  : "未绑定常驻巡检 Key"}
            </span>
          </Stack>
        ),
      },
      {
        id: "enabled",
        title: "启用",
        width: "status",
        align: "center",
        render: row => (
          <PatrolSiteWriteGate siteKey={row.site_key} fallback={<Badge variant="soft" tone={row.enabled ? "ok" : "neutral"}>{row.enabled ? "启用" : "暂停"}</Badge>}>
            <Switch
              hideLabel
              label={`切换计划 ${row.name || row.id}`}
              checked={row.enabled}
              disabled={act.busy}
              onChange={next => toggleEnabled(row, next)}
            />
          </PatrolSiteWriteGate>
        ),
      },
      {
        id: "actions",
        title: "操作",
        width: "action",
        align: "end",
        render: row => (
          <PatrolSiteWriteGate siteKey={row.site_key}>
            <InlineStack density="compact" className="row-actions">
              <Button
                size="xs"
                variant="outline"
                busy={act.busy}
                onClick={() => void act.run(async () => {
                  const run = await api(withSiteKey(`/admin/patrol/policies/${row.id}/run`, row.site_key), patrolRunDetailSchema, "POST", {});
                  reload();
                  setDetailTarget({id: run.id, siteKey: row.site_key});
                })}
              >
                <Play aria-hidden />测一次
              </Button>
              <Button size="xs" variant="ghost" onClick={() => onEdit(row.id, row.site_key)}>编辑</Button>
              <Button size="xs" variant="destructive" onClick={() => { act.clearError(); setDeleting(row); }}>
                <Trash2 aria-hidden />删除
              </Button>
            </InlineStack>
          </PatrolSiteWriteGate>
        ),
      },
    );
    return cols;
  }, [act.busy, isSingleSite, sites]);

  return (
    <Stack>
      <Panel
        title="巡检计划管理"
        subtitle="集中管理全部渠道与上游账号的定时巡检计划，支持同一目标建多条不同模型或引擎计划"
        padded={false}
        actions={
          <InlineStack wrap density="compact">
            <Segmented
              label="目标类型筛选"
              value={targetFilter}
              options={[["all", "全部"], ["group", "渠道分组"], ["account", "上游账号"]] as const}
              onChange={setTargetFilter}
            />
            <Segmented
              label="启停状态筛选"
              value={statusFilter}
              options={[["all", "全部状态"], ["enabled", "已启用"], ["paused", "已暂停"]] as const}
              onChange={setStatusFilter}
            />
            <SearchInput value={search} onChange={setSearch} placeholder="搜计划名、模型或目标…" ariaLabel="搜索巡检计划" />
            {canCreate && <Button size="sm" variant="outline" onClick={onOpenTemplates}><Settings2 aria-hidden />探针模板</Button>}
            {canCreate && <Button size="sm" onClick={onNew}><Plus aria-hidden />新增计划</Button>}
            <RefreshButton iconOnly size="sm" variant="ghost" label="刷新计划列表" onClick={reload} />
          </InlineStack>
        }
      >
        <ErrorLine value={act.error} />
        <Resource state={list}>
          {items => {
            const needle = search.trim().toLowerCase();
            const filtered = items.filter(row => {
              if (targetFilter !== "all" && row.target_type !== targetFilter) return false;
              if (statusFilter === "enabled" && !row.enabled) return false;
              if (statusFilter === "paused" && row.enabled) return false;
              if (needle) {
                const hay = `${row.site_key} ${row.name} ${row.group_name} ${row.account_name} ${row.model} ${row.platform}`.toLowerCase();
                if (!hay.includes(needle)) return false;
              }
              return true;
            });
            return (
              <DataTable
                label="智能巡检计划列表"
                rows={filtered}
                rowID={row => row.id}
                columns={columns}
                empty={
                  <EmptyState
                    title={items.length === 0 ? "暂无巡检计划" : "没有匹配的巡检计划"}
                    description={items.length === 0 ? "点击右上角「新增计划」，按渠道或指定上游账号创建省 Token 巡检计划。" : "请尝试调整筛选条件或清空搜索关键词。"}
                    action={items.length === 0 && canCreate ? <Button size="sm" onClick={onNew}><Plus aria-hidden />新增首个计划</Button> : undefined}
                  />
                }
              />
            );
          }}
        </Resource>
      </Panel>

      <ConfirmDialog
        open={!!deleting}
        title="删除巡检计划"
        description={`确认删除计划「${deleting?.name || deleting?.group_name || deleting?.account_name || `计划 ${deleting?.id ?? ""}`}」？删除后将停止调度，历史执行记录不受影响。`}
        confirm="删除"
        busy={act.busy}
        error={act.error}
        onClose={() => setDeleting(undefined)}
        onConfirm={() => {
          if (!deleting) return;
          void act.run(async () => {
            await api(withSiteKey(`/admin/patrol/policies/${deleting.id}`, deleting.site_key), empty, "DELETE");
            setDeleting(undefined);
            reload();
          });
        }}
      />
      <PatrolRunDetailDialog
        runID={detailTarget?.id}
        siteKey={detailTarget?.siteKey}
        onClose={() => setDetailTarget(undefined)}
      />
    </Stack>
  );
}
