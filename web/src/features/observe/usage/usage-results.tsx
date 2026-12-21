import {useEffect, useId, useMemo, useState} from "react";
import {Download, RefreshCw} from "lucide-react";
import {api, streamUsage, type UsageStreamStatus} from "@/lib/http";
import {compact, count, date, durationText} from "@/lib/format";
import {fromMicros, moneyMicros} from "@/lib/money";
import {useResource} from "@/lib/requests";
import {usageRecord, usageSummary} from "@/schemas";
import {
  Button, ChartSkeleton, EntityLink, Feedback, FilterSlot, InlineStack, ModelSelect,
  Panel, RemoteTable, Resource, SearchSelect, Segmented, StatusDot, modelOptions, type Column,
} from "@/ui";
import {bucketLabel, UsageHeroTrends, UsageModels, UsageUsers} from "./usage-charts";
import type {UsageData, UsageRow} from "./index";

const streamFilterOptions = [
  ["", "全部"],
  ["true", "流式"],
  ["false", "非流式"],
] as const;

function escapeCSV(value: unknown) {
  const s = value == null ? "" : String(value);
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

function exportUsageCSV(rows: UsageRow[]) {
  const headers = ["时间", "模型", "流式", "用户", "分组", "上游账号", "API Key", "输入Token", "输出Token", "缓存读取", "缓存创建", "实际扣费", "耗时(ms)"];
  const lines = [headers.map(escapeCSV).join(",")];
  for (const r of rows) {
    lines.push([
      r.created_at,
      r.model,
      r.stream === true ? "流式" : r.stream === false ? "非流式" : "",
      r.user_email || (r.user_id ? "未知" : ""),
      r.group_name || (r.group_id ? "未知" : ""),
      r.account_name || (r.account_id ? "未知" : ""),
      r.key_name,
      String(r.input_tokens),
      String(r.output_tokens),
      String(r.cache_read_tokens ?? ""),
      String(r.cache_creation_tokens ?? ""),
      String(fromMicros(r.actual_cost_micros) ?? ""),
      String(r.duration_ms ?? ""),
    ].map(escapeCSV).join(","));
  }
  const blob = new Blob(["\ufeff" + lines.join("\n")], {type: "text/csv;charset=utf-8"});
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = `usage-${new Date().toISOString().slice(0, 10)}.csv`;
  a.click();
  URL.revokeObjectURL(url);
}

const liveStatus: Record<UsageStreamStatus, string> = {
  connecting: "连接中",
  live: "实时同步",
  reconnecting: "正在重连",
  paused: "后台已暂停",
  denied: "实时流不可用",
};

export function UsageResults({
  root,
  filter,
  allUsers,
  scoped,
  time,
  model,
  stream,
  inspectedID,
  setTime,
  setModel,
  setStream,
  onBucket,
  onModel,
  onPoint,
  onInspect,
  onRowsLoaded,
  onFilteredKeyName,
  onFilterGroup,
  onFilterAccount,
  onFilterUser,
}: {
  root: string;
  filter: string;
  allUsers: boolean;
  scoped: boolean;
  time: string;
  model: string;
  stream: "" | "true" | "false";
  inspectedID?: number;
  setTime: (value: string) => void;
  setModel: (value: string) => void;
  setStream: (value: "" | "true" | "false") => void;
  onBucket: (value: string) => void;
  onModel: (value: string) => void;
  onPoint: (model: string, bucket: string) => void;
  onInspect: (row: UsageRow) => void;
  onRowsLoaded: (rows: UsageRow[]) => void;
  onFilteredKeyName?: (name: string) => void;
  onFilterGroup: (id: number) => void;
  onFilterAccount: (id: number) => void;
  onFilterUser: (id: number) => void;
}) {
  const group = useId();
  const scopeKey = `${root}|${filter}`;
  const [live, setLive] = useState<{scope: string; data: UsageData}>();
  const [status, setStatus] = useState<UsageStreamStatus>("connecting");
  const [updated, setUpdated] = useState<number>();
  const [revision, refresh] = useState(0);
  const [recordRevision, refreshRecords] = useState(0);
  const [currentRows, setCurrentRows] = useState<UsageRow[]>([]);
  const summaryPath = root + "/summary?" + filter;
  const summary = useResource(() => api(summaryPath, usageSummary), summaryPath, true, revision);

  useEffect(() => {
    const controller = new AbortController();
    void streamUsage(
      root + "/stream?" + filter,
      (value, _, requestID) => {
        if (controller.signal.aborted) return;
        setLive({scope: scopeKey, data: value});
        setUpdated(Date.now());
        refreshRecords(version => version + 1);
        if (requestID) {
          performance.clearMarks("panel-usage-received");
          performance.mark("panel-usage-received", {detail: {requestID}});
        }
      },
      next => { if (!controller.signal.aborted) setStatus(next); },
      controller.signal,
    );
    return () => controller.abort();
  }, [root, filter, revision, scopeKey]);

  const snapshot = live?.scope === scopeKey ? live.data : undefined;
  const data = status === "denied" ? undefined : snapshot ?? summary?.value;
  useEffect(() => {
    if (!data) return;
    onFilteredKeyName?.(data.filtered_key_name ?? "");
  }, [data, onFilteredKeyName]);
  const selected = data?.buckets.find(bucket => bucket.start === time);
  const recordQuery = new URLSearchParams(filter);
  if (selected) recordQuery.set("bucket_start", selected.start);
  if (model) recordQuery.set("model", model);
  if (stream) recordQuery.set("stream", stream);
  const recordPath = root + "?" + recordQuery.toString();

  const hasKeyData = useMemo(() => currentRows.some(r => Boolean(r.key_name)), [currentRows]);
  const hasLatencyData = useMemo(() => currentRows.some(r => r.duration_ms !== null && r.duration_ms !== undefined), [currentRows]);

  const columns = useMemo<Column<UsageRow>[]>(() => {
    const cols: Column<UsageRow>[] = [
      {
        id: "model",
        title: "模型",
        width: "primary",
        render: row => <EntityLink kind="model" id={row.model} label={row.model} onClick={() => onModel(row.model)} />,
      },
      {id: "time", title: "时间", width: "time", render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.created_at)}</span>},
      {
        id: "entities",
        title: "用户 / 分组 / 账号",
        width: "text",
        grow: true,
        render: row => (row.user_id || row.group_id || row.account_id) ? (
          <InlineStack density="compact" wrap>
            {row.user_id && (
              <EntityLink kind="user" id={row.user_id} label={row.user_email || "未知"} onClick={() => onFilterUser(row.user_id!)} />
            )}
            {row.group_id && (
              <EntityLink kind="group" id={row.group_id} label={row.group_name || "未知"} onClick={() => onFilterGroup(row.group_id!)} />
            )}
            {row.account_id && (
              <EntityLink kind="account" id={row.account_id} label={row.account_name || "未知"} onClick={() => onFilterAccount(row.account_id!)} />
            )}
          </InlineStack>
        ) : <span className="muted">—</span>,
      },
    ];
    if (hasKeyData) {
      cols.push({id: "key", title: "API Key", width: "short", render: row => <span className="compact-text" title={row.key_name}>{row.key_name || "—"}</span>});
    }
    cols.push(
      {id: "tokens", title: "输入 / 输出", width: "number", align: "number", render: row => `${count.format(row.input_tokens)} / ${count.format(row.output_tokens)}`},
      {
        id: "cache",
        title: "缓存 读/写",
        width: "number",
        align: "number",
        render: row => `${row.cache_read_tokens === null ? "—" : compact.format(row.cache_read_tokens)} / ${row.cache_creation_tokens === null ? "—" : compact.format(row.cache_creation_tokens)}`,
      },
      {id: "cost", title: "实际扣费", width: "number", align: "number", render: row => moneyMicros(row.actual_cost_micros)},
    );
    if (hasLatencyData) {
      cols.push({id: "latency", title: "耗时", width: "number", align: "number", render: row => durationText(row.duration_ms)});
    }
    return cols;
  }, [hasKeyData, hasLatencyData, onFilterAccount, onFilterGroup, onFilterUser, onModel]);

  return (
    <>
      <div className="usage-section-heading">
        <div className="usage-live" role="status">
          <StatusDot tone={status === "live" ? "ok" : status === "denied" ? "bad" : "warn"} />
          <span>{liveStatus[status]}{updated !== undefined && status !== "denied" && " · " + new Date(updated).toLocaleTimeString("zh-CN")}</span>
          {data && <span className="muted">· {data.timezone}</span>}
        </div>
        <Button variant="ghost" size="icon-sm" title="立即同步" aria-label="刷新用量" onClick={() => refresh(v => v + 1)}><RefreshCw /></Button>
      </div>

      {status === "denied" ? (
        <Feedback tone="error">无法读取当前筛选范围的用量。</Feedback>
      ) : (
        <Resource state={data ? {value: data} : summary} fallback={<ChartSkeleton />}>
          {value => (
            <>
              <UsageHeroTrends totals={value.totals} buckets={value.buckets} hourly={value.granularity === "hour"} group={group} onBucket={onBucket} />
              <UsageModels
                ranking={value.ranking}
                analysis={value.model_series}
                buckets={value.buckets}
                hourly={value.granularity === "hour"}
                group={group}
                onModel={onModel}
                onBucket={onBucket}
                onPoint={onPoint}
              />
              {allUsers && value.user_ranking !== undefined && (
                <UsageUsers ranking={value.user_ranking} rankingTotal={value.user_ranking_total} scoped={scoped} onUser={onFilterUser} />
              )}
              <Panel
                title="逐笔计费明细"
                subtitle={!hasLatencyData && currentRows.length > 0 ? "小时汇总粒度（原始逐笔耗时与未筛选 Key 仅留存在站点本机）" : undefined}
                padded={false}
                actions={
                  <InlineStack wrap>
                    <Segmented
                      label="流式筛选"
                      value={stream}
                      options={streamFilterOptions}
                      onChange={setStream}
                    />
                    <FilterSlot>
                      <SearchSelect
                        label="时间桶"
                        value={selected?.start ?? ""}
                        placeholder="全部时间段"
                        options={value.buckets.map(bucket => ({value: bucket.start, label: bucketLabel(bucket, value.granularity === "hour", true)}))}
                        onChange={setTime}
                      />
                    </FilterSlot>
                    <FilterSlot>
                      <ModelSelect
                        label="模型"
                        value={model}
                        placeholder="全部模型"
                        catalog={{options: modelOptions(value.ranking.map(row => row.model))}}
                        onChange={setModel}
                      />
                    </FilterSlot>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={currentRows.length === 0}
                      onClick={() => exportUsageCSV(currentRows)}
                    >
                      <Download aria-hidden />导出 CSV
                    </Button>
                  </InlineStack>
                }
              >
                <RemoteTable
                  key={recordPath}
                  path={recordPath}
                  schema={usageRecord}
                  columns={columns}
                  rowID={row => row.id}
                  label="逐笔用量"
                  revision={recordRevision + revision}
                  activeRowID={inspectedID}
                  onRowClick={onInspect}
                  onItemsLoaded={rows => { setCurrentRows(rows); onRowsLoaded(rows); }}
                />
              </Panel>
            </>
          )}
        </Resource>
      )}
    </>
  );
}
