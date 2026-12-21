import {useState} from "react";
import {CheckCircle2, Pencil, Play, Plus, Trash2} from "lucide-react";
import {z} from "zod";
import {api} from "@/lib/http";
import {date, formatBytes} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {
  dmAgentHealthSchema,
  dmBackupJobsListSchema,
  dmConfigSchema,
  dmDeletedSchema,
  dmS3ProfileSchema,
  dmS3ProfilesListSchema,
  dmSourceProfileSchema,
  dmSourceProfilesListSchema,
} from "@/schemas";
import {
  Badge,
  Button,
  DataTable,
  EllipsisText,
  EmptyState,
  InlineStack,
  InsetGroup,
  InsetRow,
  RefreshButton,
  Resource,
  RowActions,
  Stack,
  Status,
  StepUpDialog,
  toast,
  useSiteKey,
  withSiteKey,
  type Column,
} from "@/ui";
import {
  CreateJobDialog,
  DMConfigForm,
  dmBase,
  S3ProfileDialog,
  SourceProfileDialog,
  type S3Profile,
  type SourceProfile,
  type SourceType,
} from "./data-management-dialogs";

type AgentHealth = z.infer<typeof dmAgentHealthSchema>;
type BackupJob = z.infer<typeof dmBackupJobsListSchema>["items"][number];

type DMDialog =
  | {kind: "create-job"}
  | {kind: "source-form"; sourceType: SourceType; profile?: SourceProfile}
  | {kind: "source-delete"; profile: SourceProfile}
  | {kind: "source-activate"; profile: SourceProfile}
  | {kind: "s3-form"; profile?: S3Profile}
  | {kind: "s3-delete"; profile: S3Profile}
  | {kind: "s3-activate"; profile: S3Profile};

const reasonText: Readonly<Record<string, string>> = {
  DATA_MANAGEMENT_DEPRECATED: "当前站点官方版本已弃用增强备份代理，请使用「备份记录」与「定时计划」。",
  DATA_MANAGEMENT_AGENT_SOCKET_MISSING: "目标站点未安装增强备份代理（sub2api-datamanagementd）。",
  DATA_MANAGEMENT_AGENT_UNAVAILABLE: "无法连接目标站点的增强备份代理服务。",
};

function formatUptime(seconds?: number): string {
  if (seconds === undefined) return "—";
  if (seconds < 60) return `${seconds} 秒`;
  const mins = Math.floor(seconds / 60);
  if (mins < 60) return `${mins} 分钟`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours} 小时 ${mins % 60} 分钟`;
  const days = Math.floor(hours / 24);
  return `${days} 天 ${hours % 24} 小时`;
}

export function DataManagementTab({
  canWrite,
  stepUpEnabled,
}: {
  canWrite: boolean;
  stepUpEnabled: boolean;
}) {
  const siteKey = useSiteKey();
  const [revision, revise] = useState(0);
  const refresh = () => revise(v => v + 1);
  const healthPath = withSiteKey(`${dmBase}/agent/health`, siteKey);
  const health = useResource(() => api(healthPath, dmAgentHealthSchema), healthPath, true, revision);

  return (
    <Resource state={health}>
      {info =>
        info.enabled ? (
          <EnabledDataManagement
            info={info}
            canWrite={canWrite}
            stepUpEnabled={stepUpEnabled}
            revision={revision}
            onRefresh={refresh}
          />
        ) : (
          <InsetGroup
            title="增强备份代理"
            actions={<RefreshButton size="sm" busy={health?.loading} onClick={refresh} />}
          >
            <EmptyState
              title="该站点未部署增强备份代理"
              description={reasonText[info.reason_code ?? ""] ?? "目标站点未启用增强备份代理，请继续使用官方数据库备份。"}
            />
          </InsetGroup>
        )
      }
    </Resource>
  );
}

function EnabledDataManagement({
  info,
  canWrite,
  stepUpEnabled,
  revision,
  onRefresh,
}: {
  info: AgentHealth;
  canWrite: boolean;
  stepUpEnabled: boolean;
  revision: number;
  onRefresh: () => void;
}) {
  const siteKey = useSiteKey();
  const [dialog, setDialog] = useState<DMDialog>();
  const action = useAction();

  const configPath = withSiteKey(`${dmBase}/config`, siteKey);
  const pgPath = withSiteKey(`${dmBase}/sources/postgres/profiles`, siteKey);
  const redisPath = withSiteKey(`${dmBase}/sources/redis/profiles`, siteKey);
  const s3Path = withSiteKey(`${dmBase}/s3/profiles`, siteKey);
  const jobsPath = withSiteKey(`${dmBase}/backups`, siteKey);

  const config = useResource(() => api(configPath, dmConfigSchema), configPath, true, revision);
  const pgProfiles = useResource(() => api(pgPath, dmSourceProfilesListSchema), pgPath, true, revision);
  const redisProfiles = useResource(() => api(redisPath, dmSourceProfilesListSchema), redisPath, true, revision);
  const s3Profiles = useResource(() => api(s3Path, dmS3ProfilesListSchema), s3Path, true, revision);
  const jobs = useResource(() => api(jobsPath, dmBackupJobsListSchema), jobsPath, true, revision);

  const done = (msg: string) => {
    setDialog(undefined);
    toast(msg);
    onRefresh();
  };

  const openDialog = (next: DMDialog) => {
    action.clearError();
    setDialog(next);
  };

  const jobColumns: Column<BackupJob>[] = [
    {id: "job", title: "作业编号", width: "primary", render: row => <EllipsisText text={row.job_id} mono />},
    {id: "type", title: "类型", width: "short", render: row => <Badge>{row.backup_type}</Badge>},
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
    {
      id: "artifact",
      title: "产物",
      width: "text",
      hideWhenCompact: true,
      render: row =>
        row.artifact?.file_name
          ? `${row.artifact.file_name}（${formatBytes(row.artifact.size_bytes)}）`
          : row.artifact?.size_bytes
            ? formatBytes(row.artifact.size_bytes)
            : "—",
    },
    {
      id: "started",
      title: "开始时间",
      width: "time",
      hideWhenNarrow: true,
      render: row => (row.started_at ? date(row.started_at) : "—"),
    },
    {
      id: "summary",
      title: "摘要",
      width: "text",
      hideWhenNarrow: true,
      render: row => row.error_summary ? <EllipsisText text={row.error_summary} /> : <span className="muted">—</span>,
    },
  ];

  const sourceColumns = (sourceType: SourceType): Column<SourceProfile>[] => [
    {id: "id", title: "配置档", width: "primary", render: row => <EllipsisText text={row.name || row.profile_id} />},
    {id: "key", title: "标识", width: "short", hideWhenCompact: true, render: row => <EllipsisText text={row.profile_id} mono />},
    {
      id: "target",
      title: "连接目标",
      width: "text",
      render: row =>
        sourceType === "postgres"
          ? `${row.config.host || "—"}:${row.config.port || 5432}/${row.config.database || "—"}`
          : `${row.config.addr || "—"} (DB ${row.config.db})`,
    },
    {
      id: "secret",
      title: "密码",
      width: "status",
      align: "center",
      hideWhenCompact: true,
      render: row => <Badge tone={row.password_configured ? "ok" : "neutral"}>{row.password_configured ? "已配置" : "未配置"}</Badge>,
    },
    {
      id: "active",
      title: "状态",
      width: "status",
      align: "center",
      render: row => <Badge tone={row.is_active ? "info" : "neutral"}>{row.is_active ? "当前启用" : "备用"}</Badge>,
    },
    {
      id: "ops",
      title: "操作",
      width: "action",
      align: "end",
      render: row =>
        canWrite ? (
          <RowActions>
            {!row.is_active && (
              <Button size="icon-xs" variant="ghost" title="设为启用" aria-label={`启用 ${row.profile_id}`} onClick={() => openDialog({kind: "source-activate", profile: row})}>
                <CheckCircle2 />
              </Button>
            )}
            <Button size="icon-xs" variant="ghost" title="编辑" aria-label={`编辑 ${row.profile_id}`} onClick={() => openDialog({kind: "source-form", sourceType, profile: row})}>
              <Pencil />
            </Button>
            <Button size="icon-xs" variant="ghost" title="删除" aria-label={`删除 ${row.profile_id}`} onClick={() => openDialog({kind: "source-delete", profile: row})}>
              <Trash2 />
            </Button>
          </RowActions>
        ) : null,
    },
  ];

  const s3Columns: Column<S3Profile>[] = [
    {id: "name", title: "配置档", width: "primary", render: row => <EllipsisText text={row.name || row.profile_id} />},
    {id: "bucket", title: "存储桶", width: "text", render: row => `${row.s3.bucket || "—"} (${row.s3.region || "—"})`},
    {
      id: "secret",
      title: "密钥",
      width: "status",
      align: "center",
      hideWhenCompact: true,
      render: row => <Badge tone={row.secret_access_key_configured ? "ok" : "neutral"}>{row.secret_access_key_configured ? "已配置" : "未配置"}</Badge>,
    },
    {
      id: "active",
      title: "状态",
      width: "status",
      align: "center",
      render: row => <Badge tone={row.is_active ? "info" : "neutral"}>{row.is_active ? "当前启用" : "备用"}</Badge>,
    },
    {
      id: "ops",
      title: "操作",
      width: "action",
      align: "end",
      render: row =>
        canWrite ? (
          <RowActions>
            {!row.is_active && (
              <Button size="icon-xs" variant="ghost" title="设为启用" aria-label={`启用 ${row.profile_id}`} onClick={() => openDialog({kind: "s3-activate", profile: row})}>
                <CheckCircle2 />
              </Button>
            )}
            <Button size="icon-xs" variant="ghost" title="编辑" aria-label={`编辑 ${row.profile_id}`} onClick={() => openDialog({kind: "s3-form", profile: row})}>
              <Pencil />
            </Button>
            <Button size="icon-xs" variant="ghost" title="删除" aria-label={`删除 ${row.profile_id}`} onClick={() => openDialog({kind: "s3-delete", profile: row})}>
              <Trash2 />
            </Button>
          </RowActions>
        ) : null,
    },
  ];

  return (
    <Stack>
      <InsetGroup
        title="增强备份代理状态"
        actions={
          <InlineStack>
            <RefreshButton size="sm" busy={jobs?.loading} onClick={onRefresh} />
            {canWrite && (
              <Button size="sm" onClick={() => openDialog({kind: "create-job"})}>
                <Play aria-hidden />
                创建备份作业
              </Button>
            )}
          </InlineStack>
        }
      >
        <InsetRow label="运行状态">
          <InlineStack density="compact">
            <Status value={info.status} />
            {info.version && <Badge>{info.version}</Badge>}
          </InlineStack>
        </InsetRow>
        <InsetRow label="运行时长">{formatUptime(info.uptime_seconds)}</InsetRow>
      </InsetGroup>

      <InsetGroup title="增强备份作业">
        <Resource state={jobs}>
          {data =>
            data.items.length ? (
              <DataTable rows={data.items} columns={jobColumns} rowID={r => r.job_id} label="增强备份作业" />
            ) : (
              <EmptyState title="暂无增强备份作业" description="点击右上角「创建备份作业」开始执行 PostgreSQL、Redis 或全量备份。" />
            )
          }
        </Resource>
      </InsetGroup>

      <InsetGroup
        title="PostgreSQL 源配置档"
        actions={
          canWrite ? (
            <Button size="sm" variant="outline" onClick={() => openDialog({kind: "source-form", sourceType: "postgres"})}>
              <Plus aria-hidden />
              新增配置档
            </Button>
          ) : null
        }
      >
        <Resource state={pgProfiles}>
          {data =>
            data.items.length ? (
              <DataTable rows={data.items} columns={sourceColumns("postgres")} rowID={r => r.profile_id} label="PostgreSQL 源配置档" />
            ) : (
              <EmptyState title="暂无 PostgreSQL 源配置档" />
            )
          }
        </Resource>
      </InsetGroup>

      <InsetGroup
        title="Redis 源配置档"
        actions={
          canWrite ? (
            <Button size="sm" variant="outline" onClick={() => openDialog({kind: "source-form", sourceType: "redis"})}>
              <Plus aria-hidden />
              新增配置档
            </Button>
          ) : null
        }
      >
        <Resource state={redisProfiles}>
          {data =>
            data.items.length ? (
              <DataTable rows={data.items} columns={sourceColumns("redis")} rowID={r => r.profile_id} label="Redis 源配置档" />
            ) : (
              <EmptyState title="暂无 Redis 源配置档" />
            )
          }
        </Resource>
      </InsetGroup>

      <InsetGroup
        title="S3 存储配置档"
        actions={
          canWrite ? (
            <Button size="sm" variant="outline" onClick={() => openDialog({kind: "s3-form"})}>
              <Plus aria-hidden />
              新增 S3 配置档
            </Button>
          ) : null
        }
      >
        <Resource state={s3Profiles}>
          {data =>
            data.items.length ? (
              <DataTable rows={data.items} columns={s3Columns} rowID={r => r.profile_id} label="S3 存储配置档" />
            ) : (
              <EmptyState title="暂无 S3 存储配置档" />
            )
          }
        </Resource>
      </InsetGroup>

      <Resource state={config}>
        {cfg => (
          <DMConfigForm
            initial={cfg}
            canWrite={canWrite}
            stepUp={stepUpEnabled}
            onSaved={onRefresh}
          />
        )}
      </Resource>

      {dialog?.kind === "create-job" && (
        <CreateJobDialog
          pgItems={pgProfiles?.value?.items ?? []}
          redisItems={redisProfiles?.value?.items ?? []}
          s3Items={s3Profiles?.value?.items ?? []}
          onClose={() => setDialog(undefined)}
          onCreated={() => done("已提交增强备份作业")}
        />
      )}

      {dialog?.kind === "source-form" && (
        <SourceProfileDialog
          sourceType={dialog.sourceType}
          existing={dialog.profile}
          onClose={() => setDialog(undefined)}
          onSaved={() => done(dialog.profile ? "源配置档已更新" : "源配置档已创建")}
        />
      )}

      {dialog?.kind === "source-activate" && (
        <StepUpDialog
          title="启用源配置档"
          description={`将「${dialog.profile.name || dialog.profile.profile_id}」设为当前 ${dialog.profile.source_type} 备份源。`}
          confirmLabel="确认启用"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setDialog(undefined)}
          onConfirm={({totp}) =>
            void action.run(async () => {
              await api(
                withSiteKey(`${dmBase}/sources/${dialog.profile.source_type}/profiles/${dialog.profile.profile_id}/activate`, siteKey),
                dmSourceProfileSchema,
                "POST",
                totp ? {totp} : {},
              );
              done("已切换当前源配置档");
            })
          }
        />
      )}

      {dialog?.kind === "source-delete" && (
        <StepUpDialog
          title="删除源配置档"
          description={`确定删除配置档「${dialog.profile.name || dialog.profile.profile_id}」吗？`}
          critical
          confirmLabel="确认删除"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setDialog(undefined)}
          onConfirm={({totp}) =>
            void action.run(async () => {
              const q = totp ? `?totp=${encodeURIComponent(totp)}` : "";
              await api(
                withSiteKey(`${dmBase}/sources/${dialog.profile.source_type}/profiles/${dialog.profile.profile_id}${q}`, siteKey),
                dmDeletedSchema,
                "DELETE",
              );
              done("源配置档已删除");
            })
          }
        />
      )}

      {dialog?.kind === "s3-form" && (
        <S3ProfileDialog
          existing={dialog.profile}
          onClose={() => setDialog(undefined)}
          onSaved={() => done(dialog.profile ? "S3 配置档已更新" : "S3 配置档已创建")}
        />
      )}

      {dialog?.kind === "s3-activate" && (
        <StepUpDialog
          title="启用 S3 配置档"
          description={`将「${dialog.profile.name || dialog.profile.profile_id}」设为当前默认 S3 目标。`}
          confirmLabel="确认启用"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setDialog(undefined)}
          onConfirm={({totp}) =>
            void action.run(async () => {
              await api(
                withSiteKey(`${dmBase}/s3/profiles/${dialog.profile.profile_id}/activate`, siteKey),
                dmS3ProfileSchema,
                "POST",
                totp ? {totp} : {},
              );
              done("已切换当前 S3 配置档");
            })
          }
        />
      )}

      {dialog?.kind === "s3-delete" && (
        <StepUpDialog
          title="删除 S3 配置档"
          description={`确定删除 S3 配置档「${dialog.profile.name || dialog.profile.profile_id}」吗？`}
          critical
          confirmLabel="确认删除"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => setDialog(undefined)}
          onConfirm={({totp}) =>
            void action.run(async () => {
              const q = totp ? `?totp=${encodeURIComponent(totp)}` : "";
              await api(
                withSiteKey(`${dmBase}/s3/profiles/${dialog.profile.profile_id}${q}`, siteKey),
                dmDeletedSchema,
                "DELETE",
              );
              done("S3 配置档已删除");
            })
          }
        />
      )}
    </Stack>
  );
}
