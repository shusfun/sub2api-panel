import {useEffect, useId, useState} from "react";
import {Download, RotateCcw, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {
  adminBackupRowSchema, adminBackupScheduleSchema, adminBackupStorageSchema, empty,
} from "@/schemas";
import {date, formatBytes} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {navigateTo} from "@/app/route";
import {
  Button, Checkbox, ConfirmDialog, CronField, DataTable, EllipsisText, EmptyState, Field, Form, FormGrid, InlineStack, Input,
  InsetGroup, InsetRow, Overlay, PasswordInput, RefreshButton, Resource, RowActions, SaveBar, Stack, Status, StepUpDialog, Switch, Tabs, TagInput,
  WorkspaceContent, toast, useSiteKey, withSiteKey, type Column, type TabItem,
} from "@/ui";

import {UsageCleanupPanel} from "@/features/observe/usage/usage-cleanup";
import {DataManagementTab} from "./data-management-tab";
import {ImageStorageSection} from "./image-storage";

const base = "/admin/backups";
const rowSchema = adminBackupRowSchema;
const storageSchema = adminBackupStorageSchema;
const scheduleSchema = adminBackupScheduleSchema;
const downloadSchema = z.object({
  url: z.string().optional(), parts: z.array(z.object({index: z.number(), size_bytes: z.number(), url: z.string()})).optional(),
});
type Row = z.infer<typeof rowSchema>;
type Dialog = {kind: "create"} | {kind: "restore" | "delete" | "download"; row: Row};
type BackupTab = "records" | "s3" | "image-s3" | "schedule" | "agent" | "cleanup";

const BACKUP_TABS: readonly TabItem<BackupTab>[] = [
  {value: "records", label: "备份记录"},
  {value: "s3", label: "备份存储"},
  {value: "image-s3", label: "生图存储"},
  {value: "schedule", label: "定时计划"},
  {value: "agent", label: "增强备份代理"},
  {value: "cleanup", label: "用量清理任务"},
];

function normalizeBackupTab(raw: string | null): BackupTab {
  if (raw === "s3" || raw === "image-s3" || raw === "schedule" || raw === "agent" || raw === "cleanup") return raw;
  return "records";
}

export function BackupWorkspace({stepUpEnabled = true, queryString = ""}: {stepUpEnabled?: boolean; queryString?: string}) {
  const [tab, setTab] = useState<BackupTab>(() => normalizeBackupTab(new URLSearchParams(queryString).get("tab")));
  const [revision, revise] = useState(0);
  const [dialog, setDialog] = useState<Dialog>();
  const [archived, setArchived] = useState(false);
  const [expireDays, setExpireDays] = useState("14");
  const action = useAction();
  const refresh = () => revise(v => v + 1);
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("backups", siteKey).can("write");
  const basePath = withSiteKey(base, siteKey);
  const storagePath = withSiteKey(base + "/s3-config", siteKey);
  const schedulePath = withSiteKey(base + "/schedule", siteKey);
  const list = useResource(() => api(basePath, z.array(rowSchema)), basePath, true, revision);
  const storage = useResource(() => api(storagePath, storageSchema), storagePath);
  const schedule = useResource(() => api(schedulePath, scheduleSchema), schedulePath);
  const pending = list?.value?.some(row => row.status === "pending" || row.status === "running" || row.restore_status === "running");

  useEffect(() => {
    setTab(normalizeBackupTab(new URLSearchParams(queryString).get("tab")));
  }, [queryString]);

  const selectTab = (next: BackupTab) => {
    setTab(next);
    const params = Object.fromEntries(new URLSearchParams(location.search));
    if (next === "records") delete params.tab;
    else params.tab = next;
    navigateTo("backups", params, true);
  };

  useEffect(() => {
    if (!pending || dialog) return;
    const timer = window.setInterval(() => { if (!document.hidden) revise(v => v + 1); }, 5000);
    return () => window.clearInterval(timer);
  }, [pending, dialog]);

  const open = (value: Dialog) => {
    action.clearError();
    setArchived(false);
    if (value.kind === "create") setExpireDays("14");
    setDialog(value);
  };
  const done = (message: string) => { setDialog(undefined); toast(message); refresh(); };

  const columns: Column<Row>[] = [
    {id: "file", title: "备份文件", width: "primary", render: row => <EllipsisText text={row.file_name || row.id} mono />},
    {id: "status", title: "备份状态", width: "status", align: "center", render: row => row.status !== "completed" && row.progress
      ? <InlineStack density="compact" justify="center"><Status value={row.status} /><span className="muted">{row.progress}</span></InlineStack>
      : <Status value={row.status} />},
    {id: "restore", title: "恢复状态", width: "status", align: "center", hideWhenCompact: true, render: row => row.restore_status ? <Status value={row.restore_status} /> : <span className="muted">—</span>},
    {id: "size", title: "大小", width: "number", align: "number", hideWhenCompact: true, render: row => row.size_bytes ? formatBytes(row.size_bytes) : "—"},
    {id: "created", title: "开始时间", width: "time", hideWhenNarrow: true, render: row => row.started_at ? date(row.started_at) : "—"},
    {id: "expires", title: "到期时间", width: "time", hideWhenNarrow: true, render: row => row.expires_at ? date(row.expires_at) : "长期"},
    {id: "operations", title: "操作", width: "action", align: "end", render: row => <RowActions>
      {row.status === "completed" && <>
        <Button size="icon-xs" variant="ghost" title="下载备份" aria-label={`下载 ${row.file_name || row.id}`} onClick={() => open({kind: "download", row})}><Download /></Button>
        {canWrite && <Button size="icon-xs" variant="ghost" title="覆盖恢复" aria-label={`恢复 ${row.file_name || row.id}`} disabled={row.restore_status === "running"} onClick={() => open({kind: "restore", row})}><RotateCcw /></Button>}
      </>}
      {canWrite && <Button size="icon-xs" variant="ghost" title="删除备份" aria-label={`删除 ${row.file_name || row.id}`} disabled={row.status === "pending" || row.status === "running" || row.restore_status === "running"}
        onClick={() => open({kind: "delete", row})}><Trash2 /></Button>}
    </RowActions>},
  ];

  return (
    <WorkspaceContent>
      <Stack>
        <Tabs label="备份与存储分页" value={tab} onChange={selectTab} items={BACKUP_TABS} />

        {tab === "records" && (
          <InsetGroup
            title="官方数据库备份"
            actions={
              <InlineStack>
                <RefreshButton size="sm" busy={list?.loading} onClick={refresh} />
                {canWrite && <Button size="sm" onClick={() => open({kind: "create"})}>创建备份</Button>}
              </InlineStack>
            }
          >
            <Resource state={list}>
              {rows => rows.length
                ? <DataTable rows={rows} label="备份记录" columns={columns} rowID={row => row.id} />
                : <EmptyState title="暂无备份" description="先在「备份存储」配置对象存储后即可创建备份。" />}
            </Resource>
          </InsetGroup>
        )}

        {tab === "s3" && (
          <Resource state={storage}>{value => <StorageForm initial={value} stepUp={stepUpEnabled} />}</Resource>
        )}

        {tab === "image-s3" && <ImageStorageSection stepUp={stepUpEnabled} />}

        {tab === "schedule" && (
          <Resource state={schedule}>{value => <ScheduleForm initial={value} />}</Resource>
        )}

        {tab === "agent" && (
          <DataManagementTab canWrite={canWrite} stepUpEnabled={stepUpEnabled} />
        )}

        {tab === "cleanup" && (
          <UsageCleanupPanel canWrite={canWrite} />
        )}
      </Stack>

      {dialog?.kind === "create" && (
        <StepUpDialog
          title="创建数据库备份"
          confirmLabel="开始备份"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setDialog(undefined)}
          onConfirm={({totp}) =>
            void action.run(async () => {
              await api(basePath, rowSchema, "POST", {expire_days: Number(expireDays), ...(totp ? {totp} : {})});
              done("官方已开始创建数据库备份");
            })
          }
        >
          <Field label="保留期限" hint="填 0 表示永久保留">
            <Input
              name="expire_days"
              type="number"
              suffix="天"
              min={0}
              max={36500}
              value={expireDays}
              onChange={e => setExpireDays(e.currentTarget.value)}
              required
            />
          </Field>
        </StepUpDialog>
      )}

      {dialog?.kind === "restore" && (
        <StepUpDialog
          title="恢复官方数据库"
          description={`将使用备份文件「${dialog.row.file_name || dialog.row.id}」完整覆盖官方数据库，期间服务会短暂中断。`}
          requirePassword
          critical
          confirmLabel="确认覆盖恢复"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setDialog(undefined)}
          onConfirm={({totp, password}) =>
            void action.run(async () => {
              await api(withSiteKey(base + "/" + dialog.row.id + "/restore", siteKey), rowSchema, "POST", {password, ...(totp ? {totp} : {})});
              done("官方已开始恢复数据库");
            })
          }
        />
      )}

      {dialog?.kind === "delete" && (
        <ConfirmDialog
          open
          title="删除备份记录"
          description={`将删除备份「${dialog.row.file_name || dialog.row.id}」。`}
          confirm="删除备份"
          busy={action.busy}
          error={action.error}
          onClose={() => setDialog(undefined)}
          onConfirm={() =>
            void action.run(async () => {
              await api(withSiteKey(base + "/" + dialog.row.id + (archived ? "?delete_archived=true" : ""), siteKey), empty, "DELETE");
              done("备份已删除");
            })
          }
        >
          <Checkbox label="同时删除月度归档副本" checked={archived} onChange={setArchived}>同时删除月度归档副本</Checkbox>
        </ConfirmDialog>
      )}

      {dialog?.kind === "download" && <BackupDownload row={dialog.row} close={() => setDialog(undefined)} />}
    </WorkspaceContent>
  );
}

function BackupDownload({row, close}: {row: Row; close: () => void}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("backups", siteKey).can("write");
  const path = withSiteKey(base + "/" + row.id + "/download-url", siteKey);
  const [links, setLinks] = useState<z.infer<typeof downloadSchema>>();
  const action = useAction();

  if (links) {
    return (
      <Overlay open title="下载备份文件" onClose={close}>
        <InlineStack wrap>
          {links.url && <Button render={<a href={links.url} target="_blank" rel="noopener noreferrer" />}>下载完整备份</Button>}
          {links.parts?.map(part => (
            <Button variant="outline" key={part.index} render={<a href={part.url} target="_blank" rel="noopener noreferrer" />}>
              下载分片 {part.index}（{formatBytes(part.size_bytes)}）
            </Button>
          ))}
        </InlineStack>
      </Overlay>
    );
  }

  return (
    <StepUpDialog
      title="获取短期下载链接"
      labels={[row.file_name || row.id]}
      confirmLabel="获取下载链接"
      busy={action.busy}
      error={action.error}
      fieldErrors={action.fieldErrors}
      onClose={close}
      onConfirm={({totp}) =>
        void action.run(async () => {
          setLinks(await api(path, downloadSchema, "POST", totp ? {totp} : {}));
        })
      }
    />
  );
}

const storageFields = [
  ["endpoint", "端点地址"], ["region", "存储区域"], ["bucket", "存储桶"], ["access_key_id", "访问密钥 ID"], ["prefix", "对象前缀"],
] as const;

function StorageForm({initial, stepUp}: {initial: z.infer<typeof storageSchema>; stepUp: boolean}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("backups", siteKey).can("write");
  const formID = useId();
  const [saved, setSaved] = useState(initial);
  const [values, setValues] = useState(() => ({...initial, secret_access_key: ""}));
  const [confirming, setConfirming] = useState(false);
  const action = useAction();

  const dirty =
    storageFields.some(([k]) => values[k] !== saved[k]) ||
    values.force_path_style !== saved.force_path_style ||
    values.secret_access_key !== "";

  const payload = () => ({
    endpoint: values.endpoint.trim(),
    region: values.region.trim(),
    bucket: values.bucket.trim(),
    access_key_id: values.access_key_id.trim(),
    prefix: values.prefix.trim(),
    force_path_style: values.force_path_style,
    ...(values.secret_access_key ? {secret_access_key: values.secret_access_key} : {}),
  });

  const save = (totp?: string) =>
    action.run(async () => {
      const updated = await api(withSiteKey(base + "/s3-config", siteKey), storageSchema, "PUT", {...payload(), ...(totp ? {totp} : {})});
      setSaved(updated);
      setValues({...updated, secret_access_key: ""});
      setConfirming(false);
      toast("对象存储配置已保存");
    });

  return (
    <Form
      id={formID}
      busy={action.busy}
      errors={action.fieldErrors}
      onSubmit={() => {
        if (stepUp) {
          action.clearError();
          setConfirming(true);
        } else {
          void save();
        }
      }}
    >
      <InsetGroup
        title="对象存储（S3 兼容）"
        actions={
          <Button
            type="button"
            size="sm"
            variant="outline"
            busy={action.busy}
            onClick={() =>
              void action.run(async () => {
                const result = await api(withSiteKey(base + "/s3-config/test", siteKey), z.object({ok: z.boolean()}), "POST", payload());
                if (!result.ok) throw new Error("无法访问对象存储，请核对端点、存储桶和凭据。");
                toast("对象存储连接测试通过");
              })
            }
          >
            测试连接
          </Button>
        }
      >
        <InsetRow label="使用路径式寻址（Path-Style）">
          <Switch
            hideLabel
            label="使用路径式寻址"
            checked={values.force_path_style}
            onChange={force_path_style => setValues(prev => ({...prev, force_path_style}))}
          />
        </InsetRow>
      </InsetGroup>

      <FormGrid>
        {storageFields.map(([name, label]) => (
          <Field key={name} label={label} name={name}>
            <Input
              name={name}
              value={values[name]}
              onChange={e => {
                const next = e.currentTarget.value;
                setValues(prev => ({...prev, [name]: next}));
              }}
            />
          </Field>
        ))}
        <Field label="访问密钥 Secret" name="secret_access_key">
          <PasswordInput
            name="secret_access_key"
            toggleLabel="访问密钥"
            autoComplete="new-password"
            placeholder="留空保持已保存的密钥不变"
            value={values.secret_access_key}
            onChange={e => {
              const next = e.currentTarget.value;
              setValues(prev => ({...prev, secret_access_key: next}));
            }}
          />
        </Field>
      </FormGrid>

      <SaveBar
        dirty={dirty}
        busy={action.busy}
        error={!confirming ? action.error : ""}
        submitLabel="保存对象存储"
        onReset={() => { setValues({...saved, secret_access_key: ""}); action.clearError(); }}
      />

      {confirming && (
        <StepUpDialog
          title="保存对象存储配置"
          actionLabel="保存"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setConfirming(false)}
          onConfirm={({totp}) => void save(totp)}
        />
      )}
    </Form>
  );
}

const defaultCron = "0 2 * * *";

function ScheduleForm({initial}: {initial: z.infer<typeof scheduleSchema>}) {
  const siteKey = useSiteKey();
  const canWrite = usePageAccess("backups", siteKey).can("write");
  const [saved, setSaved] = useState(initial);
  const [enabled, setEnabled] = useState(initial.enabled);
  const [cronExpr, setCronExpr] = useState(initial.cron_expr || defaultCron);
  const [retainDays, setRetainDays] = useState(String(initial.retain_days));
  const [retainCount, setRetainCount] = useState(String(initial.retain_count));
  const [archive, setArchive] = useState(initial.monthly_archive?.enabled ?? false);
  const [days, setDays] = useState<string[]>(() => (initial.monthly_archive?.days ?? []).map(String));
  const [monthEnd, setMonthEnd] = useState(initial.monthly_archive?.include_month_end ?? false);
  const [archiveRetain, setArchiveRetain] = useState(String(initial.monthly_archive?.retain_count ?? 0));
  const action = useAction();

  const syncFromSaved = (next: z.infer<typeof scheduleSchema>) => {
    setEnabled(next.enabled);
    setCronExpr(next.cron_expr || defaultCron);
    setRetainDays(String(next.retain_days));
    setRetainCount(String(next.retain_count));
    setArchive(next.monthly_archive?.enabled ?? false);
    setDays((next.monthly_archive?.days ?? []).map(String));
    setMonthEnd(next.monthly_archive?.include_month_end ?? false);
    setArchiveRetain(String(next.monthly_archive?.retain_count ?? 0));
  };

  const dirty =
    enabled !== saved.enabled ||
    cronExpr !== (saved.cron_expr || defaultCron) ||
    retainDays.trim() !== String(saved.retain_days) ||
    retainCount.trim() !== String(saved.retain_count) ||
    archive !== (saved.monthly_archive?.enabled ?? false) ||
    monthEnd !== (saved.monthly_archive?.include_month_end ?? false) ||
    archiveRetain.trim() !== String(saved.monthly_archive?.retain_count ?? 0) ||
    days.join(",") !== (saved.monthly_archive?.days ?? []).join(",");

  return (
    <Form
      busy={action.busy}
      errors={action.fieldErrors}
      onSubmit={() => {
        void action.run(async () => {
          const parsedDays = days.map(Number);
          if (archive && parsedDays.some(day => !Number.isInteger(day) || day < 1 || day > 31)) {
            throw new Error("归档日期须为 1 到 31 的整数。");
          }
          const plan = enabled
            ? {
                enabled,
                cron_expr: cronExpr.trim(),
                retain_days: Number(retainDays),
                retain_count: Number(retainCount),
                monthly_archive: archive
                  ? {enabled: true, days: [...new Set(parsedDays)], include_month_end: monthEnd, retain_count: Number(archiveRetain)}
                  : {...saved.monthly_archive, enabled: false},
              }
            : {...saved, enabled};
          const updated = await api(withSiteKey(base + "/schedule", siteKey), scheduleSchema, "PUT", plan);
          setSaved(updated);
          syncFromSaved(updated);
          toast("定时备份计划已保存");
        });
      }}
    >
      <InsetGroup title="定时自动备份">
        <InsetRow label="启用定时备份"><Switch hideLabel label="启用定时备份" checked={enabled} onChange={setEnabled} /></InsetRow>
        {enabled && (
          <InsetRow label="启用月度归档"><Switch hideLabel label="启用月度归档" checked={archive} onChange={setArchive} /></InsetRow>
        )}
        {enabled && archive && (
          <InsetRow label="每月最后一天自动归档"><Switch hideLabel label="月底归档" checked={monthEnd} onChange={setMonthEnd} /></InsetRow>
        )}
      </InsetGroup>

      {enabled && (
        <>
          <Field label="备份周期">
            <CronField name="cron_expr" value={cronExpr} onChange={setCronExpr} />
          </Field>
          <FormGrid>
            <Field label="保留天数">
              <Input name="retain_days" type="number" min={0} suffix="天" placeholder="0 为不清理" value={retainDays} onChange={e => setRetainDays(e.currentTarget.value)} required />
            </Field>
            <Field label="保留份数">
              <Input name="retain_count" type="number" min={0} suffix="份" placeholder="0 为不限" value={retainCount} onChange={e => setRetainCount(e.currentTarget.value)} required />
            </Field>
          </FormGrid>
          {archive && (
            <FormGrid>
              <Field label="每月归档日（1–31）">
                <TagInput
                  value={days}
                  placeholder="输入 1–31 后回车"
                  validate={v => {
                    const n = Number(v);
                    return Number.isInteger(n) && n >= 1 && n <= 31 ? undefined : "请输入 1 到 31 之间的整数日期";
                  }}
                  onChange={setDays}
                />
              </Field>
              <Field label="保留归档份数">
                <Input name="archive_retain" type="number" min={0} suffix="份" placeholder="0 为永久保留" value={archiveRetain} onChange={e => setArchiveRetain(e.currentTarget.value)} required />
              </Field>
            </FormGrid>
          )}
        </>
      )}

      <SaveBar
        dirty={dirty}
        busy={action.busy}
        error={action.error}
        submitLabel="保存定时设置"
        onReset={() => {
          syncFromSaved(saved);
          action.clearError();
        }}
      />
    </Form>
  );
}
