import {useMemo, useState} from "react";
import {
  Badge,
  BatchBar,
  Button,
  Checkbox,
  DataCard,
  DataCardGrid,
  DataTable,
  EmptyState,
  FilterBar,
  FilterSlot,
  InlineStack,
  MiniBars,
  RefreshButton,
  Resource,
  RowActions,
  SearchInput,
  Select,
  StageHeader,
  Status,
  Switch,
  ViewToggle,
  WorkspaceStage,
  useListLayout,
  type Column,
} from "@/ui";
import {date} from "@/lib/format";
import {api} from "@/lib/http";
import {fromMicros, moneyMicros} from "@/lib/money";
import {withQuery} from "@/lib/navigation";
import {useDebouncedValue, useResource} from "@/lib/requests";
import {sessionSchema, type SessionInfo} from "@/schemas/auth";
import {canActionAt} from "@/app/page-permissions";
import {
  fleetUsersResponseSchema,
  type FleetKeyPurpose,
  type FleetUser,
  type FleetUserActionType,
} from "@/schemas/fleet-users";
import {buildScopeParams, useUrlSearchParams} from "../supply/supply-helpers";
import {KeyPurposeDialog, UserBatchDialog, type FleetUserKeyTarget} from "./user-dialogs";

function userRowKey(row: FleetUser): string {
  if (row.site_key !== null && row.user_id !== null) {
    return `${row.site_key}:${row.user_id}`;
  }
  return `merged:${row.email}`;
}

function purposeBadge(purpose: FleetKeyPurpose) {
  if (purpose === "downstream") return <Badge variant="soft" tone="ok">下游</Badge>;
  if (purpose === "self") return <Badge variant="tag">自用</Badge>;
  return <span className="muted">用户</span>;
}

function userStatusView(status: string): {value: string; label: string} {
  if (status === "active" || status === "ok" || status === "enabled") return {value: "ok", label: "正常"};
  if (status === "disabled" || status === "inactive" || status === "off") return {value: "disabled", label: "已停用"};
  if (status === "banned" || status === "error") return {value: "error", label: "已封禁"};
  return {value: status || "unknown", label: status || "未知"};
}

export function UsersPage({
  session: sessionProp,
  site: siteProp,
  tag: tagProp,
}: {
  session?: SessionInfo | null;
  site?: string;
  tag?: string;
} = {}) {
  const urlParams = useUrlSearchParams();
  const baseSite = (siteProp ?? urlParams.get("site") ?? "").trim();
  const baseTag = baseSite ? "" : (tagProp ?? urlParams.get("tag") ?? "").trim();

  const sessionState = useResource(() => api("/session", sessionSchema), "fleet-session", sessionProp === undefined);
  const session = sessionProp ?? sessionState?.value ?? null;

  const [layout, setLayout] = useListLayout("users", "table");
  const [query, setQuery] = useState("");
  const debouncedQuery = useDebouncedValue(query.trim(), 240);
  const [localSiteFilter, setLocalSiteFilter] = useState("");
  const [purposeFilter, setPurposeFilter] = useState("");
  const [sortBy, setSortBy] = useState("spend_7d");
  const [merge, setMerge] = useState(false);
  const [revision, setRevision] = useState(0);
  const [selectedKeys, setSelectedKeys] = useState<string[]>([]);
  const [batchAction, setBatchAction] = useState<FleetUserActionType | null>(null);
  const [purposeDialog, setPurposeDialog] = useState<{title: string; target: FleetUserKeyTarget; defaultPurpose: FleetKeyPurpose} | null>(null);

  const effectiveSite = baseSite || localSiteFilter;
  const scopeQuery = useMemo(() => buildScopeParams(effectiveSite, effectiveSite ? "" : baseTag), [baseTag, effectiveSite]);
  const requestPath = withQuery("/fleet/users", {
    ...scopeQuery,
    q: debouncedQuery || undefined,
    purpose: purposeFilter || undefined,
    merge: merge ? "1" : "0",
    sort: sortBy || undefined,
  });

  const usersState = useResource(() => api(requestPath, fleetUsersResponseSchema), requestPath, true, revision);

  const siteOptions = useMemo(() => {
    const map = new Map<string, string>();
    for (const item of usersState?.value?.items ?? []) {
      if (item.site_key !== null && item.site_name) {
        map.set(item.site_key, item.site_name);
      }
    }
    return [...map.entries()];
  }, [usersState?.value?.items]);

  const canWriteUser = (row: FleetUser): boolean =>
    row.site_key !== null && canActionAt(session, "user.write", row.site_key);
  const canWriteKeyPurpose = (row: FleetUser): boolean =>
    row.site_key !== null && row.user_id !== null && canActionAt(session, "pool.write", row.site_key);
  const openPurposeDialog = (row: FleetUser, title: string, defaultPurpose: FleetKeyPurpose) => {
    if (row.site_key === null || row.user_id === null) return;
    setPurposeDialog({
      title,
      target: {site_key: row.site_key, user_id: row.user_id},
      defaultPurpose,
    });
  };

  const columns: Column<FleetUser>[] = [
    {
      id: "email",
      title: "用户",
      width: "primary",
      grow: true,
      render: row => (
        <div className="min-w-0">
          <div className="font-semibold truncate">{row.email}</div>
        </div>
      ),
    },
    ...(!baseSite ? [{
      id: "site",
      title: "站点",
      width: "text" as const,
      render: (row: FleetUser) => row.site_count > 1
        ? <Badge variant="secondary">{row.site_count} 个站点</Badge>
        : (row.site_name || <span className="muted">未知</span>),
    }] : []),
    {
      id: "purpose",
      title: "用途",
      width: "status",
      render: row => purposeBadge(row.purpose),
    },
    {
      id: "balance",
      title: "余额",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{moneyMicros(row.balance_micros)}</span>,
    },
    {
      id: "spend_7d",
      title: "7 天消费",
      width: "number",
      align: "number",
      render: row => <span className="weir-digits">{moneyMicros(row.spend_7d_micros)}</span>,
    },
    {
      id: "profit_7d",
      title: "7 天毛利",
      width: "number",
      align: "number",
      render: row => row.purpose === "self"
        ? <span className="muted">不计</span>
        : row.profit_7d_micros === null
          ? <span className="muted">未知</span>
          : <span className="feedback weir-digits" data-tone="success">{moneyMicros(row.profit_7d_micros)}</span>,
    },
    {
      id: "last_used",
      title: "最近调用",
      width: "time",
      render: row => <span className="muted">{row.last_used_at ? date(row.last_used_at) : "未知"}</span>,
    },
    {
      id: "key_count",
      title: "Key",
      width: "short",
      align: "center",
      render: row => <span className="weir-digits">{row.key_count}</span>,
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => {
        const st = userStatusView(row.status);
        return <Status value={st.value} label={st.label} />;
      },
    },
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        <RowActions>
          <Button
            size="sm"
            variant="ghost"
            disabled={!canWriteKeyPurpose(row)}
            title={row.site_key === null || row.user_id === null ? "合并视图不支持设置 Key 用途，请关闭「同邮箱合并为一人」" : undefined}
            onClick={() => openPurposeDialog(row, `设置 Key 用途 · ${row.email}`, row.purpose)}
          >
            Key 用途
          </Button>
        </RowActions>
      ),
    },
  ];

  const toggleOne = (key: string, checked: boolean) => {
    setSelectedKeys(prev => (checked ? [...new Set([...prev, key])] : prev.filter(item => item !== key)));
  };

  const empty = <EmptyState title="暂无匹配用户" description="调整搜索条件或切换站点范围后再试。" />;
  const total = usersState?.value?.total;

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <StageHeader
        title="用户"
        meta={<span>{total !== undefined ? `共 ${total.toLocaleString("zh-CN")} 位用户` : (baseSite ? "本站用户目录" : "跨站用户目录")}</span>}
        actions={<RefreshButton busy={Boolean(usersState?.loading)} onClick={() => setRevision(v => v + 1)} />}
      />

      <WorkspaceStage>
        <FilterBar trailing={<ViewToggle value={layout} onChange={setLayout} label="用户列表视图" />}>
          <SearchInput
            value={query}
            onChange={next => {
              setQuery(next);
              setSelectedKeys([]);
            }}
            placeholder="搜索邮箱、用户名或 Key"
            ariaLabel="搜索邮箱、用户名或 Key"
          />
          {!baseSite && (
            <FilterSlot>
              <Select
                aria-label="站点筛选"
                value={localSiteFilter}
                onChange={e => {
                  setLocalSiteFilter(e.target.value);
                  setSelectedKeys([]);
                }}
              >
                <option value="">站点：全部</option>
                {siteOptions.map(([id, name]) => (
                  <option key={id} value={id}>{name}</option>
                ))}
              </Select>
            </FilterSlot>
          )}
          <FilterSlot>
            <Select
              aria-label="用途筛选"
              value={purposeFilter}
              onChange={e => {
                setPurposeFilter(e.target.value);
                setSelectedKeys([]);
              }}
            >
              <option value="">用途：全部</option>
              <option value="user">普通用户</option>
              <option value="downstream">下游</option>
              <option value="self">自用</option>
            </Select>
          </FilterSlot>
          <FilterSlot>
            <Select
              aria-label="排序方式"
              value={sortBy}
              onChange={e => setSortBy(e.target.value)}
            >
              <option value="spend_7d">排序：7 天消费</option>
              <option value="balance">排序：余额</option>
              <option value="last_used">排序：最近调用</option>
            </Select>
          </FilterSlot>
          {!baseSite && (
            <InlineStack density="compact">
              <Switch
                checked={merge}
                label="同邮箱合并为一人"
                onChange={next => {
                  setMerge(next);
                  setSelectedKeys([]);
                }}
              />
              <span className="muted text-xs whitespace-nowrap">同邮箱合并为一人</span>
            </InlineStack>
          )}
        </FilterBar>

        <Resource
          state={usersState}
          fallback={layout === "cards" ? <DataCardGrid loading>{null}</DataCardGrid> : undefined}
        >
          {(data, {stale}) => {
            if (!data.items.length) return empty;
            const canSelectUser = (row: FleetUser): boolean => canWriteUser(row) || canWriteKeyPurpose(row);
            const canSelectAny = data.items.some(canSelectUser);
            const selectedSet = new Set(selectedKeys);
            const selectedUsers = data.items.filter(item => canSelectUser(item) && selectedSet.has(userRowKey(item)));
            const canWriteSelected = selectedUsers.length > 0 && selectedUsers.every(canWriteUser);
            const canWritePurposeSelected = selectedUsers.length > 0 && selectedUsers.every(canWriteKeyPurpose);

            const batchBar = canSelectAny ? (
              <BatchBar count={selectedUsers.length} onClear={() => setSelectedKeys([])}>
                <Button size="sm" variant="outline" disabled={!canWriteSelected} onClick={() => setBatchAction("adjust_balance")}>
                  调余额
                </Button>
                <Button size="sm" variant="outline" disabled={!canWriteSelected} onClick={() => setBatchAction("set_group_rate")}>
                  专属倍率
                </Button>
                <Button size="sm" variant="destructive" disabled={!canWriteSelected} onClick={() => setBatchAction("disable")}>
                  停用
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={!canWritePurposeSelected || selectedUsers.length !== 1}
                  title={selectedUsers.length > 1 ? "请每次选择一位用户设置 Key 用途" : selectedUsers.some(u => u.site_key === null || u.user_id === null) ? "合并视图不支持设置 Key 用途，请关闭「同邮箱合并为一人」" : undefined}
                  onClick={() => {
                    const first = selectedUsers[0];
                    if (first && selectedUsers.length === 1) {
                      openPurposeDialog(first, `标记为下游 · ${first.email}`, "downstream");
                    }
                  }}
                >
                  标记为下游
                </Button>
                {selectedUsers.some(u => u.site_key === null || u.user_id === null) && (
                  <span className="muted text-xs">合并视图不支持设置 Key 用途，请关闭「同邮箱合并为一人」</span>
                )}
                {(!canWriteSelected || !canWritePurposeSelected) && selectedUsers.length > 0 && !selectedUsers.some(u => u.site_key === null || u.user_id === null) && (
                  <span className="muted text-xs">所选包含无操作权限的站点</span>
                )}
              </BatchBar>
            ) : null;

            if (layout === "cards") {
              return (
                <div className="stack">
                  {batchBar}
                  <DataCardGrid ariaLabel="用户卡片列表">
                    {data.items.map(row => {
                      const key = userRowKey(row);
                      const selectable = canSelectUser(row);
                      const checked = selectable && selectedSet.has(key);
                      const st = userStatusView(row.status);
                      const daily = row.daily_spend_7d_micros.map(v => Math.max(0, fromMicros(v) ?? 0));
                      return (
                        <DataCard
                          key={key}
                          selected={checked}
                          leading={
                            canSelectAny ? (
                              <Checkbox
                                checked={checked}
                                disabled={!selectable}
                                label={`选择用户 ${row.email}`}
                                onChange={next => {
                                  if (selectable) toggleOne(key, next);
                                }}
                              />
                            ) : undefined
                          }
                          title={row.email}
                          subtitle={
                            <div className="fleet-cell-stack">
                              <span className="truncate">{row.site_count > 1 ? `${row.site_count} 个站点` : (row.site_name || "未知")}</span>
                              <span>最近调用 {row.last_used_at ? date(row.last_used_at) : "未知"}</span>
                            </div>
                          }
                          status={row.purpose === "user" ? undefined : purposeBadge(row.purpose)}
                          metricLabel="7 天消费"
                          metricValue={moneyMicros(row.spend_7d_micros)}
                          secondaryLabel="7 天毛利"
                          secondaryValue={row.purpose === "self" ? "不计" : moneyMicros(row.profit_7d_micros)}
                          secondaryTone={row.purpose === "self" ? "muted" : row.profit_7d_micros === null ? "muted" : "ok"}
                          chart={
                            <MiniBars
                              values={daily}
                              tone={row.purpose === "downstream" ? "ok" : "accent"}
                              emptyText="暂无消费"
                              ariaLabel={`${row.email} 近 7 天每日消费`}
                            />
                          }
                          stats={[
                            {
                              label: "余额",
                              value: moneyMicros(row.balance_micros),
                              tone: row.balance_micros === null ? "muted" : row.balance_micros < 0 ? "bad" : "neutral",
                            },
                            {
                              label: "Key",
                              value: `${row.key_count} 个`,
                            },
                            {
                              label: "状态",
                              value: <Status value={st.value} label={st.label} />,
                            },
                          ]}
                          actions={
                            <Button
                              size="sm"
                              variant="ghost"
                              disabled={!canWriteKeyPurpose(row)}
                              title={row.site_key === null || row.user_id === null ? "合并视图不支持设置 Key 用途，请关闭「同邮箱合并为一人」" : undefined}
                              onClick={() => openPurposeDialog(row, `设置 Key 用途 · ${row.email}`, row.purpose)}
                            >
                              Key 用途
                            </Button>
                          }
                        />
                      );
                    })}
                  </DataCardGrid>
                </div>
              );
            }

            return (
              <div className="obs-panel obs-panel-flush">
                {batchBar}
                <DataTable
                  columns={columns}
                  rows={data.items}
                  rowID={userRowKey}
                  label="用户列表"
                  stale={stale}
                  pinActions
                  selection={canSelectAny ? {
                    selected: selectedKeys,
                    onChange: setSelectedKeys,
                    canSelectRow: canSelectUser,
                  } : undefined}
                  empty={empty}
                />
              </div>
            );
          }}
        </Resource>
      </WorkspaceStage>

      <UserBatchDialog
        actionType={batchAction}
        users={(usersState?.value?.items ?? []).filter(item => selectedKeys.includes(userRowKey(item)))}
        onClose={() => setBatchAction(null)}
        onDone={() => {
          setSelectedKeys([]);
          setRevision(v => v + 1);
        }}
      />

      <KeyPurposeDialog
        open={purposeDialog !== null}
        title={purposeDialog?.title ?? "设置 Key 用途"}
        target={purposeDialog?.target ?? null}
        defaultPurpose={purposeDialog?.defaultPurpose ?? "downstream"}
        onClose={() => setPurposeDialog(null)}
        onDone={() => {
          setSelectedKeys([]);
          setRevision(v => v + 1);
        }}
      />
    </div>
  );
}
