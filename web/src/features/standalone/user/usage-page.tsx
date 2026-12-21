import {useMemo, useState} from "react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {fromMicros, moneyMicros} from "@/lib/money";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {
  userGroupsListSchema,
  userKeyPageSchema,
  userUsageLogSchema,
  userUsageStatsSchema,
  userUsageTrendSchema,
  type UserUsageLog,
} from "@/schemas/user";
import {
  AreaTrend,
  DateRange,
  EmptyState,
  FilterBar,
  FilterSlot,
  Input,
  InsetGroup,
  InsetRow,
  KpiStrip,
  MiniBars,
  Overlay,
  RemoteTable,
  Resource,
  Select,
  Stack,
  type Column,
  type KpiItem,
} from "@/ui";
import {
  buildUsageQuery,
  formatUserCount,
  localIsoDate,
} from "./logic";

export function StandaloneUserUsagePage() {
  const [draftStart, setDraftStart] = useState(() => localIsoDate(-6));
  const [draftEnd, setDraftEnd] = useState(() => localIsoDate(0));
  const [appliedStart, setAppliedStart] = useState(() => localIsoDate(-6));
  const [appliedEnd, setAppliedEnd] = useState(() => localIsoDate(0));
  const [apiKeyId, setApiKeyId] = useState("");
  const [groupId, setGroupId] = useState("");
  const [modelInput, setModelInput] = useState("");
  const [selectedLog, setSelectedLog] = useState<UserUsageLog>();
  const debouncedModel = useDebouncedValue(modelInput, 260);

  const keysState = useResource(
    () => api("/user/keys?page_size=100", userKeyPageSchema),
    "standalone-user-keys-filter",
  );
  const groupsState = useResource(
    () => api("/user/groups", userGroupsListSchema),
    "standalone-user-groups",
  );

  const filterQuery = useMemo(
    () => buildUsageQuery({
      startDate: appliedStart,
      endDate: appliedEnd,
      apiKeyId,
      groupId,
      model: debouncedModel,
    }),
    [appliedStart, appliedEnd, apiKeyId, groupId, debouncedModel],
  );

  const listPath = useMemo(
    () => `/user/usage${buildUsageQuery({
      startDate: appliedStart,
      endDate: appliedEnd,
      apiKeyId,
      groupId,
      model: debouncedModel,
      pageSize: 20,
    })}`,
    [appliedStart, appliedEnd, apiKeyId, groupId, debouncedModel],
  );

  const trendQuery = useMemo(
    () => buildUsageQuery({
      startDate: appliedStart,
      endDate: appliedEnd,
      apiKeyId,
      groupId,
      model: debouncedModel,
      granularity: "day",
    }),
    [appliedStart, appliedEnd, apiKeyId, groupId, debouncedModel],
  );

  const statsState = useResource(
    () => api(`/user/usage/stats${filterQuery}`, userUsageStatsSchema),
    `standalone-user-usage-stats:${filterQuery}`,
  );
  const trendState = useResource(
    () => api(`/user/usage/trend${trendQuery}`, userUsageTrendSchema),
    `standalone-user-usage-trend:${trendQuery}`,
  );

  const columns = useMemo<Column<UserUsageLog>[]>(() => [
    {
      id: "model",
      title: "模型",
      width: "primary",
      render: row => <span className="fleet-cell-name">{row.model || "未知"}</span>,
    },
    {
      id: "api_key",
      title: "密钥",
      width: "short",
      render: row => row.api_key?.name ?? "—",
    },
    {
      id: "group",
      title: "分组",
      width: "short",
      hideWhenNarrow: true,
      render: row => row.group?.name ?? "—",
    },
    {
      id: "tokens",
      title: "输入 / 输出 Token",
      width: "number",
      render: row => `${formatUserCount(row.input_tokens)} / ${formatUserCount(row.output_tokens)}`,
    },
    {
      id: "actual_cost",
      title: "实扣费用",
      width: "number",
      render: row => moneyMicros(row.actual_cost_micros),
    },
    {
      id: "duration_ms",
      title: "耗时",
      width: "number",
      hideWhenCompact: true,
      render: row => row.duration_ms !== null ? `${formatUserCount(row.duration_ms)} ms` : "未知",
    },
    {
      id: "created_at",
      title: "时间",
      width: "time",
      render: row => date(row.created_at),
    },
  ], []);

  const kpiItems: KpiItem[] = [
    {
      id: "requests",
      label: "请求总数",
      value: statsState?.value ? formatUserCount(statsState.value.total_requests) : "未知",
    },
    {
      id: "tokens",
      label: "总 Token",
      value: statsState?.value ? formatUserCount(statsState.value.total_tokens) : "未知",
      delta: statsState?.value
        ? `缓存命中 ${formatUserCount(statsState.value.total_cache_read_tokens)}`
        : undefined,
    },
    {
      id: "actual-cost",
      label: "实扣总额",
      value: statsState?.value ? moneyMicros(statsState.value.total_actual_cost_micros) : "未知",
      delta: statsState?.value ? `原价 ${moneyMicros(statsState.value.total_cost_micros)}` : undefined,
      tone: "accent",
    },
    {
      id: "avg-duration",
      label: "平均耗时",
      value: !statsState?.value ? "未知" : statsState.value.total_requests === 0 ? "—" : `${Math.round(statsState.value.average_duration_ms)} ms`,
    },
  ];

  const trendPoints = trendState?.value?.trend ?? [];

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>用量明细</h1>
          <p className="fleet-page-summary">
            按时间区间、密钥、分组和模型筛选统计消耗与逐笔调用明细。
          </p>
        </div>
      </header>

      <FilterBar>
        <DateRange
          start={draftStart}
          end={draftEnd}
          onChange={({start, end}) => {
            setDraftStart(start);
            setDraftEnd(end);
          }}
          onApply={() => {
            setAppliedStart(draftStart);
            setAppliedEnd(draftEnd);
          }}
        />
        <FilterSlot>
          <Select
            aria-label="筛选密钥"
            value={apiKeyId}
            onChange={e => setApiKeyId(e.currentTarget.value)}
          >
            <option value="">全部密钥</option>
            {(keysState?.value?.items ?? []).map(item => (
              <option key={item.id} value={item.id}>{item.name}</option>
            ))}
          </Select>
        </FilterSlot>
        <FilterSlot>
          <Select
            aria-label="筛选分组"
            value={groupId}
            onChange={e => setGroupId(e.currentTarget.value)}
          >
            <option value="">全部分组</option>
            {(groupsState?.value?.items ?? []).map(group => (
              <option key={group.id} value={group.id}>{group.name}</option>
            ))}
          </Select>
        </FilterSlot>
        <FilterSlot>
          <Input
            aria-label="筛选模型"
            value={modelInput}
            onChange={e => setModelInput(e.currentTarget.value)}
            placeholder="模型名称…"
          />
        </FilterSlot>
      </FilterBar>

      <KpiStrip items={kpiItems} />

      <section className="fleet-card fleet-card-pad" aria-label="区间趋势图">
        <div className="fleet-sec-head">
          <h2>消耗与请求趋势</h2>
          <span className="fleet-sec-hint">{appliedStart} 至 {appliedEnd}</span>
        </div>
        <Resource state={trendState}>
          {() => (
            <Stack>
              <AreaTrend
                primary={trendPoints.map(p => fromMicros(p.actual_cost_micros) ?? 0)}
                secondary={trendPoints.map(p => fromMicros(p.cost_micros) ?? 0)}
                height={85}
                ariaLabel="区间费用趋势"
              />
              <MiniBars
                values={trendPoints.map(p => p.requests)}
                height={55}
                emptyText="当前筛选区间暂无请求"
                ariaLabel="区间请求柱状图"
              />
            </Stack>
          )}
        </Resource>
      </section>

      <section className="fleet-card" aria-label="调用明细表">
        <RemoteTable
          path={listPath}
          schema={userUsageLogSchema}
          columns={columns}
          rowID={row => row.id}
          onRowClick={row => setSelectedLog(row)}
          label="用量明细"
          empty={<EmptyState title="暂无用量记录" description="请尝试调整时间区间或筛选条件。" />}
        />
      </section>

      {selectedLog && (
        <Overlay
          open
          title="调用详情"
          onClose={() => setSelectedLog(undefined)}
        >
          <InsetGroup title="请求摘要">
            <InsetRow label="请求 ID"><span className="code-mono">{selectedLog.request_id || "—"}</span></InsetRow>
            <InsetRow label="模型"><span className="code-mono">{selectedLog.model || "未知"}</span></InsetRow>
            {selectedLog.response_model && selectedLog.response_model !== selectedLog.model && (
              <InsetRow label="实际响应模型"><span className="code-mono">{selectedLog.response_model}</span></InsetRow>
            )}
            <InsetRow label="密钥">{selectedLog.api_key?.name ?? "—"}</InsetRow>
            <InsetRow label="分组">{selectedLog.group?.name ?? "—"}</InsetRow>
            <InsetRow label="输入 / 输出 Token">{`${formatUserCount(selectedLog.input_tokens)} / ${formatUserCount(selectedLog.output_tokens)}`}</InsetRow>
            <InsetRow label="实扣费用">{moneyMicros(selectedLog.actual_cost_micros)}</InsetRow>
            <InsetRow label="耗时">{selectedLog.duration_ms !== null ? `${formatUserCount(selectedLog.duration_ms)} ms` : "未知"}</InsetRow>
            <InsetRow label="时间">{date(selectedLog.created_at)}</InsetRow>
          </InsetGroup>
        </Overlay>
      )}
    </div>
  );
}
