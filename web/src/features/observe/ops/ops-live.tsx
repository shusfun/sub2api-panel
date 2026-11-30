import {useMemo, useState} from "react";
import {Bell} from "lucide-react";
import type {z} from "zod";
import {compact, count, date, durationText, smartMoney, uptimeText} from "@/lib/format";
import type {adminOverview, opsAlertEventSchema, opsConcurrencySchema, opsOverviewSchema} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Badge, Button, DataTable, EmptyState, EntityLink, InlineStack, KpiStrip, MeterBar, MetricTrend,
  Panel, PlatformBadge, RankedBarList, SegmentBar, Segmented, Stack, Status, StatusDot, Verdict,
  useChartPalette, type HeroChartTab,
} from "@/ui";

type ThroughputMetric = "requests" | "qps" | "tps";
type ConcurrencyView = "groups" | "accounts" | "users";

function pad2(n: number) {
  return n < 10 ? "0" + n : String(n);
}

function formatOpsBucket(iso: string, showDate: boolean) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso.slice(11, 16) || iso.slice(5, 16);
  const hhmm = `${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
  return showDate ? `${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${hhmm}` : hhmm;
}

function formatRateTick(val: number) {
  if (!Number.isFinite(val)) return "0";
  if (val === 0) return "0";
  if (Math.abs(val) < 1) return val.toFixed(2);
  if (Math.abs(val) < 10) return val.toFixed(1);
  return compact.format(val);
}

function inferBucketSeconds(points: readonly {bucket_start: string}[], timeRange: string) {
  if (points.length >= 2) {
    const a = Date.parse(points[0].bucket_start);
    const b = Date.parse(points[1].bucket_start);
    if (Number.isFinite(a) && Number.isFinite(b) && b > a) return (b - a) / 1000;
  }
  return timeRange === "6h" || timeRange === "24h" ? 300 : 60;
}

export function OpsLiveOverview({
  conc,
  dash,
  ops,
  timeRange,
  firingEvents,
  badAccounts,
  onOpenTab,
  onInspectStatus,
}: {
  conc?: z.infer<typeof opsConcurrencySchema>;
  dash?: z.infer<typeof adminOverview>;
  ops?: z.infer<typeof opsOverviewSchema>;
  timeRange: string;
  firingEvents: readonly z.infer<typeof opsAlertEventSchema>[];
  badAccounts: number;
  onOpenTab: (tab: "live" | "errors" | "alerts") => void;
  onInspectStatus: (statusCode: number) => void;
}) {
  const palette = useChartPalette();
  const [tpMetric, setTpMetric] = useState<ThroughputMetric>("requests");
  const [concView, setConcView] = useState<ConcurrencyView>("groups");

  const firingCount = firingEvents.length;
  const totalInUse = (conc?.platforms ?? []).reduce((s, p) => s + p.current_in_use, 0);
  const totalCapacity = (conc?.platforms ?? []).reduce((s, p) => s + p.max_capacity, 0);
  const totalWaiting = (conc?.platforms ?? []).reduce((s, p) => s + p.waiting_in_queue, 0);

  const sla = useMemo(() => {
    const raw = ops?.overview.sla;
    if (raw === undefined) return undefined;
    if (raw > 0 && raw <= 1 && ops && (ops.overview.request_count_total === 0 || (ops.overview.success_count > 0 && ops.overview.success_count / ops.overview.request_count_total > 0.02))) {
      return raw * 100;
    }
    return raw;
  }, [ops]);

  const uptime = dash?.traffic && dash.traffic.uptime > 0 ? uptimeText(dash.traffic.uptime) : "";
  const attention = [
    firingCount > 0 ? `${firingCount} 条告警正在触发` : "",
    badAccounts > 0 ? `${badAccounts} 个上游账号异常或限流` : "",
    totalWaiting > 0 ? `${totalWaiting} 个请求在排队` : "",
    sla !== undefined && sla < 99 ? `成功率降到 ${sla.toFixed(1)}%` : "",
  ].filter(Boolean);

  const heroTabs = useMemo<HeroChartTab[]>(() => {
    const pts = ops?.throughput_points ?? [];
    const errPts = ops?.error_points ?? [];
    const showDate = timeRange === "24h";
    const timeLabels = pts.map(p => formatOpsBucket(p.bucket_start, showDate));
    const bucketSec = inferBucketSeconds(pts, timeRange);
    const buckets = ops?.latency_buckets ?? [];

    const throughputSeries = tpMetric === "requests"
      ? {name: "请求数", values: pts.map(p => p.request_count), color: palette.c1, kind: "area" as const}
      : tpMetric === "tps"
        ? {name: "TPS (Tok/s)", values: pts.map(p => p.tps), color: palette.c3, kind: "area" as const}
        : {name: "精确 QPS", values: pts.map(p => (p.request_count > 0 && bucketSec > 0 ? Number((p.request_count / bucketSec).toFixed(3)) : p.qps)), color: palette.c1, kind: "area" as const};

    const durationMeta = ops?.overview.duration;
    const ttftMeta = ops?.overview.ttft;
    const latencyHintParts = [
      durationMeta?.p50_ms != null ? `P50 ${durationText(durationMeta.p50_ms)}` : "",
      durationMeta?.p95_ms != null ? `P95 ${durationText(durationMeta.p95_ms)}` : "",
      ttftMeta?.p50_ms != null ? `TTFT P50 ${durationText(ttftMeta.p50_ms)}` : "",
    ].filter(Boolean);

    return [
      {
        id: "throughput",
        label: tpMetric === "requests" ? "实时吞吐（请求数 / 桶）" : tpMetric === "tps" ? "实时吞吐 TPS" : "实时吞吐 QPS",
        value: conc ? `${conc.qps.current.toFixed(2)} req/s` : ops ? `${ops.overview.qps.current.toFixed(2)} req/s` : null,
        hint: conc ? `峰值 ${conc.qps.peak.toFixed(2)} · TPS ${compact.format(conc.tps.current)}` : undefined,
        accent: palette.c1,
        categories: timeLabels,
        format: tpMetric === "requests" ? v => count.format(Math.round(v)) : tpMetric === "tps" ? v => compact.format(v) : formatRateTick,
        integerYAxis: tpMetric === "requests",
        series: [throughputSeries],
      },
      {
        id: "sla",
        label: "错误与限流",
        value: ops ? count.format(ops.overview.error_count_total) : null,
        hint: ops ? `上游 429×${ops.overview.upstream_429_count} · 529×${ops.overview.upstream_529_count}` : undefined,
        accent: sla !== undefined && sla < 98 ? palette.c6 : palette.c4,
        categories: errPts.map(p => formatOpsBucket(p.bucket_start, showDate)),
        format: v => `${Math.round(v)}`,
        integerYAxis: true,
        series: [
          {name: "上游 429 限流", values: errPts.map(p => p.upstream_429_count), color: palette.c5, kind: "bar"},
          {name: "SLA 故障", values: errPts.map(p => p.error_count_sla), color: palette.c6, kind: "bar"},
        ],
      },
      {
        id: "latency",
        label: latencyHintParts.length ? `响应延迟分布（${latencyHintParts.join(" · ")}）` : "响应延迟分布",
        value: durationMeta?.avg_ms != null ? durationText(durationMeta.avg_ms) : null,
        accent: palette.c3,
        categories: buckets.map(b => b.range),
        format: v => count.format(Math.round(v)),
        xAxisInterval: 0,
        integerYAxis: true,
        series: [{name: "请求分布", values: buckets.map(b => b.count), color: palette.c3, kind: "bar"}],
      },
      {
        id: "concurrency",
        label: "并发与排队",
        value: conc?.enabled ? count.format(totalInUse) : null,
        categories: (conc?.platforms ?? []).map(item => item.platform),
        format: v => count.format(Math.round(v)),
        integerYAxis: true,
        xAxisInterval: 0,
        series: [
          {name: "并发占用", values: (conc?.platforms ?? []).map(item => conc?.enabled ? item.current_in_use : null), color: palette.c1, kind: "bar"},
          {name: "排队", values: (conc?.platforms ?? []).map(item => conc?.enabled ? item.waiting_in_queue : null), color: palette.c5, kind: "bar"},
        ],
      },
    ];
  }, [conc, dash, ops, palette, sla, timeRange, totalInUse, tpMetric]);

  const sys = ops?.overview.system_metrics;
  const healthScore = ops?.overview.health_score;
  const hasSystemBar = Boolean(sys || healthScore != null);
  const durationMeta = ops?.overview.duration;
  const ttftMeta = ops?.overview.ttft;
  const latencyDelta = [
    durationMeta?.p95_ms != null ? `P95 ${durationText(durationMeta.p95_ms)}` : "",
    ttftMeta?.p50_ms != null ? `TTFT ${durationText(ttftMeta.p50_ms)}` : "",
  ].filter(Boolean).join(" · ") || undefined;

  const errorDist = ops?.error_distribution ?? [];
  const latestAlert = firingEvents[0];

  return (
    <>
      <Verdict
        tone={!ops ? "info" : firingCount > 0 || (sla !== undefined && sla < 95) ? "bad" : attention.length ? "warn" : "ok"}
        title={!ops ? "正在读取运行状态" : attention.length ? `${attention.length} 项需要处理` : "运行正常"}
        detail={
          latestAlert
            ? `${attention.join(" · ")} · 最新告警：${latestAlert.title || `规则 #${latestAlert.rule_id}`}（${date(latestAlert.fired_at)}）`
            : attention.length ? attention.join(" · ") : uptime ? `已连续运行 ${uptime}` : undefined
        }
        actions={
          <>
            {firingCount > 0 && <Button size="sm" variant="outline" onClick={() => onOpenTab("alerts")}><Bell aria-hidden />查看告警 ({firingCount})</Button>}
            {badAccounts > 0 && <Button size="sm" variant="outline" onClick={() => navigateTo("accounts", {status: "error"})}>处理异常账号</Button>}
            {ops && ops.overview.error_count_total > 0 && <Button size="sm" variant="ghost" onClick={() => onOpenTab("errors")}>排查报错</Button>}
          </>
        }
      />

      <KpiStrip
        items={[
          {
            id: "qps",
            label: "当前吞吐 req/s",
            value: conc ? conc.qps.current.toFixed(2) : ops ? ops.overview.qps.current.toFixed(2) : "—",
            delta: conc ? `峰值 ${conc.qps.peak.toFixed(2)} · ${compact.format(conc.tps.current)} Tok/s` : undefined,
            spark: (ops?.throughput_points ?? []).map(p => p.request_count),
          },
          {
            id: "sla",
            label: "成功率",
            value: sla !== undefined ? `${sla.toFixed(sla >= 99.95 ? 0 : 1)}%` : "—",
            delta: ops ? `${count.format(ops.overview.error_count_total)} 次报错 · 429×${ops.overview.upstream_429_count}` : undefined,
            tone: sla === undefined ? "neutral" : sla < 95 ? "bad" : sla < 99 ? "warn" : "ok",
            spark: (ops?.error_points ?? []).map(p => p.error_count_sla + p.upstream_429_count),
            onClick: () => onOpenTab("errors"),
            actionLabel: "查看报错",
          },
          {
            id: "latency",
            label: "平均响应",
            value: durationMeta?.avg_ms != null ? durationText(durationMeta.avg_ms) : "—",
            delta: latencyDelta,
            tone: "cyan",
          },
          ...(conc && !conc.enabled ? [] : [
            {
              id: "conc",
              label: "并发占用",
              value: conc?.enabled ? `${count.format(totalInUse)}${totalCapacity > 0 ? ` / ${compact.format(totalCapacity)}` : ""}` : "—",
              delta: conc?.enabled ? (totalWaiting > 0 ? `${totalWaiting} 个请求排队中` : "无排队") : undefined,
              tone: totalWaiting > 0 ? "warn" as const : "neutral" as const,
            },
          ]),
        ]}
      />

      {hasSystemBar && (
        <Panel title="网关实例与运行时健康">
          <InlineStack wrap>
            {healthScore != null && (
              <Badge variant="soft" tone={healthScore >= 90 ? "ok" : healthScore >= 70 ? "warn" : "bad"}>
                健康分 {Math.round(healthScore)}
              </Badge>
            )}
            {sys?.db_ok != null && (
              <InlineStack density="compact" className="text-fine">
                <StatusDot tone={sys.db_ok ? "ok" : "bad"} />DB {sys.db_ok ? "正常" : "异常"}
              </InlineStack>
            )}
            {sys?.redis_ok != null && (
              <InlineStack density="compact" className="text-fine">
                <StatusDot tone={sys.redis_ok ? "ok" : "bad"} />Redis {sys.redis_ok ? "正常" : "异常"}
              </InlineStack>
            )}
            {sys?.cpu_usage_percent != null && <span className="text-fine muted weir-digits whitespace-nowrap">CPU {sys.cpu_usage_percent.toFixed(1)}%</span>}
            {sys?.memory_used_mb != null && (
              <span className="text-fine muted weir-digits whitespace-nowrap">
                内存 {Math.round(sys.memory_used_mb)} MB{sys.memory_usage_percent != null ? ` (${sys.memory_usage_percent.toFixed(0)}%)` : ""}
              </span>
            )}
            {sys?.goroutine_count != null && <span className="text-fine muted weir-digits whitespace-nowrap">Goroutine {count.format(sys.goroutine_count)}</span>}
            {sys?.account_switch_count != null && <span className="text-fine muted weir-digits whitespace-nowrap">切号 {count.format(sys.account_switch_count)} 次</span>}
          </InlineStack>
        </Panel>
      )}

      <div className="split-grid-2">
        {heroTabs
          .filter(chart => chart.id !== "concurrency" || (conc?.platforms?.length ?? 0) > 1)
          .map(chart => (
            <MetricTrend
              key={chart.id}
              metric={chart}
              primary={chart.id === "throughput"}
              hideValue
              switchable={chart.id !== "latency" && chart.id !== "concurrency"}
              extra={chart.id === "throughput" ? (
                <Segmented
                  label="吞吐口径"
                  value={tpMetric}
                  options={[["requests", "请求数"], ["qps", "QPS"], ["tps", "TPS"]] as const}
                  onChange={setTpMetric}
                />
              ) : undefined}
            />
          ))}
      </div>

      {errorDist.length > 0 && (
        <Panel
          title="错误状态码分布"
          subtitle="点击任意状态码直接切到故障处置并筛选"
          actions={<Button size="xs" variant="ghost" onClick={() => onOpenTab("errors")}>进入故障处置 →</Button>}
        >
          <RankedBarList
            items={errorDist.map(item => ({
              id: `http-${item.status_code}`,
              label: `HTTP ${item.status_code}`,
              sub: `SLA ${count.format(item.sla)} · 限流 ${count.format(item.business_limited)}`,
              value: item.total,
              formatted: `${count.format(item.total)} 次`,
              color: item.status_code >= 500 ? palette.c6 : item.status_code === 429 ? palette.c5 : palette.c3,
              onClick: () => onInspectStatus(item.status_code),
            }))}
          />
        </Panel>
      )}

      <div className="split-grid-2">
        <Panel
          title="实时并发与健康水位"
          padded={false}
          actions={
            <InlineStack density="compact">
              <Segmented
                label="并发维度"
                value={concView}
                options={[["groups", "分组"], ["accounts", "账号"], ["users", "用户"]] as const}
                onChange={setConcView}
              />
              <Button size="xs" variant="ghost" onClick={() => navigateTo("accounts")}>查看号池 →</Button>
            </InlineStack>
          }
        >
          {concView === "groups" && (
            <DataTable
              label="分组实时水位"
              rows={(conc?.groups ?? []).slice(0, 8)}
              rowID={row => row.group_id}
              onRowClick={row => navigateTo("groups", {inspect: row.group_id})}
              empty={<EmptyState title="暂无活跃分组负载" />}
              columns={[
                {
                  id: "group",
                  title: "调度分组",
                  render: row => (
                    <Stack>
                      <EntityLink kind="group" id={row.group_id} label={row.group_name || `#${row.group_id}`} />
                      <PlatformBadge platform={row.platform} />
                    </Stack>
                  ),
                },
                {
                  id: "conc",
                  title: "并发占用",
                  render: row => (
                    <MeterBar size="sm" value={row.max_capacity > 0 ? (row.current_in_use / row.max_capacity) * 100 : 0} label={`${row.current_in_use}/${row.max_capacity || "∞"}`} />
                  ),
                },
                {
                  id: "accounts",
                  title: "可用 / 限流 / 异常",
                  render: row => (
                    <SegmentBar
                      compact
                      segments={[
                        {label: "可用", value: row.available_count, tone: "ok"},
                        {label: "限流", value: row.rate_limit_count, tone: "warn"},
                        {label: "异常", value: row.error_count, tone: "bad"},
                      ]}
                    />
                  ),
                },
              ]}
            />
          )}
          {concView === "accounts" && (
            <DataTable
              label="账号实时水位"
              rows={(conc?.accounts ?? []).slice(0, 8)}
              rowID={row => row.account_id}
              onRowClick={row => navigateTo("accounts", {detail: row.account_id})}
              empty={<EmptyState title="暂无账号实时并发数据" />}
              columns={[
                {
                  id: "account",
                  title: "上游账号",
                  render: row => (
                    <Stack>
                      <EntityLink kind="account" id={row.account_id} label={row.account_name || `#${row.account_id}`} />
                      <PlatformBadge platform={row.platform} />
                    </Stack>
                  ),
                },
                {
                  id: "conc",
                  title: "并发",
                  render: row => (
                    <MeterBar size="sm" value={row.max_capacity > 0 ? (row.current_in_use / row.max_capacity) * 100 : 0} label={`${row.current_in_use}/${row.max_capacity || "∞"}`} />
                  ),
                },
                {
                  id: "status",
                  title: "状态",
                  align: "center",
                  render: row => <Status value={row.has_error ? "error" : row.is_rate_limited || row.is_overloaded ? "warning" : row.status || "active"} />,
                },
              ]}
            />
          )}
          {concView === "users" && (
            <DataTable
              label="用户实时并发"
              rows={(conc?.users ?? []).slice(0, 8)}
              rowID={row => row.user_id}
              onRowClick={row => navigateTo("users", {inspect: row.user_id})}
              empty={<EmptyState title="当前暂无活跃并发用户" />}
              columns={[
                {
                  id: "user",
                  title: "用户",
                  render: row => <EntityLink kind="user" id={row.user_id} label={row.user_email || row.username || `#${row.user_id}`} />,
                },
                {
                  id: "conc",
                  title: "并发占用",
                  render: row => (
                    <MeterBar size="sm" value={row.max_capacity > 0 ? (row.current_in_use / row.max_capacity) * 100 : 0} label={`${row.current_in_use}/${row.max_capacity || "∞"}`} />
                  ),
                },
                {
                  id: "queue",
                  title: "排队",
                  align: "number",
                  render: row => count.format(row.waiting_in_queue),
                },
              ]}
            />
          )}
        </Panel>

        <Panel
          title="近 7 天消费排行（分组与用户）"
          actions={<Button size="xs" variant="ghost" onClick={() => navigateTo("usage")}>完整账单分析 →</Button>}
        >
          <Stack>
            {(dash?.top_groups ?? []).length > 0 && (
              <RankedBarList
                items={(dash?.top_groups ?? []).slice(0, 4).map(g => ({
                  id: `grp-${g.group_id}`,
                  label: g.group_name,
                  sub: `${count.format(g.requests)} 次`,
                  value: g.actual_cost,
                  formatted: smartMoney(g.actual_cost),
                  color: palette.c1,
                  onClick: () => navigateTo("usage", {group: g.group_id}),
                }))}
              />
            )}
            <RankedBarList
              emptyTitle="近 7 天暂无消费记录"
              items={(dash?.top_users ?? []).slice(0, 5).map(u => ({
                id: `usr-${u.user_id}`,
                label: u.email,
                sub: `${compact.format(u.tokens)} Tok`,
                value: u.actual_cost,
                formatted: smartMoney(u.actual_cost),
                color: palette.c3,
                onClick: () => navigateTo("users", {inspect: u.user_id}),
              }))}
            />
          </Stack>
        </Panel>
      </div>
    </>
  );
}
