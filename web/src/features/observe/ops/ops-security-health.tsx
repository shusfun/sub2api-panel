import {useMemo, useState} from "react";
import type {z} from "zod";
import {api} from "@/lib/http";
import {count, date} from "@/lib/format";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {
  opsAuthCacheHealthSchema, opsIngressRejectHealthSchema, opsIngressRejectRowSchema,
} from "@/schemas";
import {
  Badge, FilterBar, FilterSlot, InlineStack, InsetGroup, InsetRow, KpiStrip, Panel,
  RemoteTable, Resource, SearchInput, Select, SiteScopeEmptyState, Stack, StatusDot, withSiteKey,
  type Column,
} from "@/ui";

type IngressRejectRow = z.infer<typeof opsIngressRejectRowSchema>;

const reasonOptions = [
  ["", "全部拒绝原因"],
  ["api_key_required", "缺少 API Key"],
  ["invalid_api_key", "无效 API Key"],
  ["invalid_auth_rate_limited", "鉴权失败限流"],
  ["api_key_auth_overloaded", "鉴权过载"],
  ["api_key_disabled", "Key 已禁用"],
  ["ip_restricted", "IP 受限"],
  ["user_inactive", "用户未激活"],
  ["group_deleted", "分组已删除"],
  ["group_disabled", "分组已禁用"],
  ["group_not_allowed", "无权访问分组"],
  ["group_unassigned", "未分配分组"],
  ["query_api_key_deprecated", "Query 传参已废弃"],
  ["other", "其他"],
] as const;

const reasonLabelMap = Object.fromEntries(reasonOptions) as Record<string, string>;

const routeFamilyOptions = [
  ["", "全部路由族"],
  ["chat_completions", "Chat Completions"],
  ["responses", "Responses"],
  ["messages", "Messages"],
  ["embeddings", "Embeddings"],
  ["images", "Images"],
  ["videos", "Videos"],
  ["models", "Models"],
  ["gemini", "Gemini"],
  ["codex", "Codex"],
  ["antigravity", "Antigravity"],
  ["other", "其他"],
] as const;

const protocolOptions = [
  ["", "全部协议"],
  ["openai", "OpenAI"],
  ["anthropic", "Anthropic"],
  ["google", "Google"],
  ["gateway", "Gateway"],
  ["other", "其他"],
] as const;

function formatDurationNs(ns: number): string {
  if (!Number.isFinite(ns) || ns <= 0) return "0 ms";
  const ms = ns / 1_000_000;
  if (ms < 1000) return `${Math.round(ms)} ms`;
  return `${(ms / 1000).toFixed(1)} s`;
}

const rejectColumns: Column<IngressRejectRow>[] = [
  {
    id: "bucket",
    title: "时间窗",
    width: "time",
    render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.bucket_start)}</span>,
  },
  {
    id: "reason",
    title: "拒绝原因",
    width: "primary",
    grow: true,
    render: row => (
      <InlineStack density="compact" wrap>
        <Badge variant="soft" tone={row.reject_reason === "invalid_auth_rate_limited" ? "bad" : "warn"}>
          {reasonLabelMap[row.reject_reason] ?? row.reject_reason}
        </Badge>
        <span className="muted text-fine">{row.route_family}</span>
        <span className="muted text-fine">{row.protocol}</span>
      </InlineStack>
    ),
  },
  {
    id: "ip",
    title: "来源 IP / 前缀",
    width: "text",
    render: row => <span className="code-mono text-fine">{row.client_ip || "—"}</span>,
  },
  {
    id: "count",
    title: "拦截次数",
    width: "number",
    align: "number",
    render: row => <span className="weir-digits">{count.format(row.request_count)}</span>,
  },
  {
    id: "last_seen",
    title: "最近出现",
    width: "time",
    render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.last_seen)}</span>,
  },
];

export function OpsSecurityHealthPanel({
  siteKey,
  timeRange,
  revision,
}: {
  siteKey: string;
  timeRange: string;
  revision: number;
}) {
  const [reason, setReason] = useState("");
  const [routeFamily, setRouteFamily] = useState("");
  const [protocol, setProtocol] = useState("");
  const [clientIP, setClientIP] = useState("");
  const debouncedIP = useDebouncedValue(clientIP.trim(), 240);

  const rejectHealth = useResource(
    () => api(withSiteKey("/admin/ops/ingress-rejections/health", siteKey), opsIngressRejectHealthSchema),
    `ops-ingress-health:${siteKey}`,
    Boolean(siteKey),
    revision,
  );
  const authCache = useResource(
    () => api(withSiteKey("/admin/ops/auth-cache-invalidation/health", siteKey), opsAuthCacheHealthSchema),
    `ops-auth-cache-health:${siteKey}`,
    Boolean(siteKey),
    revision,
  );

  const listPath = useMemo(() => {
    const p = new URLSearchParams({time_range: timeRange});
    if (reason) p.set("reason", reason);
    if (routeFamily) p.set("route_family", routeFamily);
    if (protocol) p.set("protocol", protocol);
    if (debouncedIP) p.set("client_ip", debouncedIP);
    return withSiteKey(`/admin/ops/ingress-rejections?${p.toString()}`, siteKey);
  }, [debouncedIP, protocol, reason, routeFamily, siteKey, timeRange]);

  if (!siteKey) {
    return (
      <SiteScopeEmptyState
        feature="入口拒绝与认证缓存健康"
        description="入口拒绝聚合与认证缓存失效健康度按单站查询。请在顶部范围选择器中切换到具体站点。"
      />
    );
  }

  const rh = rejectHealth?.value;

  return (
    <Stack>
      <Panel title="认证缓存失效健康">
        <Resource state={authCache}>
          {ac => (
            <div className="split-grid-2">
              <InsetGroup title="失效 Outbox 与订阅">
                <InsetRow label="Outbox 运行状态">
                  <InlineStack density="compact">
                    <StatusDot tone={ac.outbox.running ? "ok" : "bad"} />
                    <span className="text-fine">{ac.outbox.running ? "运行中" : "已停止"}</span>
                  </InlineStack>
                </InsetRow>
                <InsetRow label="订阅通道连接">
                  <InlineStack density="compact">
                    <StatusDot tone={ac.subscriber.connected ? "ok" : "bad"} />
                    <span className="text-fine">{ac.subscriber.connected ? "已连接" : "未连接"}</span>
                  </InlineStack>
                </InsetRow>
                <InsetRow label="待处理 / 已处理 / 失败">
                  <span className="weir-digits text-fine">
                    {count.format(ac.outbox.pending)} / {count.format(ac.outbox.processed)} / {count.format(ac.outbox.failures)}
                  </span>
                </InsetRow>
                <InsetRow label="最老延迟 / 健康 SLA / 恢复 SLA">
                  <span className="weir-digits text-fine">
                    {formatDurationNs(ac.outbox.oldest_lag)} / {formatDurationNs(ac.outbox.healthy_sla)} / {formatDurationNs(ac.outbox.recovery_sla)}
                  </span>
                </InsetRow>
                {(ac.outbox.last_error || ac.outbox.stats_error) && (
                  <InsetRow label="最近异常" hint={ac.outbox.last_error || ac.outbox.stats_error} />
                )}
              </InsetGroup>

              <InsetGroup title="鉴权查询与防爆破">
                <InsetRow label="鉴权并发占用">
                  <span className="weir-digits text-fine">
                    {count.format(ac.lookup.in_flight)} / {count.format(ac.lookup.capacity)}（拒绝 {count.format(ac.lookup.rejected)}）
                  </span>
                </InsetRow>
                <InsetRow label="防爆破限流器">
                  <InlineStack density="compact">
                    <StatusDot tone={ac.invalid_abuse.enabled ? "ok" : "warn"} />
                    <span className="text-fine">{ac.invalid_abuse.enabled ? "已启用" : "未启用"}</span>
                  </InlineStack>
                </InsetRow>
                <InsetRow label="跟踪基数 / 容量">
                  <span className="weir-digits text-fine">
                    {count.format(ac.invalid_abuse.tracked)} / {count.format(ac.invalid_abuse.capacity)}
                  </span>
                </InsetRow>
                <InsetRow label="已拦截 / 全局熔断 / 溢出">
                  <span className="weir-digits text-fine">
                    {count.format(ac.invalid_abuse.blocks)} / {count.format(ac.invalid_abuse.global_blocked)} / {count.format(ac.invalid_abuse.overflowed)}
                  </span>
                </InsetRow>
              </InsetGroup>
            </div>
          )}
        </Resource>
      </Panel>

      {rh && (
        <KpiStrip
          items={[
            {
              id: "ingress-card",
              label: "入口拒绝基数",
              value: `${count.format(rh.cardinality)} / ${count.format(rh.capacity)}`,
              delta: rh.accepting ? "正常接收中" : "已暂停接收",
              tone: rh.accepting ? "ok" : "bad",
            },
            {
              id: "ingress-flushed",
              label: "已上报拒绝请求",
              value: count.format(rh.flushed_request_count),
              tone: "neutral",
            },
            {
              id: "ingress-dropped",
              label: "丢弃 / 溢出",
              value: `${count.format(rh.dropped_count)} / ${count.format(rh.overflowed_count)}`,
              tone: rh.dropped_count > 0 || rh.overflowed_count > 0 ? "warn" : "ok",
            },
            {
              id: "ingress-fail",
              label: "刷盘失败次数",
              value: count.format(rh.flush_failure_count),
              delta: rh.last_error || undefined,
              tone: rh.flush_failure_count > 0 ? "bad" : "ok",
            },
          ]}
        />
      )}

      <Panel title="入口拒绝聚合明细（IPv4 按 /24、IPv6 按 /64 脱敏）" padded={false}>
        <FilterBar>
          <div className="obs-filter-row">
            <FilterSlot>
              <Select value={reason} aria-label="拒绝原因筛选" onChange={e => setReason(e.target.value)}>
                {reasonOptions.map(([val, label]) => (
                  <option key={val} value={val}>{label}</option>
                ))}
              </Select>
            </FilterSlot>
            <FilterSlot>
              <Select value={routeFamily} aria-label="路由族筛选" onChange={e => setRouteFamily(e.target.value)}>
                {routeFamilyOptions.map(([val, label]) => (
                  <option key={val} value={val}>{label}</option>
                ))}
              </Select>
            </FilterSlot>
            <FilterSlot>
              <Select value={protocol} aria-label="协议筛选" onChange={e => setProtocol(e.target.value)}>
                {protocolOptions.map(([val, label]) => (
                  <option key={val} value={val}>{label}</option>
                ))}
              </Select>
            </FilterSlot>
            <SearchInput value={clientIP} onChange={setClientIP} placeholder="按 IP 或前缀筛选…" ariaLabel="筛选客户端 IP" />
          </div>
        </FilterBar>

        <RemoteTable
          key={listPath}
          path={listPath}
          schema={opsIngressRejectRowSchema}
          columns={rejectColumns}
          rowID={row => row.id}
          label="入口拒绝聚合"
          revision={revision}
        />
      </Panel>
    </Stack>
  );
}
