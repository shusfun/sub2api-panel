import {useState} from "react";
import {ShieldAlert, Snowflake, Wrench} from "lucide-react";
import type {z} from "zod";
import {api} from "@/lib/http";
import {date, durationText, enumLabel} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {account, empty, opsErrorDetailSchema, opsErrorRowSchema, opsRequestRowSchema, page} from "@/schemas";
import {navigateTo} from "@/app/route";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, EllipsisText, EntityLink, ErrorLine, Feedback, InlineStack, InsetGroup, InsetRow,
  Inspector, PlatformBadge, Resource, Status, Switch, TimingBar, TraceId, withSiteKey, type Column,
} from "@/ui";
import {OpsCooldownRuleDialog, OpsPassthroughRuleDialog} from "./ops-rule-dialogs";

export type OpsErrorRow = z.infer<typeof opsErrorRowSchema>;
export type OpsRequestRow = z.infer<typeof opsRequestRowSchema>;

const phaseLabels: Record<string, string> = {
  auth: "鉴权校验",
  routing: "路由调度",
  upstream: "上游调用",
  response: "响应返回",
  rate_limit: "限流控制",
  concurrency: "并发排队",
  billing: "计费扣款",
  request: "请求解析",
  timeout: "请求超时",
  network: "网络连接",
  unknown: "未知阶段",
};

const ownerLabels: Record<string, string> = {
  client: "客户端",
  provider: "上游渠道",
  upstream: "上游渠道",
  platform: "网关系统",
  gateway: "网关系统",
  system: "网关系统",
  account: "上游账号",
};

const errorTypeLabels: Record<string, string> = {
  upstream_error: "上游返回异常",
  request_error: "请求异常",
  rate_limit: "触发限流",
  rate_limited: "触发限流",
  overload: "上游过载",
  overloaded: "上游过载",
  timeout: "响应超时",
  auth_error: "鉴权失败",
  unauthorized: "鉴权失败",
  invalid_request: "请求参数无效",
  insufficient_balance: "余额不足",
  no_available_account: "无可用账号",
  context_canceled: "客户端断开",
};

export function phaseLabel(value: string | null | undefined): string {
  if (!value) return "";
  const key = value.trim().toLowerCase();
  return phaseLabels[key] ?? enumLabel(value, value);
}

export function ownerLabel(value: string | null | undefined): string {
  if (!value) return "上游渠道";
  const key = value.trim().toLowerCase();
  return ownerLabels[key] ?? enumLabel(value, value);
}

export function errorTypeLabel(value: string | null | undefined): string {
  if (!value) return "";
  const key = value.trim().toLowerCase();
  return errorTypeLabels[key] ?? enumLabel(value, value);
}

export const opsErrorColumns: Column<OpsErrorRow>[] = [
  {id: "time", title: "时间", width: "time", render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.created_at)}</span>},
  {
    id: "status",
    title: "状态码 / 阶段",
    width: "status",
    render: row => (
      <InlineStack density="compact">
        <Badge variant="soft" tone={row.status_code >= 500 ? "bad" : "warn"}>{row.status_code}</Badge>
        {row.upstream_status_code ? <span className="muted code-mono whitespace-nowrap weir-digits">→ {row.upstream_status_code}</span> : null}
        <span className="muted text-fine whitespace-nowrap">{phaseLabel(row.phase) || errorTypeLabel(row.type) || "请求异常"}</span>
      </InlineStack>
    ),
  },
  {id: "model", title: "模型", width: "text", render: row => <EllipsisText className="compact-model code-mono" text={row.model || row.requested_model || "—"} />},
  {
    id: "entities",
    title: "关联用户 / 分组 / 上游账号",
    width: "primary",
    grow: true,
    render: row => (
      <InlineStack density="compact" wrap>
        {row.user_id && <EntityLink kind="user" id={row.user_id} label={row.user_email || `用户 ${row.user_id}`} />}
        {row.group_id && <EntityLink kind="group" id={row.group_id} label={row.group_name || `渠道分组 ${row.group_id}`} />}
        {row.account_id && <EntityLink kind="account" id={row.account_id} label={row.account_name || `上游账号 ${row.account_id}`} />}
      </InlineStack>
    ),
  },
  {id: "trace", title: "请求编号", width: "short", render: row => <TraceId value={row.request_id} />},
  {id: "state", title: "状态", width: "status", align: "center", render: row => <Status value={row.resolved ? "resolved" : "error"} />},
];

export const opsRequestColumns: Column<OpsRequestRow>[] = [
  {id: "time", title: "时间", width: "time", render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.created_at)}</span>},
  {
    id: "kind",
    title: "状态码 / 阶段",
    width: "status",
    render: row => (
      <InlineStack density="compact">
        <Badge variant="soft" tone={row.kind === "error" ? "bad" : "ok"}>{row.status_code ?? (row.kind === "error" ? "异常" : "200")}</Badge>
        {row.phase && <span className="muted text-fine whitespace-nowrap">{phaseLabel(row.phase)}</span>}
      </InlineStack>
    ),
  },
  {id: "platform", title: "平台 / 模型", width: "text", render: row => <InlineStack density="compact"><PlatformBadge platform={row.platform} /><EllipsisText className="compact-model code-mono" text={row.model || "—"} /></InlineStack>},
  {
    id: "links",
    title: "路由归属",
    width: "primary",
    grow: true,
    render: row => (
      <InlineStack density="compact" wrap>
        {row.user_id && <EntityLink kind="user" id={row.user_id} />}
        {row.group_id && <EntityLink kind="group" id={row.group_id} />}
        {row.account_id && <EntityLink kind="account" id={row.account_id} />}
      </InlineStack>
    ),
  },
  {id: "ttft", title: "首字 TTFT", width: "number", align: "number", render: row => durationText(row.first_token_ms)},
  {id: "dur", title: "总耗时", width: "number", align: "number", render: row => durationText(row.duration_ms)},
  {id: "req", title: "请求编号", width: "short", render: row => <TraceId value={row.request_id} />},
];

export function OpsErrorInspector({
  siteKey,
  open,
  errorRow,
  errorSource,
  onClose,
  onPrev,
  onNext,
  onUpdated,
  onRefresh,
}: {
  siteKey: string;
  open: boolean;
  errorRow?: OpsErrorRow;
  errorSource: "request-errors" | "upstream-errors" | "requests";
  onClose: () => void;
  onPrev?: () => void;
  onNext?: () => void;
  onUpdated: (next: OpsErrorRow) => void;
  onRefresh: () => void;
}) {
  const opsAccess = usePageAccess("ops", siteKey);
  const accountsAccess = usePageAccess("accounts", siteKey);
  const canResolve = opsAccess.can("write");
  const canWritePool = accountsAccess.can("write");
  const recovery = useAction();
  const [recoveryHint, setRecoveryHint] = useState("");
  const [cooldownOpen, setCooldownOpen] = useState(false);
  const [passthroughOpen, setPassthroughOpen] = useState(false);
  const targetEndpoint = errorSource === "upstream-errors" ? "upstream-errors" : "request-errors";
  const detailEnabled = open && Boolean(siteKey) && !!errorRow?.id && errorSource !== "requests";
  const errorDetail = useResource(
    () => api(withSiteKey(`/admin/ops/${targetEndpoint}/${errorRow!.id}`, siteKey), opsErrorDetailSchema),
    detailEnabled ? `ops-err-detail:${siteKey}:${targetEndpoint}:${errorRow!.id}` : "ops-err-detail:none",
    detailEnabled,
  );
  const showRetryWaterfall = open && Boolean(siteKey) && errorSource === "request-errors" && !!errorRow?.id;
  const upstreamRetries = useResource(
    () => api(withSiteKey(`/admin/ops/request-errors/${errorRow!.id}/upstream-errors?page=1`, siteKey), page(opsErrorRowSchema)),
    showRetryWaterfall ? `ops-req-upstreams:${siteKey}:${errorRow!.id}` : "ops-req-upstreams:none",
    showRetryWaterfall,
  );
  const detailValue = errorDetail?.value;
  const summaryText = detailValue?.upstream_error_summary ?? "";
  const suggestedKeywords = detailValue?.suggested_keywords ?? [];

  return (
    <Inspector
      open={open}
      title={errorRow ? `${errorRow.status_code} · ${phaseLabel(errorRow.phase) || errorTypeLabel(errorRow.type) || "请求异常"}` : "错误诊断"}
      subtitle={errorRow ? date(errorRow.created_at) : undefined}
      badge={errorRow ? <PlatformBadge platform={errorRow.platform} /> : undefined}
      onClose={() => { if (cooldownOpen || passthroughOpen) return; setRecoveryHint(""); onClose(); }}
      onPrev={onPrev}
      onNext={onNext}
      busy={recovery.busy}
    >
      {errorRow && (
        <>
          <InsetGroup title="阶段耗时瀑布">
            <InsetRow label="各阶段响应分解" vertical>
              <TimingBar
                phases={[
                  {label: "鉴权校验", ms: errorRow.auth_latency_ms, tone: "cyan"},
                  {label: "路由调度", ms: errorRow.routing_latency_ms, tone: "violet"},
                  {label: "首字 TTFT", ms: errorRow.time_to_first_token_ms, tone: "accent"},
                  {label: "上游总耗时", ms: errorRow.upstream_latency_ms ?? errorRow.response_latency_ms, tone: "warn"},
                ]}
              />
            </InsetRow>
          </InsetGroup>

          <InsetGroup title="结构化诊断摘要">
            <InsetRow label="客户端 / 上游状态码">
              <span className="weir-digits">
                HTTP {errorRow.status_code}
                {errorRow.upstream_status_code ? ` → 上游 ${errorRow.upstream_status_code}` : ""}
              </span>
            </InsetRow>
            <InsetRow label="错误归属与分类">
              <Badge variant="soft" tone={errorRow.is_business_limited ? "warn" : "bad"}>
                {ownerLabel(errorRow.error_owner)} · {errorTypeLabel(errorRow.type) || phaseLabel(errorRow.phase) || "请求异常"}
              </Badge>
            </InsetRow>
            <InsetRow label="请求模型 → 上游模型">
              <span className="code-mono">
                {errorRow.requested_model || errorRow.model || "—"}
                {errorRow.upstream_model && errorRow.upstream_model !== errorRow.requested_model ? ` → ${errorRow.upstream_model}` : ""}
              </span>
            </InsetRow>
            {(errorRow.inbound_endpoint || errorRow.upstream_endpoint) && (
              <InsetRow label="入口 / 上游端点" vertical>
                <span className="code-mono text-fine preserve-lines">
                  {[errorRow.inbound_endpoint, errorRow.upstream_endpoint].filter(Boolean).join(" → ")}
                </span>
              </InsetRow>
            )}
            <InsetRow label="请求编号"><TraceId value={errorRow.request_id} /></InsetRow>
            {errorRow.client_request_id && (
              <InsetRow label="客户端请求号"><span className="code-mono text-fine">{errorRow.client_request_id}</span></InsetRow>
            )}
            <InsetRow label="脱敏报错摘要" vertical>
              {errorDetail?.loading ? (
                <span className="muted text-fine">正在读取报错摘要…</span>
              ) : summaryText ? (
                <div className="code-mono text-fine preserve-lines">{summaryText}</div>
              ) : (
                <span className="muted text-fine">上游未返回可展示的脱敏摘要</span>
              )}
            </InsetRow>
            {suggestedKeywords.length > 0 && (
              <InsetRow label="识别到的规则关键词" vertical>
                <InlineStack density="compact" wrap>
                  {suggestedKeywords.map(word => (
                    <Badge key={word} variant="soft" tone="info">{word}</Badge>
                  ))}
                </InlineStack>
              </InsetRow>
            )}
            <InsetRow label="标记为已处理" hint={errorRow.resolved && errorRow.resolved_at ? `处理于 ${date(errorRow.resolved_at)}` : undefined}>
              <Switch
                hideLabel
                label="标记错误已处理"
                checked={errorRow.resolved}
                disabled={recovery.busy || !canResolve}
                onChange={next => void recovery.run(async () => {
                  const target = errorSource === "upstream-errors" ? "upstream-errors" : "request-errors";
                  await api(withSiteKey(`/admin/ops/${target}/${errorRow.id}/resolve`, siteKey), empty, "PUT", {resolved: next});
                  onUpdated({...errorRow, resolved: next});
                })}
              />
            </InsetRow>
          </InsetGroup>

          {showRetryWaterfall && (
            <InsetGroup title="关联上游重试瀑布">
              <Resource state={upstreamRetries}>
                {result => result.items.length ? (
                  <>
                    {result.items.map((item, idx) => (
                      <InsetRow
                        key={item.id}
                        label={<span className="weir-digits">{`第 ${idx + 1} 次上游尝试 · HTTP ${item.upstream_status_code ?? item.status_code}`}</span>}
                        hint={`${date(item.created_at)} · ${phaseLabel(item.phase) || errorTypeLabel(item.type) || "上游调用"}${item.upstream_latency_ms != null ? ` · ${durationText(item.upstream_latency_ms)}` : ""}`}
                      >
                        <InlineStack density="compact">
                          {item.account_id && <EntityLink kind="account" id={item.account_id} label={item.account_name || `上游账号 ${item.account_id}`} />}
                          <Badge variant="soft" tone={(item.upstream_status_code ?? item.status_code) >= 500 ? "bad" : "warn"}>
                            {item.upstream_model || item.model || "—"}
                          </Badge>
                        </InlineStack>
                      </InsetRow>
                    ))}
                  </>
                ) : (
                  <InsetRow label="无关联上游重试记录" hint="本次客户端报错未触发多次上游故障切换。" />
                )}
              </Resource>
            </InsetGroup>
          )}

          <InsetGroup title="四维关联实体直达">
            {errorRow.user_id && <InsetRow label="调用用户"><EntityLink kind="user" id={errorRow.user_id} label={errorRow.user_email || `用户 ${errorRow.user_id}`} /></InsetRow>}
            {errorRow.api_key_id && (
              <InsetRow label="API Key">
                <EntityLink kind="key" id={errorRow.api_key_id} label={errorRow.api_key_name || `密钥 ${errorRow.api_key_id}`} extra={errorRow.user_id ? {user_id: errorRow.user_id} : undefined} />
              </InsetRow>
            )}
            {errorRow.group_id && <InsetRow label="调度分组"><EntityLink kind="group" id={errorRow.group_id} label={errorRow.group_name || `渠道分组 ${errorRow.group_id}`} /></InsetRow>}
            {errorRow.account_id && <InsetRow label="故障上游账号"><EntityLink kind="account" id={errorRow.account_id} label={errorRow.account_name || `上游账号 ${errorRow.account_id}`} /></InsetRow>}
          </InsetGroup>

          <InsetGroup title="规则与止血处置">
            {canWritePool && (
              <InsetRow label="基于此错误生成规则" vertical>
                <InlineStack wrap>
                  {errorRow.account_id && (
                    <Button size="xs" variant="default" busy={recovery.busy} onClick={() => setCooldownOpen(true)}>
                      <Snowflake aria-hidden />按此错误加冷却规则
                    </Button>
                  )}
                  <Button size="xs" variant="outline" busy={recovery.busy} onClick={() => setPassthroughOpen(true)}>
                    <ShieldAlert aria-hidden />转为透传规则
                  </Button>
                </InlineStack>
              </InsetRow>
            )}
            {errorRow.account_id && (
              <InsetRow label="故障账号即时动作" vertical>
                <InlineStack wrap>
                  {canWritePool && (
                    <>
                      <Button size="xs" variant="destructive" busy={recovery.busy} onClick={() => void recovery.run(async () => {
                        setRecoveryHint("");
                        await api(withSiteKey(`/admin/accounts/${errorRow.account_id}/scheduling`, siteKey), empty, "PUT", {schedulable: false});
                        setRecoveryHint("已暂停该账号参与调度");
                        onRefresh();
                      })}>
                        暂停调度
                      </Button>
                      <Button size="xs" variant="outline" busy={recovery.busy} onClick={() => void recovery.run(async () => {
                        setRecoveryHint("");
                        await api(withSiteKey(`/admin/accounts/${errorRow.account_id}/recover`, siteKey), account, "POST", {});
                        setRecoveryHint("已执行一键状态恢复（清除报错与限流）");
                        onRefresh();
                      })}>
                        <Wrench aria-hidden />一键清错并恢复
                      </Button>
                      <Button size="xs" variant="outline" busy={recovery.busy} onClick={() => void recovery.run(async () => {
                        setRecoveryHint("");
                        await api(withSiteKey(`/admin/accounts/${errorRow.account_id}/clear-rate-limit`, siteKey), account, "POST", {});
                        setRecoveryHint("已清除该账号限流窗口");
                        onRefresh();
                      })}>
                        清除限流
                      </Button>
                    </>
                  )}
                  <Button size="xs" variant="ghost" onClick={() => navigateTo("accounts", {detail: errorRow.account_id!})}>
                    查看账号详情 →
                  </Button>
                </InlineStack>
              </InsetRow>
            )}
          </InsetGroup>
          <ErrorLine value={recovery.error} />
          {recoveryHint && <Feedback tone="success">{recoveryHint}</Feedback>}
          <OpsCooldownRuleDialog
            siteKey={siteKey}
            open={cooldownOpen}
            errorRow={errorRow}
            suggestedKeywords={suggestedKeywords}
            summary={summaryText}
            onClose={() => setCooldownOpen(false)}
            onSaved={msg => { setRecoveryHint(msg); onRefresh(); }}
          />
          <OpsPassthroughRuleDialog
            siteKey={siteKey}
            open={passthroughOpen}
            errorRow={errorRow}
            suggestedKeywords={suggestedKeywords}
            onClose={() => setPassthroughOpen(false)}
            onSaved={msg => { setRecoveryHint(msg); onRefresh(); }}
          />
        </>
      )}
    </Inspector>
  );
}
