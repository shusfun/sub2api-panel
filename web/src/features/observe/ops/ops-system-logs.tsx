import {useMemo, useState} from "react";
import {Trash2} from "lucide-react";
import type {z} from "zod";
import {api} from "@/lib/http";
import {count, date} from "@/lib/format";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {opsDeletedCountSchema, opsSystemLogHealthSchema, opsSystemLogRowSchema} from "@/schemas";
import {usePageAccess} from "@/app/page-access";
import {
  Badge, Button, EllipsisText, FilterBar, FilterSlot, InlineStack, KpiStrip, Panel, PlatformSelect,
  RemoteTable, SearchInput, Select, SiteScopeEmptyState, Stack, StepUpDialog, TraceId, toast,
  withSiteKey, type Column,
} from "@/ui";

type SystemLogRow = z.infer<typeof opsSystemLogRowSchema>;

const levelOptions = [
  ["", "全部级别"],
  ["debug", "调试 (debug)"],
  ["info", "信息 (info)"],
  ["warn", "警告 (warn)"],
  ["error", "错误 (error)"],
] as const;

function levelTone(level: string): "bad" | "warn" | "info" | "neutral" {
  switch (level.toLowerCase()) {
    case "error":
    case "fatal":
      return "bad";
    case "warn":
    case "warning":
      return "warn";
    case "info":
      return "info";
    default:
      return "neutral";
  }
}

const systemLogColumns: Column<SystemLogRow>[] = [
  {
    id: "time",
    title: "时间",
    width: "time",
    render: row => <span className="code-mono whitespace-nowrap weir-digits">{date(row.created_at)}</span>,
  },
  {
    id: "level",
    title: "级别 / 组件",
    width: "status",
    render: row => (
      <InlineStack density="compact">
        <Badge variant="soft" tone={levelTone(row.level)}>{row.level || "info"}</Badge>
        {row.component && <span className="muted text-fine whitespace-nowrap">{row.component}</span>}
      </InlineStack>
    ),
  },
  {
    id: "message",
    title: "脱敏摘要",
    width: "primary",
    grow: true,
    render: row => <EllipsisText className="code-mono text-fine" text={row.message || "—"} />,
  },
  {
    id: "host",
    title: "节点 / 平台",
    width: "text",
    render: row => (
      <InlineStack density="compact">
        {row.host && <span className="code-mono text-fine">{row.host}</span>}
        {row.platform && <Badge variant="soft" tone="neutral">{row.platform}</Badge>}
      </InlineStack>
    ),
  },
  {
    id: "trace",
    title: "请求编号",
    width: "short",
    render: row => <TraceId value={row.request_id} />,
  },
];

export function OpsSystemLogsPanel({
  siteKey,
  timeRange,
  revision,
  onChanged,
}: {
  siteKey: string;
  timeRange: string;
  revision: number;
  onChanged: () => void;
}) {
  const access = usePageAccess("ops", siteKey);
  const canWrite = access.can("write");
  const [level, setLevel] = useState("");
  const [platform, setPlatform] = useState("");
  const [component, setComponent] = useState("");
  const [search, setSearch] = useState("");
  const [cleanupOpen, setCleanupOpen] = useState(false);
  const cleanupAction = useAction();

  const debouncedComponent = useDebouncedValue(component.trim(), 240);
  const debouncedSearch = useDebouncedValue(search.trim(), 240);

  const health = useResource(
    () => api(withSiteKey("/admin/ops/system-logs/health", siteKey), opsSystemLogHealthSchema),
    `ops-sys-log-health:${siteKey}`,
    Boolean(siteKey),
    revision,
  );

  const listPath = useMemo(() => {
    const p = new URLSearchParams({time_range: timeRange});
    if (level) p.set("level", level);
    if (platform) p.set("platform", platform);
    if (debouncedComponent) p.set("component", debouncedComponent);
    if (debouncedSearch) p.set("q", debouncedSearch);
    return withSiteKey(`/admin/ops/system-logs?${p.toString()}`, siteKey);
  }, [debouncedComponent, debouncedSearch, level, platform, siteKey, timeRange]);

  if (!siteKey) {
    return (
      <SiteScopeEmptyState
        feature="系统日志"
        description="系统日志按单站按需直查，原始日志不写入中控台数据库。请在顶部范围选择器中切换到具体站点。"
      />
    );
  }

  const h = health?.value;

  return (
    <Stack>
      {h && (
        <KpiStrip
          items={[
            {
              id: "queue",
              label: "写入队列深度",
              value: `${count.format(h.queue_depth)} / ${count.format(h.queue_capacity)}`,
              tone: h.queue_capacity > 0 && h.queue_depth > h.queue_capacity * 0.8 ? "warn" : "neutral",
            },
            {
              id: "written",
              label: "已落盘日志数",
              value: count.format(h.written_count),
              delta: `平均耗时 ${count.format(h.avg_write_delay_ms)} ms`,
              tone: "ok",
            },
            {
              id: "dropped",
              label: "丢弃数",
              value: count.format(h.dropped_count),
              tone: h.dropped_count > 0 ? "warn" : "ok",
            },
            {
              id: "failed",
              label: "写入失败数",
              value: count.format(h.write_failed_count),
              delta: h.last_error || undefined,
              tone: h.write_failed_count > 0 ? "bad" : "ok",
            },
          ]}
        />
      )}

      <Panel title="系统日志明细（按需直查，脱敏展示）" padded={false}>
        <FilterBar>
          <div className="obs-filter-row">
            <FilterSlot>
              <Select value={level} aria-label="日志级别筛选" onChange={e => setLevel(e.target.value)}>
                {levelOptions.map(([val, label]) => (
                  <option key={val} value={val}>{label}</option>
                ))}
              </Select>
            </FilterSlot>
            <FilterSlot><PlatformSelect value={platform} onChange={setPlatform} /></FilterSlot>
            <SearchInput value={component} onChange={setComponent} placeholder="组件名…" ariaLabel="筛选日志组件" />
            <SearchInput value={search} onChange={setSearch} placeholder="搜关键词或请求号…" ariaLabel="搜索系统日志" />
            <div className="obs-filter-spacer">
              <Button
                size="xs"
                variant="outline"
                disabled={!canWrite}
                onClick={() => { cleanupAction.clearError(); setCleanupOpen(true); }}
              >
                <Trash2 aria-hidden />按当前筛选清理
              </Button>
            </div>
          </div>
        </FilterBar>

        <RemoteTable
          key={listPath}
          path={listPath}
          schema={opsSystemLogRowSchema}
          columns={systemLogColumns}
          rowID={row => row.id}
          label="系统日志"
          revision={revision}
        />
      </Panel>

      <StepUpDialog
        open={cleanupOpen}
        actionLabel="清理系统日志"
        description="将按当前筛选条件（级别 / 平台 / 组件 / 关键词）在目标站点执行日志清理，此操作不可撤销。"
        critical
        busy={cleanupAction.busy}
        error={cleanupAction.error}
        onClose={() => setCleanupOpen(false)}
        onConfirm={({totp}) => {
          void cleanupAction.run(async () => {
            const payload: Record<string, string> = {};
            if (level) payload.level = level;
            if (platform) payload.platform = platform;
            if (debouncedComponent) payload.component = debouncedComponent;
            if (debouncedSearch) payload.q = debouncedSearch;
            if (totp) payload.totp = totp;
            const res = await api(withSiteKey("/admin/ops/system-logs/cleanup", siteKey), opsDeletedCountSchema, "POST", payload);
            toast(`已清理 ${count.format(res.deleted)} 条系统日志`, "success");
            setCleanupOpen(false);
            onChanged();
          });
        }}
      />
    </Stack>
  );
}
