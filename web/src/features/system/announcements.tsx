import {useCallback, useId, useState} from "react";
import {Eye, Pencil, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {adminAnnouncementSummarySchema, empty} from "@/schemas";
import {count, date, dateTimeInputSeconds, dateTimeInputValue} from "@/lib/format";
import {useAction, useDebouncedValue, useResource} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {
  AudienceRuleBuilder, Badge, Button, ConfirmDialog, DatePicker, EllipsisText, EmptyState, EntityLink, ErrorLine, Feedback, Field, FilterBar, Form, FormGrid,
  InlineStack, Input, InsetGroup, InsetRow, Inspector, KpiStrip, Overlay, RefreshButton, Resource, RowActions, SearchInput, Segmented, Select, Stack, StatsSkeleton, Status,
  Textarea, WorkspaceContent, WorkspaceStage, expiryDateTimePresets, toast, useSiteKey, withSiteKey, type AudienceCondition, type Column,
} from "@/ui";
import {RemoteTable} from "@/ui";

const statuses = {draft: "草稿", active: "已发布", archived: "已归档"};
const announcement = adminAnnouncementSummarySchema;
const balanceOperator = z.enum(["gt", "gte", "lt", "lte", "eq"]);
const condition = z.discriminatedUnion("type", [
  z.object({type: z.literal("subscription"), operator: z.literal("in"), group_ids: z.array(z.number())}),
  z.object({type: z.literal("balance"), operator: balanceOperator, value: z.number().default(0)}),
]);
const audience = z.array(z.object({all_of: z.array(condition)}));
const announcementDetail = announcement.extend({content: z.string(), targeting: z.object({any_of: audience.optional()})});
const readStatus = z.object({user_id: z.number(), username: z.string(), email: z.string(), eligible: z.boolean(), read_at: z.string().nullish()});
type Announcement = z.infer<typeof announcement>;

const readColumns: Column<z.infer<typeof readStatus>>[] = [
  {id: "user", title: "用户", width: "primary", render: row => <EntityLink kind="user" id={row.user_id} label={row.username || row.email} />},
  {id: "eligible", title: "匹配投放条件", width: "status", align: "center", render: row => <Badge variant="soft" tone={row.eligible ? "ok" : "neutral"}>{row.eligible ? "匹配" : "不匹配"}</Badge>},
  {id: "read", title: "阅读状态", width: "time", render: row => row.read_at ? date(row.read_at) : <span className="muted">未读</span>},
];

export function ManageAnnouncements({onChanged}: {onChanged: () => void}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("manage-announcements", siteKey).can("write");
  const [revision, revise] = useState(0);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [editing, edit] = useState<number | null>(null);
  const [previewing, setPreviewing] = useState<Announcement>();
  const [reading, read] = useState<Announcement>();
  const [removing, remove] = useState<Announcement>();
  const [announcementTotal, setAnnouncementTotal] = useState<number>();
  const [pageItems, setPageItems] = useState<Announcement[]>();
  const removal = useAction();
  const debounced = useDebouncedValue(search.trim());
  const base = "/admin/announcements";
  const path = base + "?" + new URLSearchParams({search: debounced, status});

  const saved = (message: string) => {
    revise(value => value + 1);
    toast(message);
    onChanged();
  };
  const syncLoadedItems = useCallback((items: Announcement[]) => {
    setPageItems(items);
    setPreviewing(prev => prev ? items.find(row => row.id === prev.id) ?? prev : prev);
  }, []);
  const closePreview = useCallback(() => setPreviewing(undefined), []);
  const nowMs = Date.now();
  const activeCount = (pageItems ?? []).filter(r => r.status === "active").length;
  const draftCount = (pageItems ?? []).filter(r => r.status === "draft").length;
  const popupCount = (pageItems ?? []).filter(r => r.notify_mode === "popup").length;

  const effectiveBadge = (row: Announcement) => {
    if (row.status !== "active") return null;
    const starts = row.starts_at ? Date.parse(row.starts_at) : 0;
    const ends = row.ends_at ? Date.parse(row.ends_at) : 0;
    if (starts > nowMs) return <Badge variant="soft" tone="info">定时待发</Badge>;
    if (ends > 0 && ends < nowMs) return <Badge variant="soft" tone="neutral">已过期</Badge>;
    return <Badge variant="soft" tone="ok">生效中</Badge>;
  };

  const columns: Column<Announcement>[] = [
    {id: "title", title: "标题", width: "primary", render: row => <EllipsisText text={row.title} />},
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} label={statuses[row.status]} />},
    {
      id: "notify",
      title: "提醒方式",
      width: "short",
      hideWhenCompact: true,
      render: row => <Badge variant="soft" tone={row.notify_mode === "popup" ? "warn" : "neutral"}>{row.notify_mode === "popup" ? "登录后弹窗" : "站内查看"}</Badge>,
    },
    {
      id: "window",
      title: "生效周期",
      width: "text",
      hideWhenNarrow: true,
      render: row => (
        <InlineStack density="compact" wrap>
          {effectiveBadge(row)}
          <span className="muted text-fine weir-digits">
            {row.starts_at ? date(row.starts_at) : "立即"} → {row.ends_at ? date(row.ends_at) : "长期"}
          </span>
        </InlineStack>
      ),
    },
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        <RowActions>
          <Button size="icon-xs" variant="ghost" title="阅读情况" aria-label={`查看 ${row.title} 阅读情况`} onClick={() => read(row)}><Eye /></Button>
          {canWrite && (
            <>
              <Button size="icon-xs" variant="ghost" title="编辑公告" aria-label={`编辑 ${row.title}`} onClick={() => edit(row.id)}><Pencil /></Button>
              <Button size="icon-xs" variant="ghost" title="删除公告" aria-label={`删除 ${row.title}`} onClick={() => { removal.clearError(); remove(row); }}><Trash2 /></Button>
            </>
          )}
        </RowActions>
      ),
    },
  ];

  const filtered = Boolean(debounced || status);
  const inspectorOpen = Boolean(previewing);

  return <WorkspaceStage
    flush
    inspectorOpen={inspectorOpen}
    inspector={previewing ? (
      <AnnouncementInspector
        item={previewing}
        revision={revision}
        canWrite={canWrite}
        onClose={closePreview}
        onRead={() => read(previewing)}
        onEdit={() => edit(previewing.id)}
        onDelete={() => { removal.clearError(); remove(previewing); }}
      />
    ) : undefined}
  >
    <FilterBar sticky>
      <div className="obs-filter-row">
        <Segmented
          label="发布状态筛选"
          value={status}
          options={[["", "全部"], ["active", "已发布"], ["draft", "草稿"], ["archived", "已归档"]] as const}
          onChange={setStatus}
        />
        <SearchInput value={search} onChange={setSearch} placeholder="搜索公告标题" />
        <div className="obs-filter-spacer">
          <RefreshButton iconOnly size="default" variant="ghost" label="刷新公告" onClick={() => revise(v => v + 1)} />
          {canWrite && <Button onClick={() => edit(0)}>新建公告</Button>}
        </div>
      </div>
    </FilterBar>

    <WorkspaceContent>
      {pageItems === undefined ? (
        <StatsSkeleton count={4} />
      ) : (
        <KpiStrip
          items={[
            {id: "m-total", label: filtered ? "筛选结果" : "全部公告", value: `${count.format(announcementTotal ?? pageItems.length)} 条`},
            {id: "m-active", label: "当前页已发布", value: count.format(activeCount), tone: "ok"},
            {id: "m-draft", label: "当前页草稿", value: count.format(draftCount), tone: draftCount > 0 ? "warn" : "neutral"},
            {id: "m-popup", label: "当前页弹窗提醒", value: count.format(popupCount), tone: "violet"},
          ]}
        />
      )}
    </WorkspaceContent>
    <div className="swift-pane-table">
      <RemoteTable
        path={path}
        schema={announcement}
        columns={columns}
        rowID={row => row.id}
        activeRowID={previewing?.id}
        onRowClick={row => setPreviewing(row)}
        onTotalLoaded={setAnnouncementTotal}
        onItemsLoaded={syncLoadedItems}
        pinActions
        label="公告管理"
        revision={revision}
        empty={<EmptyState title="暂无公告" action={canWrite ? <Button size="sm" variant="outline" onClick={() => edit(0)}>新建公告</Button> : undefined} />}
      />
    </div>
    {editing !== null && <AnnouncementEditor key={editing} id={editing} onClose={() => edit(null)} onSaved={() => { edit(null); saved("公告已保存"); }} />}
    {reading && <Overlay open drawer title={reading.title + " · 阅读情况"} onClose={() => read(undefined)}>
      <RemoteTable path={base + "/" + reading.id + "/read-status"} schema={readStatus} columns={readColumns} rowID={row => row.user_id} label="阅读情况" />
    </Overlay>}
    {removing && <ConfirmDialog open title="删除公告" description={"删除「" + removing.title + "」后，用户将无法继续查阅。"} confirm="删除公告"
      busy={removal.busy} error={removal.error} onClose={() => remove(undefined)} onConfirm={() => void removal.run(async () => {
        await api(withSiteKey(base + "/" + removing.id, siteKey), empty, "DELETE");
        if (previewing?.id === removing.id) setPreviewing(undefined);
        remove(undefined);
        saved("公告已删除");
      })} />}
  </WorkspaceStage>;
}

function AnnouncementInspector({
  item,
  revision,
  canWrite,
  onClose,
  onRead,
  onEdit,
  onDelete,
}: {
  item: Announcement;
  revision: number;
  canWrite: boolean;
  onClose: () => void;
  onRead: () => void;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const siteKey = useSiteKey();
  const detailPath = withSiteKey(`/admin/announcements/${item.id}`, siteKey);
  const detail = useResource(
    () => api(detailPath, announcementDetail),
    detailPath,
    true,
    revision,
  );
  return (
    <Inspector
      open
      title={detail?.value?.title ?? item.title}
      badge={<Status value={detail?.value?.status ?? item.status} label={statuses[detail?.value?.status ?? item.status]} />}
      onClose={onClose}
      actions={
        <InlineStack density="compact">
          <Button size="icon-xs" variant="ghost" title="阅读情况" aria-label="阅读情况" onClick={onRead}><Eye /></Button>
          {canWrite && (
            <>
              <Button size="icon-xs" variant="ghost" title="编辑公告" aria-label="编辑公告" onClick={onEdit}><Pencil /></Button>
              <Button size="icon-xs" variant="ghost" title="删除公告" aria-label="删除公告" onClick={onDelete}><Trash2 /></Button>
            </>
          )}
        </InlineStack>
      }
    >
      <InsetGroup title="投放概况">
        <InsetRow label="提醒方式">{(detail?.value?.notify_mode ?? item.notify_mode) === "popup" ? "登录后弹窗" : "站内查看"}</InsetRow>
        <InsetRow label="开始时间">{(detail?.value ? detail.value.starts_at : item.starts_at) ? date(detail?.value ? detail.value.starts_at : item.starts_at) : "立即生效"}</InsetRow>
        <InsetRow label="结束时间">{(detail?.value ? detail.value.ends_at : item.ends_at) ? date(detail?.value ? detail.value.ends_at : item.ends_at) : "长期有效"}</InsetRow>
      </InsetGroup>
      <Resource state={detail}>
        {full => (
          <>
            <InsetGroup title="受众范围">
              <InsetRow label="定向条件">
                {full.targeting.any_of?.length ? `${full.targeting.any_of.length} 组条件` : "全部登录用户"}
              </InsetRow>
            </InsetGroup>
            <InsetGroup title="正文内容">
              <InsetRow label="公告正文" vertical>
                <div className="notice-reader-body">{full.content}</div>
              </InsetRow>
            </InsetGroup>
          </>
        )}
      </Resource>
    </Inspector>
  );
}

function AnnouncementEditor({id, onClose, onSaved}: {id: number; onClose: () => void; onSaved: () => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const action = useAction();
  const path = withSiteKey("/admin/announcements" + (id ? "/" + id : ""), siteKey);
  const detail = useResource(() => api(path, announcementDetail), path, Boolean(id));
  const [canSave, setCanSave] = useState(true);
  const renderForm = (item?: z.infer<typeof announcementDetail>) => (
    <AnnouncementForm
      formID={formID}
      item={item}
      busy={action.busy}
      error={action.error}
      fieldErrors={action.fieldErrors}
      onValidityChange={setCanSave}
      onSave={(data, targeting) =>
        void action.run(async () => {
          await api(path, empty, id ? "PUT" : "POST", {
            title: String(data.get("title") ?? "").trim(),
            content: String(data.get("content") ?? ""),
            status: data.get("status"),
            notify_mode: data.get("notify_mode"),
            starts_at: dateTimeInputSeconds(data.get("starts_at")) ?? 0,
            ends_at: dateTimeInputSeconds(data.get("ends_at")) ?? 0,
            targeting,
          });
          onSaved();
        })
      }
    />
  );
  return (
    <Overlay
      open
      drawer
      title={id ? "编辑公告" : "新建公告"}
      busy={action.busy}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} busy={action.busy} disabled={!canSave}>保存公告</Button>
        </>
      }
    >
      {id ? <Resource state={detail}>{renderForm}</Resource> : renderForm()}
    </Overlay>
  );
}

function AnnouncementForm({
  formID,
  item,
  onSave,
  onValidityChange,
  busy,
  error,
  fieldErrors,
}: {
  formID: string;
  item?: z.infer<typeof announcementDetail>;
  onSave: (form: FormData, targeting: {any_of: {all_of: AudienceCondition[]}[]}) => void;
  onValidityChange: (ok: boolean) => void;
  busy: boolean;
  error: string;
  fieldErrors?: Record<string, string>;
}) {
  const [groups, setGroups] = useState<AudienceCondition[][]>(() => (item?.targeting.any_of ?? []).map(g => g.all_of));
  const [targeted, setTargeted] = useState(groups.length > 0);
  const incomplete =
    targeted &&
    (groups.length === 0 ||
      groups.some(group => group.some(rule => rule.type === "subscription" && rule.group_ids.length === 0)));

  const checkValid = (isTargeted: boolean, currentGroups: AudienceCondition[][]) => {
    const incomplete =
      isTargeted &&
      (currentGroups.length === 0 ||
        currentGroups.some(group => group.some(rule => rule.type === "subscription" && rule.group_ids.length === 0)));
    onValidityChange(!incomplete);
  };

  return (
    <Form
      id={formID}
      busy={busy}
      errors={fieldErrors}
      onSubmit={event =>
        onSave(new FormData(event.currentTarget), {
          any_of: targeted ? groups.map(all_of => ({all_of})) : [],
        })
      }
    >
      <Field label="标题" name="title"><Input name="title" defaultValue={item?.title} required /></Field>
      <Field label="正文" name="content"><Textarea name="content" rows={6} defaultValue={item?.content} required /></Field>
      <FormGrid>
        <Field label="发布状态"><Select name="status" defaultValue={item?.status ?? "draft"}>
          {Object.entries(statuses).map(([value, label]) => <option value={value} key={value}>{label}</option>)}
        </Select></Field>
        <Field label="提醒方式"><Select name="notify_mode" defaultValue={item?.notify_mode ?? "silent"}>
          <option value="silent">站内查看</option><option value="popup">登录后弹窗</option>
        </Select></Field>
        <Field label="开始时间" hint="留空立即生效"><DatePicker mode="datetime" withSeconds name="starts_at" defaultValue={dateTimeInputValue(item?.starts_at)} presets={expiryDateTimePresets} /></Field>
        <Field label="结束时间" hint="留空长期有效"><DatePicker mode="datetime" withSeconds name="ends_at" defaultValue={dateTimeInputValue(item?.ends_at)} presets={expiryDateTimePresets} /></Field>
      </FormGrid>
      <Field label="投放受众">
        <Select
          value={targeted ? "targeted" : "all"}
          onChange={event => {
            const filtered = event.target.value === "targeted";
            setTargeted(filtered);
            const nextGroups = filtered && groups.length === 0 ? [[{type: "balance" as const, operator: "lt" as const, value: 0}]] : groups;
            if (nextGroups !== groups) setGroups(nextGroups);
            checkValid(filtered, nextGroups);
          }}
        >
          <option value="all">全部登录用户</option>
          <option value="targeted">按余额或订阅条件筛选</option>
        </Select>
      </Field>
      {targeted && (
        <Stack>
          <div className="muted text-fine">满足任一条件组即可收到此公告，同一条件组内需同时满足。</div>
          <AudienceRuleBuilder
            value={groups}
            onChange={next => {
              setGroups(next);
              checkValid(targeted, next);
            }}
          />
          {incomplete && <Feedback>请完善定向条件：每个订阅条件至少选择一个分组，且至少保留一组条件。</Feedback>}
        </Stack>
      )}
      <ErrorLine value={error} />
    </Form>
  );
}
