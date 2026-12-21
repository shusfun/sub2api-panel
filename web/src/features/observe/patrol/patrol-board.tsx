import {useEffect, useState} from "react";
import {Play, Plus, Settings2} from "lucide-react";
import type {z} from "zod";
import {api} from "@/lib/http";
import {compactTokens, count, date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {patrolBoardSchema, patrolRunDetailSchema} from "@/schemas";
import {
  Badge, Button, ChevronMorphIcon, EmptyState, ErrorLine, FilterSlot, InlineStack, KpiStrip,
  PlatformBadge, QualitySparkBars, RefreshButton, Resource, Select, Stack, Verdict, withSiteKey,
  type KpiItem, type SiteGateStatus, type SiteScope,
} from "@/ui";
import {PatrolSiteWriteGate} from "./index";
import {PatrolRunDetailDialog} from "./patrol-details";
import {PatrolAccountBreakdownStrip, PatrolHistorySection, patrolVerdictBadge} from "./patrol-history";
import {buildPatrolPath, formatPatrolSiteLabel, patrolSingleSiteKey} from "./patrol-scope";

type PatrolBoard = z.infer<typeof patrolBoardSchema>;
type PatrolGroupRow = PatrolBoard["groups"][number];

export const verdictBadge = patrolVerdictBadge;

export function engineLabel(engine: string) {
  switch (engine) {
    case "lmfpd":
      return "LM 指纹";
    case "template":
      return "自定义模板";
    default:
      return "糖果快检";
  }
}

export function effortLabel(effort?: string) {
  switch (effort) {
    case "low":
      return "低推理";
    case "medium":
      return "中推理";
    case "high":
      return "高推理";
    default:
      return effort || "";
  }
}

function formatIntervalLabel(mins: number) {
  if (mins >= 1440) return `每 ${Math.round(mins / 1440)} 天`;
  if (mins >= 60 && mins % 60 === 0) return `每 ${mins / 60} 小时`;
  return `每 ${mins} 分钟`;
}

function formatCountdown(sec: number) {
  if (sec <= 0) return "即将调度";
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
}

export function PatrolBoardSection({
  scope,
  sites = [],
  fixedSiteKey,
  revision = 0,
  canCreate = false,
  onRefresh,
  onEditPolicy,
  onOpenTemplates,
}: {
  scope?: SiteScope;
  sites?: readonly SiteGateStatus[];
  fixedSiteKey?: string;
  revision?: number;
  canCreate?: boolean;
  onRefresh?: () => void;
  onEditPolicy?: (policyID?: number, siteKey?: string) => void;
  onOpenTemplates?: () => void;
}) {
  const singleSite = patrolSingleSiteKey(scope, fixedSiteKey);
  const isSingleSite = Boolean(singleSite);
  const [localRev, bump] = useState(0);
  const mergedRev = revision + localRev;
  const boardPath = buildPatrolPath("/patrol", scope, fixedSiteKey);
  const boardState = useResource(
    () => api(boardPath, patrolBoardSchema, "GET"),
    boardPath,
    true,
    mergedRev,
  );
  const [groupScope, setGroupScope] = useState("all");
  const [detailTarget, setDetailTarget] = useState<{id: number; siteKey: string}>();
  const [expandedIDs, setExpandedIDs] = useState<Record<number, boolean>>({});
  const [countdown, setCountdown] = useState(0);
  const triggerAct = useAction();

  const toggleHistory = (policyID: number) =>
    setExpandedIDs(prev => ({...prev, [policyID]: !prev[policyID]}));

  useEffect(() => {
    setCountdown(boardState?.value?.next_countdown_sec ?? 0);
  }, [boardState?.value?.next_countdown_sec, boardState?.value?.synced_at]);

  useEffect(() => {
    if (countdown <= 0) return;
    const timer = window.setInterval(() => setCountdown(v => Math.max(0, v - 1)), 1000);
    return () => window.clearInterval(timer);
  }, [countdown > 0]);

  const reload = () => {
    bump(v => v + 1);
    onRefresh?.();
  };

  return (
    <Resource state={boardState}>
      {board => {
        const visibleGroups = groupScope === "all"
          ? board.groups
          : board.groups.filter(g => String(g.policy_id) === groupScope);

        const stripItems: KpiItem[] = [
          {
            id: "groups",
            label: "巡检计划",
            value: count.format(board.group_count),
            delta: `${board.healthy_groups} 个不降智 · ${board.degraded_groups} 个需关注 · ${board.idle_groups} 个免检或待测`,
          },
          {
            id: "rate",
            label: "综合不降智率",
            value: board.overall_healthy_rate === null ? "—" : `${board.overall_healthy_rate.toFixed(1)}%`,
            tone: board.overall_healthy_rate !== null && board.overall_healthy_rate < 85 ? "bad" : "ok",
            delta: `${board.total_healthy_runs}/${board.total_valid_runs} 次有效检测 · ${board.total_failed_runs} 次失败不计入比率`,
          },
          {
            id: "duration",
            label: "分组平均耗时",
            value: board.avg_duration_ms === null ? "—" : `${(board.avg_duration_ms / 1000).toFixed(1)}s`,
            delta: "各组最近一次已完成有效检测均值",
          },
          {
            id: "tokens",
            label: "近期检测 Token",
            value: compactTokens(board.recent_tokens),
            delta: `今日低峰智能免检 ${board.idle_skipped_today} 轮 · 约省 ${compactTokens(board.estimated_saved_tokens)} Token`,
          },
        ];

        return (
          <Stack>
            <Verdict
              tone={!board.enabled ? "info" : board.degraded_groups > 0 ? "warn" : "ok"}
              title={!board.enabled ? "巡检已暂停" : board.degraded_groups > 0 ? `${board.degraded_groups} 个分组需要关注` : "所有分组运行正常"}
              detail={`${board.enabled ? "智能流量门控巡检运行中 · " : ""}同步于 ${date(board.synced_at)}`}
              actions={
                <InlineStack wrap>
                  {board.groups.length > 1 && (
                    <FilterSlot>
                      <Select aria-label="计划范围" value={groupScope} onChange={e => setGroupScope(e.target.value)}>
                        <option value="all">全部计划 ({board.groups.length})</option>
                        {board.groups.map(g => (
                          <option key={g.policy_id} value={String(g.policy_id)}>
                            {g.plan_name || (g.target_type === "account" ? (g.account_name || `上游账号 ${g.account_id}`) : (g.group_name || `渠道分组 ${g.group_id}`))}
                          </option>
                        ))}
                      </Select>
                    </FilterSlot>
                  )}
                  {canCreate && onOpenTemplates && (
                    <Button size="sm" variant="outline" onClick={onOpenTemplates}><Settings2 aria-hidden />探针模板</Button>
                  )}
                  {canCreate && onEditPolicy && (
                    <Button size="sm" onClick={() => onEditPolicy(undefined, singleSite || undefined)}><Plus aria-hidden />新增巡检计划</Button>
                  )}
                </InlineStack>
              }
            />

            <KpiStrip items={stripItems} />
            <ErrorLine value={triggerAct.error} />

            <section className="patrol-section-surface" aria-label="分组巡检概览">
              <div className="patrol-section-head">
                <InlineStack wrap>
                  <h2>巡检计划概览</h2>
                  <Badge variant="soft" tone="neutral">下轮调度 · <span className="weir-digits">{formatCountdown(countdown)}</span></Badge>
                </InlineStack>
                <InlineStack wrap><RefreshButton size="sm" onClick={reload} /></InlineStack>
              </div>

              <div className="patrol-legend-bar">
                <div className="patrol-legend-items">
                  <span className="patrol-legend-key"><i className="patrol-legend-swatch" data-tone="ok" aria-hidden />不降智</span>
                  <span className="patrol-legend-key"><i className="patrol-legend-swatch" data-tone="bad" aria-hidden />降智需关注</span>
                  <span className="patrol-legend-key"><i className="patrol-legend-swatch" data-tone="skipped" aria-hidden />无人使用免检（0 Token）</span>
                  <span className="patrol-legend-key"><i className="patrol-legend-swatch" aria-hidden />请求失败 / 无数据</span>
                </div>
                <span>支持按渠道或单个上游账号建多条计划；开启「仅在使用时检测」后，无流量自动免检省 Token。</span>
              </div>

              {visibleGroups.length === 0 ? (
                <div className="stage-body">
                  <EmptyState
                    title="暂无巡检计划"
                    description={canCreate ? "按渠道或指定上游账号添加检测计划，无人使用时自动休眠省 Token。" : "当前范围暂无巡检计划。"}
                    action={canCreate && onEditPolicy ? <Button size="sm" onClick={() => onEditPolicy(undefined, singleSite || undefined)}>新增首个巡检计划</Button> : undefined}
                  />
                </div>
              ) : (
                visibleGroups.map((row: PatrolGroupRow) => {
                  const isAccount = row.target_type === "account";
                  const title = row.plan_name || (isAccount ? (row.account_name || `上游账号 ${row.account_id}`) : (row.group_name || `渠道分组 ${row.group_id}`));
                  const historyOpen = Boolean(expandedIDs[row.policy_id]);
                  const tags = [
                    row.model || "默认模型",
                    effortLabel(row.effort),
                    !isAccount ? `倍率 ${row.rate_multiplier}×` : "",
                    engineLabel(row.engine),
                    formatIntervalLabel(row.interval_minutes),
                    row.active_only ? (isAccount ? "账号在用触发" : `≥${row.min_active_users} 人在用触发`) : "固定周期",
                  ].filter(Boolean);

                  return (
                    <div key={row.policy_id} className="patrol-group-block">
                      <div className="patrol-group-row">
                        <div className="patrol-group-id">
                          <InlineStack wrap>
                            {!isSingleSite && (
                              <Badge variant="tag">{formatPatrolSiteLabel(row.site_key, row.site_name, sites)}</Badge>
                            )}
                            {!row.site_online && (
                              <Badge variant="soft" tone="warn">Gate 离线</Badge>
                            )}
                            <PlatformBadge platform={row.platform} />
                            <Badge variant="soft" tone={isAccount ? "info" : "neutral"}>{isAccount ? "上游账号" : "渠道分组"}</Badge>
                            <span className="patrol-group-title" title={title}>{title}</span>
                          </InlineStack>
                          <div className="patrol-group-tags">
                            {tags.map(tag => (
                              <Badge key={tag} variant="tag">{tag}</Badge>
                            ))}
                          </div>
                          <div>{patrolVerdictBadge(row.latest_verdict)}</div>
                        </div>

                        <div className="patrol-group-metrics">
                          <div className="patrol-metric-cell">
                            <span>不降智率</span>
                            <strong>{row.healthy_rate === null ? "未知" : `${row.healthy_rate.toFixed(1)}%`}</strong>
                          </div>
                          <div className="patrol-metric-cell">
                            <span>最近耗时</span>
                            <strong>{row.latest_duration_ms === null ? "未知" : `${(row.latest_duration_ms / 1000).toFixed(1)}s`}</strong>
                          </div>
                          <div className="patrol-metric-cell">
                            <span>最近 Token</span>
                            <strong>{row.latest_tokens === null ? "未知" : compactTokens(row.latest_tokens)}</strong>
                          </div>
                        </div>

                        <div className="patrol-group-bars">
                          <QualitySparkBars bars={row.bars} onSelect={id => setDetailTarget({id, siteKey: row.site_key})} />
                        </div>

                        <div className="patrol-group-tail">
                          <span className="muted text-fine weir-digits">{row.latest_at ? date(row.latest_at) : "尚无记录"}</span>
                          <InlineStack wrap>
                            {row.bars.length > 0 && (
                              <Button size="xs" variant="ghost" onClick={() => toggleHistory(row.policy_id)}>
                                <ChevronMorphIcon open={historyOpen} />
                                历史回答 ({row.bars.length})
                              </Button>
                            )}
                            <PatrolSiteWriteGate siteKey={row.site_key}>
                              <Button
                                size="xs"
                                variant="outline"
                                busy={triggerAct.busy}
                                disabled={!row.site_online}
                                onClick={() => void triggerAct.run(async () => {
                                  const run = await api(withSiteKey(`/admin/patrol/policies/${row.policy_id}/run`, row.site_key), patrolRunDetailSchema, "POST", {});
                                  reload();
                                  setDetailTarget({id: run.id, siteKey: row.site_key});
                                })}
                              >
                                <Play aria-hidden />测一次
                              </Button>
                              {onEditPolicy && (
                                <Button size="xs" variant="outline" onClick={() => onEditPolicy(row.policy_id, row.site_key)}>编辑计划</Button>
                              )}
                            </PatrolSiteWriteGate>
                          </InlineStack>
                        </div>
                      </div>

                      {row.account_breakdown && row.account_breakdown.length > 0 && (
                        <PatrolAccountBreakdownStrip items={row.account_breakdown} />
                      )}

                      {historyOpen && row.bars.length > 0 && (
                        <PatrolHistorySection
                          bars={row.bars}
                          onOpenDetail={id => setDetailTarget({id, siteKey: row.site_key})}
                        />
                      )}
                    </div>
                  );
                })
              )}
            </section>

            <PatrolRunDetailDialog
              runID={detailTarget?.id}
              siteKey={detailTarget?.siteKey}
              onClose={() => setDetailTarget(undefined)}
            />
          </Stack>
        );
      }}
    </Resource>
  );
}
