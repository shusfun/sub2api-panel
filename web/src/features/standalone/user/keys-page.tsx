import {useCallback, useMemo, useReducer, useState} from "react";
import {Plus} from "lucide-react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {
  userGroupsListSchema,
  userKeyPageSchema,
  userKeySchema,
  userMessageSchema,
  type UserKey,
} from "@/schemas/user";
import {
  Button,
  ConfirmDialog,
  EmptyState,
  FilterBar,
  FilterSlot,
  MaskedSecret,
  RemoteTable,
  RowActions,
  SearchInput,
  SecretRevealDialog,
  Select,
  Status,
  ViewToggle,
  toast,
  useListLayout,
  type Column,
} from "@/ui";
import {CreateKeyDialog, EditKeyDialog} from "./key-dialogs";
import {
  INITIAL_KEY_REVEAL_STATE,
  adaptUserPage,
  formatUserError,
  formatUserMoney,
  formatUserStatusLabel,
  reduceKeyRevealState,
} from "./logic";

export function StandaloneUserKeysPage() {
  const [search, setSearch] = useState("");
  const debouncedSearch = useDebouncedValue(search, 240);
  const [statusFilter, setStatusFilter] = useState("");
  const [groupFilter, setGroupFilter] = useState("");
  const [revision, setRevision] = useState(0);
  const [layout, setLayout] = useListLayout("standalone-user-keys", "table");
  const [createOpen, setCreateOpen] = useState(false);
  const [editing, setEditing] = useState<UserKey | null>(null);
  const [deleting, setDeleting] = useState<UserKey | null>(null);
  const [reveal, dispatchReveal] = useReducer(reduceKeyRevealState, INITIAL_KEY_REVEAL_STATE);
  const deleteAction = useAction();

  const groupsState = useResource(
    () => api("/user/groups", userGroupsListSchema),
    "standalone-user-groups",
  );
  const groups = groupsState?.value?.items ?? [];

  const listPath = useMemo(() => {
    const params = new URLSearchParams();
    params.set("page_size", "20");
    if (debouncedSearch.trim()) params.set("search", debouncedSearch.trim());
    if (statusFilter) params.set("status", statusFilter);
    if (groupFilter) params.set("group_id", groupFilter);
    return `/user/keys?${params.toString()}`;
  }, [debouncedSearch, statusFilter, groupFilter]);

  const loadKeysPage = useCallback(
    (url: string) => api(url, userKeyPageSchema).then(adaptUserPage),
    [],
  );

  const columns = useMemo<Column<UserKey>[]>(() => [
    {
      id: "name",
      title: "名称",
      width: "primary",
      render: row => <span className="fleet-cell-name">{row.name}</span>,
      card: {slot: "title"},
    },
    {
      id: "key_masked",
      title: "密钥（掩码）",
      width: "text",
      render: row => <MaskedSecret masked={row.key_masked} />,
      card: {slot: "subtitle"},
    },
    {
      id: "group",
      title: "分组",
      width: "short",
      render: row => row.group?.name ?? "默认分组",
      card: {slot: "tag"},
    },
    {
      id: "status",
      title: "状态",
      width: "status",
      render: row => <Status value={row.status} label={formatUserStatusLabel(row.status)} />,
      card: {slot: "status"},
    },
    {
      id: "quota",
      title: "已用 / 额度",
      width: "number",
      render: row => row.quota > 0
        ? `${formatUserMoney(row.quota_used, true)} / ${formatUserMoney(row.quota)}`
        : `${formatUserMoney(row.quota_used, true)} / 不限`,
      card: {slot: "metric", label: "已用额度"},
    },
    {
      id: "last_used_at",
      title: "最近使用",
      width: "time",
      hideWhenNarrow: true,
      render: row => date(row.last_used_at),
      card: {slot: "stat", label: "最近使用"},
    },
    {
      id: "expires_at",
      title: "过期时间",
      width: "time",
      hideWhenCompact: true,
      render: row => row.expires_at ? date(row.expires_at) : "永久",
      card: {slot: "stat", label: "过期时间"},
    },
    {
      id: "actions",
      title: "操作",
      width: "action",
      render: row => (
        <RowActions>
          <Button variant="ghost" size="sm" onClick={() => setEditing(row)}>编辑</Button>
          <Button
            variant="danger-outline"
            size="sm"
            onClick={() => {
              deleteAction.clearError();
              setDeleting(row);
            }}
          >
            删除
          </Button>
        </RowActions>
      ),
      card: {slot: "action"},
    },
  ], [deleteAction]);

  const confirmDelete = () => {
    if (!deleting) return;
    void deleteAction.run(async () => {
      try {
        await api(`/user/keys/${encodeURIComponent(deleting.id)}`, userMessageSchema, "DELETE");
        setDeleting(null);
        setRevision(v => v + 1);
        toast("密钥已删除", "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>我的密钥</h1>
          <p className="fleet-page-summary">
            管理 API 密钥的分组、额度、限速与 IP 访问控制；明文仅在创建成功时展示一次。
          </p>
        </div>
        <div className="fleet-page-actions">
          <Button onClick={() => setCreateOpen(true)}>
            <Plus aria-hidden />
            创建密钥
          </Button>
        </div>
      </header>

      <FilterBar trailing={<ViewToggle value={layout} onChange={setLayout} label="密钥列表视图" />}>
        <SearchInput
          value={search}
          onChange={setSearch}
          placeholder="搜索密钥名称…"
          ariaLabel="搜索密钥名称"
        />
        <FilterSlot>
          <Select
            aria-label="筛选状态"
            value={statusFilter}
            onChange={e => setStatusFilter(e.currentTarget.value)}
          >
            <option value="">全部状态</option>
            <option value="active">正常</option>
            <option value="inactive">已停用</option>
            <option value="expired">已过期</option>
            <option value="quota_exhausted">额度耗尽</option>
          </Select>
        </FilterSlot>
        <FilterSlot>
          <Select
            aria-label="筛选分组"
            value={groupFilter}
            onChange={e => setGroupFilter(e.currentTarget.value)}
          >
            <option value="">全部分组</option>
            {groups.map(group => (
              <option key={group.id} value={group.id}>{group.name}</option>
            ))}
          </Select>
        </FilterSlot>
      </FilterBar>

      <section className={layout === "table" ? "fleet-card" : "fleet-section"}>
        <RemoteTable
          path={listPath}
          schema={userKeySchema}
          loadPage={loadKeysPage}
          columns={columns}
          rowID={row => row.id}
          label="密钥列表"
          revision={revision}
          view={layout}
          pinActions
          empty={
            <EmptyState
              title="暂无 API 密钥"
              description="创建第一个密钥后即可调用本站 API。"
              action={<Button onClick={() => setCreateOpen(true)}>创建密钥</Button>}
            />
          }
        />
      </section>

      <CreateKeyDialog
        open={createOpen}
        groups={groups}
        onClose={() => setCreateOpen(false)}
        onCreated={created => {
          setCreateOpen(false);
          setRevision(v => v + 1);
          dispatchReveal({
            type: "reveal",
            key: created.key,
            name: created.name,
            keyMasked: created.key_masked,
          });
          toast("密钥创建成功", "success");
        }}
      />

      <SecretRevealDialog
        open={reveal.open}
        title={`密钥已创建 · ${reveal.name}`}
        label="API 密钥明文"
        value={reveal.key ?? undefined}
        notice="明文密钥仅在本次创建成功时展示一次，关闭后无法再次查看或找回。"
        onClose={() => dispatchReveal({type: "close"})}
      />

      <EditKeyDialog
        item={editing}
        groups={groups}
        onClose={() => setEditing(null)}
        onUpdated={() => {
          setEditing(null);
          setRevision(v => v + 1);
          toast("密钥已更新", "success");
        }}
      />

      <ConfirmDialog
        open={Boolean(deleting)}
        title="删除密钥"
        description={deleting ? `确定删除密钥「${deleting.name}」吗？删除后使用该密钥的请求将立即失效。` : ""}
        confirm="确认删除"
        busy={deleteAction.busy}
        error={deleteAction.error}
        onClose={() => {
          deleteAction.clearError();
          setDeleting(null);
        }}
        onConfirm={confirmDelete}
      />
    </div>
  );
}
