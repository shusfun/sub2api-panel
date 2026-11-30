import {useEffect, useRef, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {navigatePath} from "@/lib/navigation";
import {useAction, useResource} from "@/lib/requests";
import {Badge, Button, Feedback, InlineStack, InsetGroup, InsetRow, Overlay, RefreshButton, StepUpDialog, toast} from "@/ui";

const endpoint = "/admin/settings-tools/panel-update";
const phaseNames = ["queued", "download", "maintenance", "backup", "migrate", "switching", "starting", "recovering", "succeeded", "failed", "rolled_back", "intervention"] as const;
const phases: Record<(typeof phaseNames)[number], string> = {
  queued: "等待执行",
  download: "正在下载和校验",
  maintenance: "正在进入维护",
  backup: "正在备份数据库",
  migrate: "正在迁移数据库",
  switching: "正在切换版本",
  starting: "正在检查服务",
  recovering: "正在恢复上一版本",
  succeeded: "已更新",
  failed: "更新失败",
  rolled_back: "已恢复上一版本",
  intervention: "等待运维处理",
};

const jobSchema = z.object({
  id: z.string(),
  from: z.string(),
  to: z.string(),
  phase: z.enum(phaseNames),
  failure: z.enum([...phaseNames, "interrupted"]).optional(),
  updated_at: z.string(),
});
const statusSchema = z.object({configured: z.boolean(), job: jobSchema.optional()});
const releaseSchema = z.object({
  version: z.string(),
  url: z.string().url().startsWith("https://github.com/shusfun/sub2api-panel/releases/tag/"),
  notes: z.string(),
  availability: z.enum(["ready", "unverified", "unsupported_source", "manual"]),
  migration: z.boolean(),
});
const checkSchema = z.object({release: releaseSchema.optional()});
const panelVersionSchema = z.object({
  panel_version: z.string(),
  panel_commit: z.string(),
});

const blockReasons = {
  unverified: "发布包缺少可验证的更新文件",
  unsupported_source: "此版本尚未验证从当前版本直接升级",
  manual: "此版本需要由运维执行迁移",
} as const;

function running(job: z.infer<typeof jobSchema> | undefined) {
  return job !== undefined && !["succeeded", "failed", "rolled_back", "intervention"].includes(job.phase);
}

const sessionStepUpSchema = z.object({step_up_enabled: z.boolean().optional()});

export function PanelUpdateRows({
  version,
  commit,
  initialCheck,
  stepUpEnabled,
}: {
  version: string;
  commit: string;
  initialCheck?: z.infer<typeof checkSchema>;
  stepUpEnabled?: boolean;
}) {
  const [revision, refresh] = useState(0);
  const [submitted, setSubmitted] = useState<z.infer<typeof jobSchema>>();
  const [checked, setChecked] = useState<z.infer<typeof checkSchema> | undefined>(initialCheck);
  const [target, setTarget] = useState<z.infer<typeof releaseSchema>>();
  const check = useAction();
  const submit = useAction();
  const sessionInfo = useResource(() => api("/session", sessionStepUpSchema), "panel-update-session", stepUpEnabled === undefined);
  const requireTotp = stepUpEnabled ?? Boolean(sessionInfo?.value?.step_up_enabled);
  const status = useResource(() => api(endpoint, statusSchema), "panel-update-status", true, revision);
  const serverJob = status?.value?.job;
  const showingPrevious = serverJob && submitted && serverJob.id !== submitted.id &&
    Date.parse(serverJob.updated_at) < Date.parse(submitted.updated_at);
  const job = !serverJob || showingPrevious ? submitted : serverJob;
  const active = running(job);
  const locked = active || job?.phase === "intervention";
  const availability = checked?.release?.availability;

  const pillWatchedRef = useRef(false);
  const pillReloadedRef = useRef(false);
  if (active) pillWatchedRef.current = true;

  useEffect(() => {
    if (!pillWatchedRef.current || pillReloadedRef.current) return;
    if (job?.phase === "succeeded") {
      pillReloadedRef.current = true;
      toast(`面板已更新至 ${job.to}，正在刷新页面…`);
      const timer = window.setTimeout(() => window.location.reload(), 800);
      return () => window.clearTimeout(timer);
    }
  }, [job?.phase, job?.to]);

  useEffect(() => {
    const keepPolling = active || (pillWatchedRef.current && Boolean(status?.error));
    if (!keepPolling || status?.loading) return;
    const timer = window.setTimeout(() => refresh(value => value + 1), 2500);
    return () => window.clearTimeout(timer);
  }, [active, status?.error, status?.loading, revision]);

  function checkRelease() {
    void check.run(async () => {
      setChecked(await api(endpoint + "/release", checkSchema));
    });
  }

  return <>
    <InsetRow label="面板版本" hint={commit}>
      <InlineStack wrap>
        <span>{version}</span>
        {status?.value?.configured && <RefreshButton size="xs" variant="ghost" label="检查面板更新" busy={check.busy} disabled={locked} onClick={checkRelease} />}
      </InlineStack>
    </InsetRow>
    {status?.error && !active && <InsetRow vertical label="更新状态"><InlineStack wrap>
      <Feedback tone="error">{status.error}</Feedback>
      <RefreshButton size="xs" variant="ghost" label="重新读取更新状态" busy={status.loading} onClick={() => refresh(value => value + 1)} />
    </InlineStack></InsetRow>}
    {status?.value && !status.value.configured && <InsetRow label="更新状态">部署未启用在线更新</InsetRow>}
    {check.error && <InsetRow vertical label="检查更新"><Feedback tone="error">{check.error}</Feedback></InsetRow>}
    {!check.error && checked && !checked.release && <InsetRow label="检查更新">当前版本已是最新</InsetRow>}
    {checked?.release && <InsetRow label="可用面板版本" hint={availability && availability !== "ready" ? blockReasons[availability] : undefined}>
      <InlineStack wrap>
        <span>{checked.release.version}</span>
        <a href={checked.release.url} target="_blank" rel="noreferrer">发布说明</a>
        {availability === "ready" && <Button size="sm" variant="outline" disabled={locked || check.busy || Boolean(check.error)} onClick={() => {
          submit.clearError();
          setTarget(checked.release);
        }}>更新面板</Button>}
      </InlineStack>
    </InsetRow>}
    {job && <InsetRow label="最近一次更新" hint={job.phase === "intervention" ? "面板需要运维恢复，请查看服务器上的更新记录" : undefined}>
      <InlineStack wrap>
        <span>{job.from} → {job.to}</span>
        <Badge variant="soft" tone={job.phase === "succeeded" ? "ok" : job.failure ? "bad" : "neutral"}>{phases[job.phase]}</Badge>
        {job.failure && <span>{job.failure === "interrupted" ? "执行器曾中断" : "失败阶段 · " + phases[job.failure]}</span>}
      </InlineStack>
    </InsetRow>}
    {target && <StepUpDialog
      title={"更新面板至 " + target.version}
      labels={[
        target.migration ? "面板将备份并迁移数据库。更新期间面板短暂维护，恢复后请重新登录。" : "更新期间面板短暂维护，恢复后请重新登录。",
      ]}
      description={target.notes ? <pre className="whitespace-pre-wrap break-words">{target.notes}</pre> : undefined}
      requireTotp={requireTotp}
      critical
      confirmLabel="确认更新"
      busy={submit.busy}
      error={submit.error}
      fieldErrors={submit.fieldErrors}
      onClose={() => setTarget(undefined)}
      onConfirm={({totp}) => void submit.run(async () => {
        const queued = await api(endpoint, jobSchema, "POST", {version: target.version, totp});
        setSubmitted(queued);
        setTarget(undefined);
        setChecked(undefined);
        refresh(value => value + 1);
      })}
    />}
  </>;
}

// 左上角品牌旁的版本与更新推送入口：静默检查一次新版本，有更新时高亮提示，点击弹出更新面板。
export function RailUpdatePill({stepUpEnabled}: {stepUpEnabled?: boolean}) {
  const [open, setOpen] = useState(false);
  const [revision, refresh] = useState(0);
  const [checked, setChecked] = useState<z.infer<typeof checkSchema>>();
  const autoChecked = useRef(false);
  const versionInfo = useResource(() => api("/admin/settings-tools/system", panelVersionSchema), "rail-panel-version", true);
  const status = useResource(() => api(endpoint, statusSchema), "panel-update-status", true, revision);
  const job = status?.value?.job;
  const active = running(job);
  const configured = Boolean(status?.value?.configured);

  useEffect(() => {
    if (!configured || active || autoChecked.current) return;
    autoChecked.current = true;
    void api(endpoint + "/release", checkSchema).then(setChecked).catch(() => {});
  }, [configured, active]);

  const pillWatchedRef = useRef(false);
  const pillReloadedRef = useRef(false);
  if (active) pillWatchedRef.current = true;

  useEffect(() => {
    if (!pillWatchedRef.current || pillReloadedRef.current) return;
    if (job?.phase === "succeeded") {
      pillReloadedRef.current = true;
      toast(`面板已更新至 ${job.to}，正在刷新页面…`);
      const timer = window.setTimeout(() => window.location.reload(), 800);
      return () => window.clearTimeout(timer);
    }
  }, [job?.phase, job?.to]);

  useEffect(() => {
    const keepPolling = active || (pillWatchedRef.current && Boolean(status?.error));
    if (!keepPolling || status?.loading) return;
    const timer = window.setTimeout(() => refresh(value => value + 1), 2500);
    return () => window.clearTimeout(timer);
  }, [active, status?.error, status?.loading, revision]);

  const release = checked?.release;
  const version = versionInfo?.value?.panel_version ?? "";
  const commit = versionInfo?.value?.panel_commit ?? "";
  if (!version && !release && !active && job?.phase !== "intervention") return null;

  const tone = job?.phase === "intervention" ? "bad" : active || release ? "accent" : "muted";
  const label = job?.phase === "intervention"
    ? "需维护"
    : active
      ? "更新中"
      : release
        ? `新版本 ${release.version}`
        : `v${version}`;
  const title = job?.phase === "intervention"
    ? "面板更新需要运维介入处理，点击查看详情"
    : active
      ? `正在更新面板：${phases[job!.phase]}`
      : release
        ? `发现新版本 ${release.version}，点击查看更新`
        : `当前面板版本 ${version}，点击检查更新`;

  return (
    <>
      <Button
        size="xs"
        variant="ghost"
        className="rail-update-pill"
        data-tone={tone}
        title={title}
        aria-label={title}
        onClick={() => setOpen(true)}
      >
        {(release || active || job?.phase === "intervention") && <span className="rail-update-dot" aria-hidden="true" />}
        <span className="rail-update-text">{label}</span>
      </Button>
      <Overlay
        open={open}
        onClose={() => setOpen(false)}
        title="面板版本与更新"
        footer={
          <InlineStack justify="between">
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setOpen(false);
                navigatePath("/admin/settings?section=connection");
              }}
            >
              前往系统设置
            </Button>
            <Button size="sm" variant="outline" onClick={() => setOpen(false)}>关闭</Button>
          </InlineStack>
        }
      >
        <InsetGroup title="面板更新">
          <PanelUpdateRows version={version || "未知"} commit={commit} initialCheck={checked} stepUpEnabled={stepUpEnabled} />
        </InsetGroup>
      </Overlay>
    </>
  );
}
