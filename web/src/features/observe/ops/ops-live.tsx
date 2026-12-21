import {useMemo, useState} from "react";
import {Bell} from "lucide-react";
import type {z} from "zod";
import {api} from "@/lib/http";
import {compact, count, date, durationText, relativeUntil, uptimeText} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useResource} from "@/lib/requests";
import {opsTokenStatsSchema, type adminOverview, type opsAlertEventSchema, type opsConcurrencySchema, type opsOverviewSchema} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Badge, Button, DataTable, EmptyState, EntityLink, InlineStack, KpiStrip, MeterBar, MetricTrend,
  Panel, PlatformBadge, RankedBarList, Resource, SegmentBar, Segmented, Stack, Status, StatusBanner, StatusDot,
  useChartPalette, useSiteKey, withSiteKey, type HeroChartTab,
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
  if (!Number.isFinite(val) || val === 0) return "0";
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

function formatRemainingSec(sec?: number) {
  if (!sec || sec <= 0) return "";
  if (sec < 60) return `${Math.round(sec)} 秒`;
  const mins = Math.floor(sec / 60);
  const rem = Math.round(sec % 60);
  if (mins < 60) return rem > 0 ? `${mins} 分 ${rem} 秒` : `${mins} 分钟`;
  const hours = Math.floor(mins / 60);
  return `${hours} 小时 ${mins % 60} 分`;
}

export function OpsLiveOverview({
  siteKey: siteKeyProp,
  conc,
  dash,
  ops,
  timeRange,
  firingEvents,
  badAccounts,
  onOpenTab,
  onInspectStatus,
}: {
  siteKey?: string;
  conc?: z.infer<typeof opsConcurrencySchema>;
  dash?: z.infer<typeof adminOverview>;
  ops?: z.infer<typeof opsOverviewSchema>;
  timeRange: string;
  firingEvents: readonly z.infer<typeof opsAlertEventSchema>[];
  badAccounts: number;
  onOpenTab: (tab: "live" | "errors" | "alerts" | "logs" | "health") => void;
  onInspectStatus: (statusCode: number) => void;
}) {
  const ambientSiteKey = useSiteKey();
  const siteKey = siteKeyProp ?? ambientSiteKey;
  const palette = useChartPalette();
  const [tpMetric, setTpMetric] = useState<ThroughputMetric>("requests");
  const [concView, setConcView] = useState<ConcurrencyView>("groups");
  const tokenStats = useResource(
    () => api(withSiteKey("/admin/ops/dashboard/openai-token-stats?time_range=1d&top_n=10", siteKey), opsTokenStatsSchema),
    `ops-token-stats:${siteKey}`,
    Boolean(siteKey),
  );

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

  const coreCharts = useMemo<HeroChartTab[]>(() => {
    const pts = ops?.throughput_points ?? [];
    const errPts = ops?.error_points ?? [];
    const showDate = timeRange === "24h";
    const timeLabels = pts.map(p => formatOpsBucket(p.bucket_start, showDate));
    const bucketSec = inferBucketSeconds(pts, timeRange);
    const llmBuckets = ops?.llm_latency_buckets?.length ? ops.llm_latency_buckets : (ops?.latency_buckets ?? []);
    const ttftBuckets = ops?.ttft_buckets ?? [];

    const throughputSeries = tpMetric === "requests"
      ? {name: "请求数", values: pts.map(p => p.request_count), color: palette.c1, kind: "area" as const}
      : tpMetric === "tps"
        ? {name: "TPS (Tok/s)", values: pts.map(p => p.tps), color: palette.c3, kind: "area" as const}
        : {name: "精确 QPS", values: pts.map(p => (p.request_count > 0 && bucketSec > 0 ? Number((p.request_count / bucketSec).toFixed(3)) : p.qps)), color: palette.c1, kind: "area" as const};

    const durationMeta = ops?.overview.duration;
    const ttftMeta = ops?.ttft ?? ops?.overview.ttft;
    const llmHint = [
      durationMeta?.p50_ms != null ? `P50 ${durationText(durationMeta.p50_ms)}` : "",
      durationMeta?.p95_ms != null ? `P95 ${durationText(durationMeta.p95_ms)}` : "",
    ].filter(Boolean).join(" · ");
    const ttftHint = [
      ttftMeta?.p50_ms != null ? `P50 ${durationText(ttftMeta.p50_ms)}` : "",
      ttftMeta?.p95_ms != null ? `P95 ${durationText(ttftMeta.p95_ms)}` : "",
      ttftMeta?.p99_ms != null ? `P99 ${durationText(ttftMeta.p99_ms)}` : "",
    ].filter(Boolean).join(" · ");

    return [
      {
        id: "throughput",
        label: tpMetric === "requests" ? "实时吞吐（请求数 / 桶）" : tpMetric === "tps" ? "实时吞吐 TPS" : "实时吞吐 QPS",
        value: conc ? `${conc.qps.current.toFixed(2)} req/s` : ops ? `${ops.overview.qps.current.toFixed(2)} req/s` : null,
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
        id: "llm-latency",
        label: llmHint ? `LLM 延迟分布（${llmHint}）` : "LLM 延迟分布",
        value: durationMeta?.avg_ms != null ? durationText(durationMeta.avg_ms) : null,
        accent: palette.c3,
        categories: llmBuckets.map(b => b.range),
        format: v => count.format(Math.round(v)),
        xAxisInterval: 0,
        integerYAxis: true,
        series: [{name: "请求分布", values: llmBuckets.map(b => b.count), color: palette.c3, kind: "bar"}],
      },
      {
        id: "ttft",
        label: ttftHint ? `首字 TTFT 分布（${ttftHint}）` : "首字 TTFT 分布",
        value: ttftMeta?.avg_ms != null ? durationText(ttftMeta.avg_ms) : null,
        accent: palette.c2,
        categories: ttftBuckets.map(b => b.range),
        format: v => count.format(Math.round(v)),
        xAxisInterval: 0,
        integerYAxis: true,
        series: [{name: "TTFT 分布", values: ttftBuckets.map(b => b.count), color: palette.c2, kind: "bar"}],
      },
    ];
  }, [conc, ops, palette, sla, timeRange, tpMetric]);

  const platformChart = useMemo<HeroChartTab | undefined>(() => {
    if ((conc?.platforms?.length ?? 0) <= 1) return undefined;
    return {
      id: "concurrency",
      label: "平台并发与排队",
      value: conc?.enabled ? count.format(totalInUse) : null,
      categories: (conc?.platforms ?? []).map(item => item.platform),
      format: v => count.format(Math.round(v)),
      integerYAxis: true,
      xAxisInterval: 0,
      series: [
        {name: "并发占用", values: (conc?.platforms ?? []).map(item => conc?.enabled ? item.current_in_use : null), color: palette.c1, kind: "bar"},
        {name: "排队", values: (conc?.platforms ?? []).map(item => conc?.enabled ? item.waiting_in_queue : null), color: palette.c5, kind: "bar"},
      ],
    };
  }, [conc, palette, totalInUse]);

  const sys = ops?.overview.system_metrics;
  const healthScore = ops?.overview.health_score;
  const durationMeta = ops?.overview.duration;
  const ttftMeta = ops?.ttft ?? ops?.overview.ttft;
  const latencyDelta = [
    durationMeta?.p95_ms != null ? `P95 ${durationText(durationMeta.p95_ms)}` : "",
    ttftMeta?.p50_ms != null ? `TTFT ${durationText(ttftMeta.p50_ms)}` : "",
  ].filter(Boolean).join(" · ") || undefined;

  const errorDist = ops?.error_distribution ?? [];
  const latestAlert = firingEvents[0];

  const runtimeItems = (
    <InlineStack wrap density="compact">
      {latestAlert && (
        <span className="text-fine">最新告警：{latestAlert.title || `规则 ${latestAlert.rule_id}`}（{date(latestAlert.fired_at)}）</span>
      )}
      {attention.length > 0 && <span className="text-fine">{attention.join(" · ")}</span>}
      {!attention.length && uptime && <span className="text-fine">已连续运行 {uptime}</span>}
      {healthScore != null && (
        <Badge variant="soft" tone={healthScore >= 90 ? "ok" : healthScore >= 70 ? "warn" : "bad"}>
          健康分 {Math.round(healthScore)}
        </Badge>
      )}
      {sys?.db_ok != null && (
        <InlineStack density="compact" className="text-fine"><StatusDot tone={sys.db_ok ? "ok" : "bad"} />DB {sys.db_ok ? "正常" : "异常"}</InlineStack>
      )}
      {sys?.redis_ok != null && (
        <InlineStack density="compact" className="text-fine"><StatusDot tone={sys.redis_ok ? "ok" : "bad"} />Redis {sys.redis_ok ? "正常" : "异常"}</InlineStack>
      )}
      {sys?.cpu_usage_percent != null && <span className="text-fine muted weir-digits whitespace-nowrap">CPU {sys.cpu_usage_percent.toFixed(1)}%</span>}
      {sys?.memory_used_mb != null && (
        <span className="text-fine muted weir-digits whitespace-nowrap">
          内存 {Math.round(sys.memory_used_mb)} MB{sys.memory_usage_percent != null ? ` (${sys.memory_usage_percent.toFixed(0)}%)` : ""}
        </span>
      )}
      {sys?.goroutine_count != null && <span className="text-fine muted weir-digits whitespace-nowrap">协程 {count.format(sys.goroutine_count)}</span>}
      {sys?.account_switch_count != null && <span className="text-fine muted weir-digits whitespace-nowrap">切号 {count.format(sys.account_switch_count)} 次</span>}
    </InlineStack>
  );

  return (
    <>
      <StatusBanner
        tone={!ops ? "info" : firingCount > 0 || (sla !== undefined && sla < 95) ? "bad" : attention.length ? "warn" : "ok"}
        title={!ops ? "正在读取运行状态" : attention.length ? `${attention.length} 项需要处理` : "运行正常"}
        subtitle={runtimeItems}
        actions={
          <>
            {firingCount > 0 && <Button size="xs" variant="outline" onClick={() => onOpenTab("alerts")}><Bell aria-hidden />查看告警 ({firingCount})</Button>}
            {badAccounts > 0 && <Button size="xs" variant="outline" onClick={() => navigateTo("accounts", {status: "error"})}>处理异常账号</Button>}
            {ops && ops.overview.error_count_total > 0 && <Button size="xs" variant="ghost" onClick={() => onOpenTab("errors")}>排查报错</Button>}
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
            actionLabel: "排查故障",
          },
          {
            id: "latency",
            label: "平均响应 / 首字",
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

      <div className="split-grid-2">
        {coreCharts.map(chart => (
          <MetricTrend
            key={chart.id}
            metric={chart}
            hideValue
            switchable={chart.id === "throughput" || chart.id === "sla"}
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
            rows={(conc?.groups ?? []).slice(0, 10)}
            rowID={row => row.group_id}
            onRowClick={row => navigateTo("groups", {inspect: row.group_id})}
            empty={<EmptyState title="暂无活跃分组负载" />}
            columns={[
              {
                id: "group",
                title: "调度分组",
                width: "primary",
                grow: true,
                render: row => (
                  <InlineStack density="compact" wrap>
                    <EntityLink kind="group" id={row.group_id} label={row.group_name || `渠道分组 ${row.group_id}`} />
                    <PlatformBadge platform={row.platform} />
                  </InlineStack>
                ),
              },
              {
                id: "conc",
                title: "并发占用",
                width: "meter",
                render: row => (
                  <MeterBar size="sm" value={row.max_capacity > 0 ? (row.current_in_use / row.max_capacity) * 100 : 0} label={`${row.current_in_use}/${row.max_capacity || "∞"}`} />
                ),
              },
              {id: "queue", title: "排队", width: "number", align: "number", render: row => count.format(row.waiting_in_queue)},
              {
                id: "accounts",
                title: "可用 / 限流 / 异常",
                width: "meter",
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
            rows={(conc?.accounts ?? []).slice(0, 12)}
            rowID={row => row.account_id}
            onRowClick={row => navigateTo("accounts", {detail: row.account_id})}
            empty={<EmptyState title="暂无账号实时并发数据" />}
            columns={[
              {
                id: "account",
                title: "上游账号",
                width: "primary",
                grow: true,
                render: row => (
                  <InlineStack density="compact" wrap>
                    <EntityLink kind="account" id={row.account_id} label={row.account_name || `上游账号 ${row.account_id}`} />
                    <PlatformBadge platform={row.platform} />
                    {row.group_name && <span className="muted text-fine">{row.group_name}</span>}
                  </InlineStack>
                ),
              },
              {
                id: "conc",
                title: "并发",
                width: "meter",
                render: row => (
                  <InlineStack density="compact">
                    <MeterBar size="sm" value={row.max_capacity > 0 ? (row.current_in_use / row.max_capacity) * 100 : 0} label={`${row.current_in_use}/${row.max_capacity || "∞"}`} />
                    {row.waiting_in_queue > 0 && <Badge variant="soft" tone="warn">排队 {row.waiting_in_queue}</Badge>}
                  </InlineStack>
                ),
              },
              {
                id: "traffic",
                title: "流量占比",
                width: "number",
                align: "number",
                render: row => <span className="weir-digits">{row.traffic_share_pct != null ? `${row.traffic_share_pct.toFixed(1)}%` : "—"}</span>,
              },
              {
                id: "cooldown",
                title: "限流 / 冷却恢复",
                width: "text",
                render: row => {
                  const rl = formatRemainingSec(row.rate_limit_remaining_sec);
                  const ol = formatRemainingSec(row.overload_remaining_sec);
                  const tempUntil = row.temp_unschedulable_until ? (relativeUntil(row.temp_unschedulable_until) || date(row.temp_unschedulable_until)) : "";
                  if (!rl && !ol && !tempUntil) return <span className="muted text-fine">正常调度</span>;
                  return (
                    <InlineStack density="compact" wrap>
                      {(row.is_rate_limited || rl) && <Badge variant="soft" tone="warn">限流{rl ? ` ${rl}` : ""}</Badge>}
                      {(row.is_overloaded || ol) && <Badge variant="soft" tone="warn">过载{ol ? ` ${ol}` : ""}</Badge>}
                      {tempUntil && <Badge variant="soft" tone="bad">暂不可调度 {tempUntil}</Badge>}
                    </InlineStack>
                  );
                },
              },
              {
                id: "status",
                title: "状态",
                width: "status",
                align: "center",
                render: row => <Status value={row.has_error ? "error" : row.is_rate_limited || row.is_overloaded ? "warning" : row.status || "active"} />,
              },
            ]}
          />
        )}
        {concView === "users" && (
          <DataTable
            label="用户实时并发"
            rows={(conc?.users ?? []).slice(0, 10)}
            rowID={row => row.user_id}
            onRowClick={row => navigateTo("users", siteKey ? {site: siteKey} : undefined)}
            empty={<EmptyState title="当前暂无活跃并发用户" />}
            columns={[
              {
                id: "user",
                title: "用户",
                width: "primary",
                grow: true,
                render: row => <EntityLink kind="user" id={row.user_id} label={row.user_email || row.username || `用户 ${row.user_id}`} />,
              },
              {
                id: "conc",
                title: "并发占用",
                width: "meter",
                render: row => (
                  <MeterBar size="sm" value={row.max_capacity > 0 ? (row.current_in_use / row.max_capacity) * 100 : 0} label={`${row.current_in_use}/${row.max_capacity || "∞"}`} />
                ),
              },
              {id: "queue", title: "排队", width: "number", align: "number", render: row => count.format(row.waiting_in_queue)},
            ]}
          />
        )}
      </Panel>

      <div className="split-grid-2">
        {errorDist.length > 0 && (
          <Panel
            title="错误状态码分布"
            subtitle="点击状态码切到故障处置并筛选"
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

        {platformChart && <MetricTrend metric={platformChart} hideValue switchable={false} />}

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
                  value: g.actual_cost_micros,
                  formatted: moneyMicros(g.actual_cost_micros),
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
                value: u.actual_cost_micros,
                formatted: moneyMicros(u.actual_cost_micros),
                color: palette.c3,
                onClick: () => navigateTo("users", siteKey ? {site: siteKey} : undefined),
              }))}
            />
          </Stack>
        </Panel>
      </div>

      {siteKey && (
        <Panel title="模型 Token 吞吐效率（近 24 小时）" padded={false}>
          <Resource state={tokenStats}>
            {stats => (
              <DataTable
                label="模型 Token 效率"
                rows={stats.items}
                rowID={row => row.model}
                empty={<EmptyState title="暂无模型 Token 统计" />}
                columns={[
                  {id: "model", title: "模型", width: "primary", grow: true, render: row => <span className="code-mono">{row.model}</span>},
                  {id: "reqs", title: "请求数", width: "number", align: "number", render: row => <span className="weir-digits">{count.format(row.request_count)}</span>},
                  {id: "tps", title: "均速 (Tok/s)", width: "number", align: "number", render: row => <span className="weir-digits">{row.avg_tokens_per_sec != null ? row.avg_tokens_per_sec.toFixed(1) : "—"}</span>},
                  {id: "ttft", title: "平均首字", width: "number", align: "number", render: row => <span className="weir-digits">{row.avg_first_token_ms != null ? durationText(row.avg_first_token_ms) : "—"}</span>},
                  {id: "dur", title: "平均耗时", width: "number", align: "number", render: row => <span className="weir-digits">{durationText(row.avg_duration_ms)}</span>},
                  {id: "out", title: "输出 Tokens", width: "number", align: "number", render: row => <span className="weir-digits">{compact.format(row.total_output_tokens)}</span>},
                ]}
              />
            )}
          </Resource>
        </Panel>
      )}
    </>
  );
}
