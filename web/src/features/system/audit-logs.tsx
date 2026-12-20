import {useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {date, durationText, enumLabel} from "@/lib/format";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {permissionRuleScopeSchema} from "@/schemas/auth";
import {fleetSitesResponseSchema} from "@/schemas/fleet-sites";
import {
  Badge, Button, EllipsisText, EmptyState, EntityLink, FilterBar, FilterSlot, Input, InsetGroup, InsetRow,
  Overlay, RefreshButton, Resource, SearchInput, Select, StepUpDialog, Switch, TraceId, WorkspaceStage, toast, type Column,
} from "@/ui";
import {RemoteTable} from "@/ui";

const base = "/admin/audit-logs";
const entry = z.object({
  id: z.number(), created_at: z.string(), actor_user_id: z.number().optional(), actor_email: z.string(), actor_role: z.string(),
  site_key: permissionRuleScopeSchema.optional().default(""),
  auth_method: z.string(), action: z.string(), method: z.string(), path: z.string(), request_id: z.string(),
  client_ip: z.string(), status_code: z.number(), latency_ms: z.number(),
});
type Entry = z.infer<typeof entry>;

const exactActionLabels: Record<string, string> = {
  "today_stats.batch.create": "批量读取今日统计",
  "auth.login": "登录系统",
  "auth.logout": "退出登录",
  "auth.register": "注册账号",
};

const resourceLabels: Record<string, string> = {
  users: "用户", user: "用户",
  accounts: "上游账号", account: "上游账号",
  groups: "调度分组", group: "调度分组",
  proxies: "代理节点", proxy: "代理节点",
  api_keys: "API Key", api_key: "API Key", keys: "API Key", key: "API Key",
  subscriptions: "订阅", subscription: "订阅",
  redeem_codes: "兑换码", redeem_code: "兑换码", redeem: "兑换",
  promo_codes: "优惠码", promo_code: "优惠码",
  settings: "系统设置", setting: "系统设置",
  announcements: "公告", announcement: "公告",
  audit_logs: "审计日志", audit_log: "审计日志",
  today_stats: "今日统计",
  usage: "用量记录", usage_logs: "用量记录",
  payment: "支付订单", orders: "订单", order: "订单",
  affiliates: "推广返利", affiliate: "推广返利",
  plugins: "插件", plugin: "插件",
  backups: "备份", backup: "备份",
  risk_control: "内容风控",
  prompt_audit: "提示词审计",
  auth: "身份认证", session: "会话",
  channels: "渠道", channel: "渠道",
  upstream: "上游",
  models: "模型目录", model: "模型",
  totp: "两步验证",
  passkeys: "通行密钥", passkey: "通行密钥",
  access_keys: "管理访问密钥", access_key: "管理访问密钥",
  ops: "运维监控",
};

const verbLabels: Record<string, string> = {
  read: "查询", list: "列表查询", get: "查看",
  create: "创建", add: "新增",
  update: "更新", edit: "编辑", patch: "修改",
  delete: "删除", remove: "移除",
  batch: "批量",
  sync: "同步", test: "测试",
  enable: "启用", disable: "停用",
  revoke: "撤销", restore: "恢复", extend: "续期",
  generate: "生成", export: "导出", clear: "清空",
  login: "登录", logout: "退出", reset: "重置",
  ban: "封禁", unban: "解封",
  refund: "退款", cancel: "取消", retry: "重试",
};

const methodLabels: Record<string, string> = {
  GET: "查询",
  POST: "提交操作",
  PUT: "更新配置",
  PATCH: "局部修改",
  DELETE: "删除记录",
};

const authLabels: Record<string, string> = {
  session: "登录会话",
  admin_key: "管理访问密钥",
  api_key: "API Key",
  totp: "两步验证",
  oauth: "第三方登录",
  passkey: "通行密钥",
};

function formatAuditAction(action: string, method: string): string {
  const trimmed = action.trim();
  if (!trimmed) return methodLabels[method] ?? enumLabel(method);
  if (/[\u4e00-\u9fa5]/.test(trimmed)) return trimmed;
  const lower = trimmed.toLowerCase();
  if (exactActionLabels[lower]) return exactActionLabels[lower];
  const parts = lower.split(".").filter(Boolean);
  if (parts.length >= 2) {
    const verb = verbLabels[parts[parts.length - 1]] ?? parts[parts.length - 1];
    const target = parts.slice(0, -1).map(p => resourceLabels[p] ?? verbLabels[p] ?? p).join(" ");
    return `${verb}${target}`;
  }
  return resourceLabels[lower] ?? verbLabels[lower] ?? enumLabel(trimmed);
}

export function AuditLogs() {
  const [revision, revise] = useState(0);
  const [search, setSearch] = useState("");
  const [siteKeyFilter, setSiteKeyFilter] = useState("");
  const [actionFilter, setActionFilter] = useState("");
  const [result, setResult] = useState("");
  const [method, setMethod] = useState("");
  const [excludeReadonly, setExcludeReadonly] = useState(true);
  const [clearing, clear] = useState(false);
  const [selected, select] = useState<number>();
  const keyword = useDebouncedValue(search.trim());
  const debouncedAction = useDebouncedValue(actionFilter.trim());
  const action = useAction();
  const sitesState = useResource(() => api("/fleet/sites", fleetSitesResponseSchema), "audit-sites");
  const detail = useResource(() => api(base + "/" + selected, entry), selected ?? "", selected !== undefined);

  const columns: Column<Entry>[] = [
    {
      id: "action",
      title: "操作",
      render: row => <EllipsisText text={formatAuditAction(row.action, row.method)} />,
    },
    {
      id: "site",
      title: "站点",
      hideWhenCompact: true,
      render: row => row.site_key ? <EllipsisText text={row.site_key} mono /> : <span className="muted">全局</span>,
    },
    {
      id: "actor",
      title: "操作者",
      hideWhenCompact: true,
      render: row =>
        row.actor_user_id ? (
          <EntityLink kind="user" id={row.actor_user_id} label={row.actor_email || `用户 #${row.actor_user_id}`} />
        ) : (
          row.actor_email || "—"
        ),
    },
    {id: "path", title: "请求路径", hideWhenCompact: true, render: row => <EllipsisText text={row.path} mono />},
    {id: "status", title: "状态码", align: "center", render: row => <Badge variant="soft" tone={row.status_code >= 400 ? "bad" : "ok"}>{row.status_code}</Badge>},
    {id: "duration", title: "耗时", align: "number", hideWhenNarrow: true, render: row => durationText(row.latency_ms)},
    {id: "time", title: "时间", hideWhenNarrow: true, render: row => date(row.created_at)},
    {id: "detail", title: "详情", align: "end", render: row => <Button variant="ghost" size="sm" onClick={() => select(row.id)}>查看</Button>},
  ];

  const query = new URLSearchParams({
    q: keyword,
    action: debouncedAction,
    method,
    success: result,
    exclude_readonly: excludeReadonly ? "true" : "false",
  });
  if (siteKeyFilter) {
    query.set("site_key", siteKeyFilter);
  }

  return (
    <WorkspaceStage flush>
      <FilterBar sticky>
        <div className="obs-filter-row">
          <SearchInput value={search} onChange={setSearch} placeholder="搜索路径、操作或操作者" />
          <FilterSlot>
            <Select aria-label="站点筛选" value={siteKeyFilter} onChange={event => setSiteKeyFilter(event.target.value)}>
              <option value="">全部站点</option>
              {(sitesState?.value?.items ?? []).map(site => (
                <option key={site.site_key} value={site.site_key}>{site.name} ({site.site_key})</option>
              ))}
            </Select>
          </FilterSlot>
          <FilterSlot>
            <Input
              aria-label="操作类型筛选"
              value={actionFilter}
              placeholder="筛选 action（如 users.update）"
              onChange={event => setActionFilter(event.target.value)}
            />
          </FilterSlot>
          <FilterSlot>
            <Select aria-label="请求方法" value={method} onChange={event => setMethod(event.target.value)}>
              <option value="">全部方法</option>
              {["GET", "POST", "PUT", "PATCH", "DELETE"].map(value => <option key={value}>{value}</option>)}
            </Select>
          </FilterSlot>
          <FilterSlot>
            <Select aria-label="请求结果" value={result} onChange={event => setResult(event.target.value)}>
              <option value="">全部结果</option>
              <option value="true">成功</option>
              <option value="false">失败</option>
            </Select>
          </FilterSlot>
          <Switch checked={excludeReadonly} label="隐藏高频只读查询" onChange={setExcludeReadonly} />
          <div className="obs-filter-spacer">
            <RefreshButton iconOnly size="default" variant="ghost" label="刷新审计" onClick={() => revise(v => v + 1)} />
            <Button variant="destructive" onClick={() => { action.clearError(); clear(true); }}>清空日志</Button>
          </div>
        </div>
      </FilterBar>
      <div className="swift-pane-table">
        <RemoteTable
          path={base + "?" + query}
          schema={entry}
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
              <InsetRow label="时间" hint={date(item.created_at)} />
              <InsetRow label="站点">{item.site_key ? <span className="code-mono">{item.site_key}</span> : "全局"}</InsetRow>
              <InsetRow label="请求"><span className="code-mono">{item.method} {item.path}</span></InsetRow>
              <InsetRow label="操作账号">
                {item.actor_user_id ? <EntityLink kind="user" id={item.actor_user_id} label={item.actor_email || `用户 #${item.actor_user_id}`} /> : (item.actor_email || "—")}
              </InsetRow>
              <InsetRow label="认证方式" hint={authLabels[item.auth_method] ?? enumLabel(item.auth_method)} />
              <InsetRow label="来源 IP"><span className="code-mono">{item.client_ip || "—"}</span></InsetRow>
              <InsetRow label="状态码 / 耗时" hint={item.status_code + " / " + durationText(item.latency_ms)} />
              {item.request_id && <InsetRow label="请求追踪号"><TraceId value={item.request_id} linkToOps /></InsetRow>}
            </InsetGroup>
          )}</Resource>
        </Overlay>
      )}

      {clearing && (
        <StepUpDialog
          title="清空全站审计日志"
          description="清空操作会永久移除现有历史审计日志，官方将单独记录本次清空事件。"
          critical
          confirmLabel="确认清空"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => clear(false)}
          onConfirm={({totp}) =>
            void action.run(async () => {
              const response = await api(base + "/clear", z.object({deleted: z.number()}), "POST", {totp});
              clear(false);
              revise(value => value + 1);
              toast(`已清空 ${response.deleted} 条审计记录`);
            })
          }
        />
      )}
    </WorkspaceStage>
  );
}
