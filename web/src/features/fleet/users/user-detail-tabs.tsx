import {useMemo, useState} from "react";
import {z} from "zod";
import {count, date} from "@/lib/format";
import {api} from "@/lib/http";
import {fromMicros, moneyMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {empty} from "@/schemas/common";
import {balanceHistoryRow, keyRow, type AdminUserDetail} from "@/schemas/users";
import {usageSummary} from "@/schemas/observe";
import {fleetUserKeysResponseSchema, type FleetUserKey} from "@/schemas/fleet-users";
import {
  AreaTrend,
  Badge,
  Button,
  ConfirmDialog,
  DataTable,
  EmptyState,
  ErrorLine,
  InsetGroup,
  InsetRow,
  MaskedSecret,
  MetricStrip,
  RemoteTable,
  Resource,
  RowActions,
  Segmented,
  Stack,
  Status,
  Toolbar,
  toast,
  withSiteKey,
  type Column,
} from "@/ui";
import {EditKeyPurposeDialog} from "./user-detail-dialogs";

type KeyRow = z.infer<typeof keyRow>;
type BalanceRow = z.infer<typeof balanceHistoryRow>;

function userStatusView(status: string): {value: string; label: string} {
  if (status === "active" || status === "ok" || status === "enabled") return {value: "ok", label: "正常"};
  if (status === "disabled" || status === "inactive" || status === "off") return {value: "disabled", label: "已停用"};
  if (status === "banned" || status === "error") return {value: "error", label: "已封禁"};
  return {value: status || "unknown", label: status || "未知"};
}

function purposeBadge(purpose: FleetUserKey["purpose"], downstreamName: string) {
  if (purpose === "downstream") return <Badge variant="soft" tone="ok">{downstreamName ? `下游 · ${downstreamName}` : "下游"}</Badge>;
  if (purpose === "self") return <Badge variant="tag">自用</Badge>;
  return <Badge variant="secondary">普通用户</Badge>;
}

const BALANCE_TYPE_LABELS: Record<string, string> = {
  balance: "余额",
  admin_balance: "管理员调账",
  affiliate_balance: "返利转入",
  concurrency: "并发",
  admin_concurrency: "管理员并发",
  subscription: "订阅",
};

export function UserOverviewTab({
  detail,
  siteKey,
  revision,
  canWrite,
  onOpenGroups,
}: {
  detail: AdminUserDetail;
  siteKey: string;
  revision: number;
  canWrite: boolean;
  onOpenGroups: () => void;
}) {
  const st = userStatusView(detail.status);
  const balanceColumns: Column<BalanceRow>[] = [
    {
      id: "type",
      title: "类型",
      width: "text",
      render: row => BALANCE_TYPE_LABELS[row.type] ?? (row.type || "未知"),
    },
    {
      id: "value",
      title: "金额 / 变更",
      width: "number",
      align: "number",
      render: row => (
        <span className="weir-digits">
          {row.value_micros != null ? moneyMicros(row.value_micros) : row.quantity != null ? count.format(row.quantity) : "未知"}
        </span>
      ),
    },
    {
      id: "group",
      title: "分组",
      width: "text",
      render: row => row.group?.name ?? <span className="muted">—</span>,
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => <Status value={row.status} />,
    },
    {
      id: "notes",
      title: "备注",
      width: "primary",
      grow: true,
      render: row => row.notes || <span className="muted">—</span>,
    },
    {
      id: "created_at",
      title: "时间",
      width: "time",
      render: row => <span className="muted">{date(row.created_at)}</span>,
    },
  ];

  const historyPath = withSiteKey(`/admin/users/${detail.id}/balance-history`, siteKey);

  return (
    <Stack>
      <MetricStrip
        items={[
          {id: "bal", label: "当前余额", value: moneyMicros(detail.balance_micros)},
          {id: "frozen", label: "冻结余额", value: moneyMicros(detail.frozen_balance_micros)},
          {id: "recharged", label: "累计充值", value: moneyMicros(detail.total_recharged_micros)},
          {id: "conc", label: "当前并发 / 上限", value: `${detail.current_concurrency} / ${detail.concurrency}`},
          {id: "rpm", label: "RPM 上限", value: detail.rpm_limit > 0 ? count.format(detail.rpm_limit) : "不限"},
        ]}
      />

      <InsetGroup title="基本资料">
        <InsetRow label="邮箱"><span className="font-semibold">{detail.email}</span></InsetRow>
        <InsetRow label="用户名">{detail.username || <span className="muted">未设置</span>}</InsetRow>
        <InsetRow label="角色">{detail.role === "admin" ? <Badge variant="soft" tone="info">管理员</Badge> : "普通用户"}</InsetRow>
        <InsetRow label="状态"><Status value={st.value} label={st.label} /></InsetRow>
        <InsetRow label="所属站点">{detail.site_key}</InsetRow>
        <InsetRow label="注册时间">{detail.created_at ? date(detail.created_at) : "未知"}</InsetRow>
        <InsetRow label="最近调用">{detail.last_used_at ? date(detail.last_used_at) : "未知"}</InsetRow>
        <InsetRow label="最近活跃">{detail.last_active_at ? date(detail.last_active_at) : "未知"}</InsetRow>
        <InsetRow label="公开分组限制">{detail.restrict_public_groups ? "已限制（仅可用专属分组）" : "未限制"}</InsetRow>
        <InsetRow label="备注">{detail.notes || <span className="muted">无</span>}</InsetRow>
      </InsetGroup>

      <InsetGroup
        title="分组与专属分组"
        actions={canWrite ? <Button size="xs" variant="outline" onClick={onOpenGroups}>管理分组</Button> : undefined}
      >
        {detail.allowed_group_items.length > 0 ? (
          detail.allowed_group_items.map(g => (
            <InsetRow key={g.id} label={g.name} hint={g.platform || undefined}>
              <div className="flex items-center gap-2">
                {g.is_exclusive ? <Badge variant="soft" tone="info">专属</Badge> : <Badge variant="secondary">公开</Badge>}
                <Status value={g.status} />
              </div>
            </InsetRow>
          ))
        ) : detail.allowed_groups.length > 0 ? (
          <InsetRow label={`已授权 ${detail.allowed_groups.length} 个分组`} />
        ) : (
          <InsetRow label="未指定专属分组" hint={detail.restrict_public_groups ? "当前已限制公开分组，请分配专属分组。" : "可按站点策略访问公开分组。"} />
        )}
      </InsetGroup>

      <InsetGroup title="余额流水">
        <RemoteTable
          key={`${historyPath}:${revision}`}
          path={historyPath}
          schema={balanceHistoryRow}
          columns={balanceColumns}
          rowID={row => row.id}
          label="用户余额流水"
          revision={revision}
          empty={<EmptyState title="暂无余额流水" />}
        />
      </InsetGroup>
    </Stack>
  );
}

export function UserKeysTab({
  userId,
  siteKey,
  canWrite,
  canEditPurpose,
  revision,
  onChanged,
}: {
  userId: string;
  siteKey: string;
  canWrite: boolean;
  canEditPurpose: boolean;
  revision: number;
  onChanged: () => void;
}) {
  const action = useAction();
  const [purposeRevision, setPurposeRevision] = useState(0);
  const [editingPurpose, setEditingPurpose] = useState<FleetUserKey | null>(null);
  const [deletingKey, setDeletingKey] = useState<KeyRow | null>(null);

  const fleetKeysPath = `/fleet/users/${encodeURIComponent(siteKey)}/${encodeURIComponent(userId)}/keys`;
  const fleetKeysState = useResource(
    () => api(fleetKeysPath, fleetUserKeysResponseSchema),
    fleetKeysPath,
    canEditPurpose && Boolean(siteKey && userId),
    revision + purposeRevision,
  );

  const purposeByKeyId = useMemo(() => {
    const map = new Map<string, FleetUserKey>();
    for (const item of fleetKeysState?.value?.items ?? []) {
      map.set(item.key_id, item);
    }
    return map;
  }, [fleetKeysState?.value?.items]);

  const toggleKeyStatus = (row: KeyRow) => void action.run(async () => {
    const nextStatus = row.status === "active" ? "disabled" : "active";
    await api(withSiteKey(`/admin/api-keys/${row.id}`, siteKey), z.object({}).passthrough(), "PUT", {status: nextStatus});
    toast(nextStatus === "active" ? "API Key 已启用" : "API Key 已停用");
    onChanged();
  });

  const keysPath = withSiteKey(`/admin/users/${userId}/keys`, siteKey);
  const columns: Column<KeyRow>[] = [
    {
      id: "name",
      title: "名称 / 掩码",
      width: "primary",
      grow: true,
      render: row => (
        <div className="min-w-0">
          <div className="font-semibold truncate">{row.name}</div>
          <MaskedSecret masked={row.masked} />
        </div>
      ),
    },
    ...(canEditPurpose ? [{
      id: "purpose",
      title: "用途",
      width: "status" as const,
      render: (row: KeyRow) => {
        const meta = purposeByKeyId.get(String(row.id));
        if (!meta) return <span className="muted">未知</span>;
        return purposeBadge(meta.purpose, meta.downstream_name);
      },
    }] : []),
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => <Status value={row.status} />,
    },
    {
      id: "quota",
      title: "已用 / 额度",
      width: "number",
      align: "number",
      render: row => (
        <span className="weir-digits">
          {moneyMicros(row.quota_used_micros)} / {row.quota_micros > 0 ? moneyMicros(row.quota_micros) : "不限"}
        </span>
      ),
    },
    {
      id: "cost",
      title: "今日 / 累计消费",
      width: "number",
      align: "number",
      render: row => (
        <span className="weir-digits">
          {row.today_actual_cost_micros == null ? "未知" : moneyMicros(row.today_actual_cost_micros)} / {row.total_actual_cost_micros == null ? "未知" : moneyMicros(row.total_actual_cost_micros)}
        </span>
      ),
    },
    {
      id: "last_used",
      title: "最近调用",
      width: "time",
      render: row => (
        <span className="muted">{row.last_used_at ? date(row.last_used_at) : "未知"}</span>
      ),
    },
    ...((canWrite || canEditPurpose) ? [{
      id: "actions",
      title: "操作",
      width: "action" as const,
      align: "end" as const,
      render: (row: KeyRow) => {
        const meta = purposeByKeyId.get(String(row.id));
        return (
          <RowActions>
            {canEditPurpose && meta && (
              <Button size="xs" variant="ghost" onClick={() => setEditingPurpose(meta)}>用途</Button>
            )}
            {canWrite && (
              <Button size="xs" variant="outline" busy={action.busy} onClick={() => toggleKeyStatus(row)}>
                {row.status === "active" ? "停用" : "启用"}
              </Button>
            )}
            {canWrite && (
              <Button size="xs" variant="destructive" busy={action.busy} onClick={() => setDeletingKey(row)}>
                删除
              </Button>
            )}
          </RowActions>
        );
      },
    }] : []),
  ];

  return (
    <Stack>
      <ErrorLine value={action.error} />
      <RemoteTable
        key={`${keysPath}:${revision}`}
        path={keysPath}
        schema={keyRow}
        columns={columns}
        rowID={row => row.id}
        label="用户 API Key 列表"
        revision={revision}
        empty={<EmptyState title="暂无 API Key" description="该用户尚未创建 API Key。" />}
      />

      <EditKeyPurposeDialog
        target={editingPurpose}
        onClose={() => setEditingPurpose(null)}
        onDone={() => {
          setPurposeRevision(v => v + 1);
          onChanged();
        }}
      />

      <ConfirmDialog
        open={deletingKey !== null}
        critical
        title="删除 API Key"
        description={deletingKey ? `将删除「${deletingKey.name}」（${deletingKey.masked}），删除后不可恢复。` : ""}
        confirm="删除"
        busy={action.busy}
        error={action.error}
        onClose={() => {
          action.clearError();
          setDeletingKey(null);
        }}
        onConfirm={() => {
          if (!deletingKey) return;
          void action.run(async () => {
            await api(withSiteKey(`/admin/api-keys/${deletingKey.id}`, siteKey), empty, "DELETE");
            toast("API Key 已删除");
            setDeletingKey(null);
            onChanged();
          });
        }}
      />
    </Stack>
  );
}

export function UserUsageTab({
  userId,
  siteKey,
  revision,
}: {
  userId: string;
  siteKey: string;
  revision: number;
}) {
  const [period, setPeriod] = useState<"7d" | "30d">("7d");
  const path = withSiteKey(`/admin/usage/summary?user_id=${encodeURIComponent(userId)}&period=${period}`, siteKey);
  const state = useResource(() => api(path, usageSummary), path, Boolean(siteKey && userId), revision);

  return (
    <Stack>
      <Toolbar>
        <Segmented
          label="用量周期"
          value={period}
          options={[["7d", "近 7 天"], ["30d", "近 30 天"]]}
          onChange={setPeriod}
        />
      </Toolbar>

      <Resource state={state}>
        {data => {
          const totalTokens = data.totals.input_tokens + data.totals.output_tokens + data.totals.cache_read_tokens + data.totals.cache_creation_tokens;
          const trendValues = data.days.map(d => Math.max(0, fromMicros(d.actual_cost_micros) ?? 0));
          const rankingCols: Column<(typeof data.ranking)[number]>[] = [
            {id: "model", title: "模型", width: "primary", grow: true, render: row => <span className="code-mono">{row.model}</span>},
            {id: "requests", title: "请求数", width: "number", align: "number", render: row => <span className="weir-digits">{count.format(row.requests)}</span>},
            {id: "tokens", title: "总 Token", width: "number", align: "number", render: row => <span className="weir-digits">{count.format(row.total_tokens)}</span>},
            {id: "cost", title: "消费", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.actual_cost_micros)}</span>},
          ];

          return (
            <Stack>
              <MetricStrip
                items={[
                  {id: "reqs", label: "请求数", value: count.format(data.totals.requests)},
                  {id: "tokens", label: "总 Token", value: count.format(totalTokens)},
                  {id: "cost", label: "实际消费", value: moneyMicros(data.totals.actual_cost_micros)},
                ]}
              />

              <InsetGroup title={`消费趋势（${data.start_date} ~ ${data.end_date}）`}>
                {trendValues.length > 0 ? (
                  <div className="p-3">
                    <AreaTrend
                      primary={trendValues}
                      height={159}
                      ariaLabel="用户近期每日消费趋势"
                    />
                  </div>
                ) : (
                  <EmptyState title="暂无趋势数据" />
                )}
              </InsetGroup>

              <InsetGroup title="模型分布">
                <DataTable
                  columns={rankingCols}
                  rows={data.ranking}
                  rowID={row => row.model}
                  label="用户模型用量排行"
                  empty={<EmptyState title="暂无模型用量记录" />}
                />
              </InsetGroup>
            </Stack>
          );
        }}
      </Resource>
    </Stack>
  );
}
