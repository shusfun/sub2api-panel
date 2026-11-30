import {useState} from "react";
import {ShieldAlert, Snowflake, Wrench} from "lucide-react";
import type {z} from "zod";
import {api} from "@/lib/http";
import {date, durationText} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {account, empty, opsErrorDetailSchema, opsErrorRowSchema, opsRequestRowSchema, page} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Badge, Button, EntityLink, ErrorLine, Feedback, InlineStack, InsetGroup, InsetRow,
  Inspector, PlatformBadge, Resource, Status, Switch, TimingBar, TraceId, type Column,
} from "@/ui";
import {PluginContextActions} from "@/features/system/plugins/plugin-actions";
import {OpsCooldownRuleDialog, OpsPassthroughRuleDialog} from "./ops-rule-dialogs";

export type OpsErrorRow = z.infer<typeof opsErrorRowSchema>;
export type OpsRequestRow = z.infer<typeof opsRequestRowSchema>;

export const opsErrorColumns: Column<OpsErrorRow>[] = [
  {id: "time", title: "时间", render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.created_at)}</span>},
  {
    id: "status",
    title: "状态码 / 阶段",
    render: row => (
      <InlineStack density="compact">
        <Badge variant="soft" tone={row.status_code >= 500 ? "bad" : "warn"}>{row.status_code}</Badge>
        {row.upstream_status_code ? <span className="muted code-mono whitespace-nowrap weir-digits">→ {row.upstream_status_code}</span> : null}
        <span className="muted text-fine whitespace-nowrap">{row.phase || row.type}</span>
      </InlineStack>
    ),
  },
  {id: "model", title: "模型", render: row => <span className="compact-model code-mono" title={row.model || row.requested_model}>{row.model || row.requested_model || "—"}</span>},
  {
    id: "entities",
    title: "关联用户 / 分组 / 上游账号",
    render: row => (
      <InlineStack density="compact" wrap>
        {row.user_id && <EntityLink kind="user" id={row.user_id} label={row.user_email || `#${row.user_id}`} />}
        {row.group_id && <EntityLink kind="group" id={row.group_id} label={row.group_name || `分组 #${row.group_id}`} />}
        {row.account_id && <EntityLink kind="account" id={row.account_id} label={row.account_name || `账号 #${row.account_id}`} />}
      </InlineStack>
    ),
  },
  {id: "trace", title: "请求编号", render: row => <TraceId value={row.request_id} />},
  {id: "state", title: "状态", align: "center", render: row => <Status value={row.resolved ? "resolved" : "error"} />},
];

export const opsRequestColumns: Column<OpsRequestRow>[] = [
  {id: "time", title: "时间", render: row => <span className="code-mono">{date(row.created_at)}</span>},
  {
    id: "kind",
    title: "状态码",
    render: row => <Badge variant="soft" tone={row.kind === "error" ? "bad" : "ok"}>{row.status_code ?? (row.kind === "error" ? "错误" : "200")}</Badge>,
  },
  {id: "platform", title: "平台 / 模型", render: row => <InlineStack density="compact"><PlatformBadge platform={row.platform} /><span className="compact-model code-mono" title={row.model}>{row.model}</span></InlineStack>},
  {
    id: "links",
    title: "路由归属",
    render: row => (
      <InlineStack density="compact" wrap>
        {row.user_id && <EntityLink kind="user" id={row.user_id} />}
        {row.group_id && <EntityLink kind="group" id={row.group_id} />}
        {row.account_id && <EntityLink kind="account" id={row.account_id} />}
      </InlineStack>
    ),
  },
  {id: "ttft", title: "首字 TTFT", align: "number", render: row => durationText(row.first_token_ms)},
  {id: "dur", title: "总耗时", align: "number", render: row => durationText(row.duration_ms)},
  {id: "req", title: "Trace", render: row => <TraceId value={row.request_id} />},
];

export function OpsErrorInspector({
  open,
  errorRow,
  errorSource,
  onClose,
  onPrev,
  onNext,
  onUpdated,
  onRefresh,
}: {
  open: boolean;
  errorRow?: OpsErrorRow;
  errorSource: "request-errors" | "upstream-errors" | "requests";
  onClose: () => void;
  onPrev?: () => void;
  onNext?: () => void;
  onUpdated: (next: OpsErrorRow) => void;
  onRefresh: () => void;
}) {
  const recovery = useAction();
  const [recoveryHint, setRecoveryHint] = useState("");
  const [cooldownOpen, setCooldownOpen] = useState(false);
  const [passthroughOpen, setPassthroughOpen] = useState(false);
  const targetEndpoint = errorSource === "upstream-errors" ? "upstream-errors" : "request-errors";
  const detailEnabled = open && !!errorRow?.id && errorSource !== "requests";
  const errorDetail = useResource(
    () => api(`/admin/ops/${targetEndpoint}/${errorRow!.id}`, opsErrorDetailSchema),
    detailEnabled ? `ops-err-detail:${targetEndpoint}:${errorRow!.id}` : "ops-err-detail:none",
    detailEnabled,
  );
  const showRetryWaterfall = open && errorSource === "request-errors" && !!errorRow?.id;
  const upstreamRetries = useResource(
    () => api(`/admin/ops/request-errors/${errorRow!.id}/upstream-errors?page=1`, page(opsErrorRowSchema)),
    showRetryWaterfall ? `ops-req-upstreams:${errorRow!.id}` : "ops-req-upstreams:none",
    showRetryWaterfall,
  );
  const detailValue = errorDetail?.value;
  const summaryText = detailValue?.upstream_error_summary ?? "";
  const suggestedKeywords = detailValue?.suggested_keywords ?? [];

  return (
    <Inspector
      open={open}
      title={errorRow ? `${errorRow.status_code} · ${errorRow.phase || errorRow.type || "请求异常"}` : "错误诊断"}
      subtitle={errorRow ? date(errorRow.created_at) : undefined}
      badge={errorRow ? <PlatformBadge platform={errorRow.platform} /> : undefined}
      onClose={() => { setRecoveryHint(""); onClose(); }}
      onPrev={onPrev}
      onNext={onNext}
      busy={recovery.busy}
    >
      {errorRow && (
        <>
          <InsetGroup title="阶段耗时瀑布 (Instruments)">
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
                {errorRow.error_owner || "upstream"} · {errorRow.type || errorRow.phase}
              </Badge>
            </InsetRow>
            <InsetRow label="请求模型 → 上游模型">
              <span className="code-mono">
                {errorRow.requested_model || errorRow.model || "—"}
                {errorRow.upstream_model && errorRow.upstream_model !== errorRow.requested_model ? ` → ${errorRow.upstream_model}` : ""}
              </span>
            </InsetRow>
            <InsetRow label="请求编号"><TraceId value={errorRow.request_id} /></InsetRow>
            {summaryText && (
              <InsetRow label="脱敏报错摘要" vertical>
                <div className="code-mono text-fine">{summaryText}</div>
              </InsetRow>
            )}
            {suggestedKeywords.length > 0 && (
              <InsetRow label="识别到的规则关键词" vertical>
                <InlineStack density="compact" wrap>
                  {suggestedKeywords.map(word => (
                    <Badge key={word} variant="soft" tone="info">{word}</Badge>
                  ))}
                </InlineStack>
              </InsetRow>
            )}
            <InsetRow label="标记为已处理">
              <Switch
                label="标记错误已处理"
                checked={errorRow.resolved}
                disabled={recovery.busy}
                onChange={next => void recovery.run(async () => {
                  const target = errorSource === "upstream-errors" ? "upstream-errors" : "request-errors";
                  await api(`/admin/ops/${target}/${errorRow.id}/resolve`, empty, "PUT", {resolved: next});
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
                        label={`第 ${idx + 1} 次上游尝试 · HTTP ${item.upstream_status_code ?? item.status_code}`}
                        hint={`${date(item.created_at)} · ${item.phase || item.type || "upstream"}${item.upstream_latency_ms != null ? ` · ${durationText(item.upstream_latency_ms)}` : ""}`}
                      >
                        <InlineStack density="compact">
                          {item.account_id && <EntityLink kind="account" id={item.account_id} label={item.account_name || `账号 #${item.account_id}`} />}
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
            {errorRow.user_id && <InsetRow label="调用用户"><EntityLink kind="user" id={errorRow.user_id} label={errorRow.user_email || `#${errorRow.user_id}`} /></InsetRow>}
            {errorRow.api_key_id && (
              <InsetRow label="API Key">
                <EntityLink kind="key" id={errorRow.api_key_id} label={errorRow.api_key_name || `Key #${errorRow.api_key_id}`} extra={errorRow.user_id ? {user_id: errorRow.user_id} : undefined} />
              </InsetRow>
            )}
            {errorRow.group_id && <InsetRow label="调度分组"><EntityLink kind="group" id={errorRow.group_id} label={errorRow.group_name || `分组 #${errorRow.group_id}`} /></InsetRow>}
            {errorRow.account_id && <InsetRow label="故障上游账号"><EntityLink kind="account" id={errorRow.account_id} label={errorRow.account_name || `账号 #${errorRow.account_id}`} /></InsetRow>}
          </InsetGroup>

          <InsetGroup title="规则与止血处置">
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
            {errorRow.account_id && (
              <InsetRow label="故障账号即时动作" vertical>
                <InlineStack wrap>
                  <Button size="xs" variant="destructive" busy={recovery.busy} onClick={() => void recovery.run(async () => {
                    setRecoveryHint("");
                    await api(`/admin/accounts/${errorRow.account_id}/scheduling`, empty, "PUT", {schedulable: false});
                    setRecoveryHint("已暂停该账号参与调度");
                    onRefresh();
                  })}>
                    暂停调度
                  </Button>
                  <Button size="xs" variant="outline" busy={recovery.busy} onClick={() => void recovery.run(async () => {
                    setRecoveryHint("");
                    await api(`/admin/accounts/${errorRow.account_id}/recover`, account, "POST", {});
                    setRecoveryHint("已执行一键状态恢复（清除报错与限流）");
                    onRefresh();
                  })}>
                    <Wrench aria-hidden />一键清错并恢复
                  </Button>
                  <Button size="xs" variant="outline" busy={recovery.busy} onClick={() => void recovery.run(async () => {
                    setRecoveryHint("");
                    await api(`/admin/accounts/${errorRow.account_id}/clear-rate-limit`, account, "POST", {});
                    setRecoveryHint("已清除该账号限流窗口");
                    onRefresh();
                  })}>
                    清除限流
                  </Button>
                  <Button size="xs" variant="ghost" onClick={() => navigateTo("accounts", {detail: errorRow.account_id!})}>
                    查看账号详情 →
                  </Button>
                </InlineStack>
              </InsetRow>
            )}
          </InsetGroup>
          <PluginContextActions target="ops-error" entityId={errorRow.id} />
          <ErrorLine value={recovery.error} />
          {recoveryHint && <Feedback tone="success">{recoveryHint}</Feedback>}
          <OpsCooldownRuleDialog
            open={cooldownOpen}
            errorRow={errorRow}
            suggestedKeywords={suggestedKeywords}
            summary={summaryText}
            onClose={() => setCooldownOpen(false)}
            onSaved={msg => { setRecoveryHint(msg); onRefresh(); }}
          />
          <OpsPassthroughRuleDialog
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
