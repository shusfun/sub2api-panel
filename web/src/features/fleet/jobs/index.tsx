import {useEffect, useMemo, useState} from "react";
import {api} from "@/lib/http";
import {useAction, useResource} from "@/lib/requests";
import {type CenterSessionInfo} from "@/schemas";
import {canActionAny, canActionAt} from "@/app/page-permissions";
import {fleetSitesResponseSchema} from "@/schemas/fleet-sites";
import {
  fleetJobDetailSchema, fleetJobExecuteResponseSchema, fleetJobPlanResponseSchema,
  fleetJobRetryResponseSchema, fleetJobsResponseSchema,
  type FleetJobPlanResponse, type FleetJobSummary,
} from "@/schemas/fleet-jobs";
import {
  Badge, DataTable, EmptyState, ErrorLine, RefreshButton, StepUpDialog, toast,
  type Column, type SiteScope,
} from "@/ui";
import {
  buildFleetApiUrl, FleetPageHeader, FleetSectionHead, formatTimeAgo, scopeQueryEntries,
} from "../shared";
import {JOB_OPERATIONS, operationLabel} from "./job-constants";
import {ExecuteStep, OperationStep, PreviewStep, SitesStep} from "./job-wizard-steps";

const STEP_TITLES = ["选择操作", "选择站点", "预览差异", "执行"] as const;
const TERMINAL_JOB_STATUSES = new Set(["succeeded", "failed", "completed", "cancelled", "partial_failed"]);

export function JobsPage({
  session,
  scope,
  params,
}: {
  session: CenterSessionInfo;
  scope: SiteScope;
  params: URLSearchParams;
}) {
  const initialOp = params.get("op");
  const validInitialOp = JOB_OPERATIONS.some(o => o.value === initialOp) ? initialOp! : JOB_OPERATIONS[0].value;
  const [step, setStep] = useState<0 | 1 | 2 | 3>(0);
  const [operation, setOperation] = useState(validInitialOp);
  const [selectedSites, setSelectedSites] = useState<string[]>(() => {
    const presetSite = params.get("site");
    return presetSite ? [presetSite] : [];
  });
  const [plan, setPlan] = useState<FleetJobPlanResponse>();
  const [activeJobId, setActiveJobId] = useState<string>();
  const [stepUpOpen, setStepUpOpen] = useState(false);
  const [retryingSiteId, setRetryingSiteId] = useState<string>();
  const [jobsRevision, setJobsRevision] = useState(0);
  const [detailRevision, setDetailRevision] = useState(0);

  const planAction = useAction();
  const execAction = useAction();
  const retryAction = useAction();

  const canBatchAny = canActionAny(session, "batch.execute");
  const canPlanSelected = selectedSites.length > 0 && selectedSites.every(sk =>
    canActionAt(session, "batch.execute", sk),
  );
  const canExecutePlan = Boolean(
    plan && plan.items.length > 0 && plan.items.every(item =>
      canActionAt(session, "batch.execute", item.site_key),
    ),
  );
  const canRetrySite = (siteKey: string) => canActionAt(session, "batch.execute", siteKey);

  const sitesPath = useMemo(
    () => buildFleetApiUrl("/fleet/sites", {filter: "all", ...scopeQueryEntries(scope)}),
    [scope],
  );
  const sitesRes = useResource(() => api(sitesPath, fleetSitesResponseSchema), sitesPath, true);
  const jobsRes = useResource(() => api("/fleet/jobs", fleetJobsResponseSchema), "fleet-jobs", true, jobsRevision);
  const jobDetailRes = useResource(
    () => api(`/fleet/jobs/${encodeURIComponent(activeJobId!)}`, fleetJobDetailSchema),
    `fleet-job:${activeJobId ?? ""}`,
    Boolean(activeJobId),
    detailRevision,
  );

  const jobDetail = jobDetailRes?.value;
  const isJobActive = Boolean(activeJobId && (!jobDetail || !TERMINAL_JOB_STATUSES.has(jobDetail.status)));

  useEffect(() => {
    if (step !== 3 || !isJobActive) return;
    const timer = window.setTimeout(() => setDetailRevision(r => r + 1), 2500);
    return () => window.clearTimeout(timer);
  }, [detailRevision, isJobActive, step]);

  const generatePlan = () => void planAction.run(async () => {
    const nextPlan = await api("/fleet/jobs/plan", fleetJobPlanResponseSchema, "POST", {
      operation,
      params: {},
      sites: selectedSites,
    });
    setPlan(nextPlan);
    setStep(2);
  });

  const executePlan = ({totp}: {totp: string}) => {
    if (!plan) return;
    void execAction.run(async () => {
      const res = await api(`/fleet/jobs/${encodeURIComponent(plan.plan_id)}/execute`, fleetJobExecuteResponseSchema, "POST", {totp});
      setStepUpOpen(false);
      setActiveJobId(res.job_id);
      setStep(3);
      setJobsRevision(r => r + 1);
      toast("批量任务已提交执行");
    });
  };

  const retrySite = (siteId: string) => {
    if (!activeJobId) return;
    setRetryingSiteId(siteId);
    void retryAction.run(async () => {
      try {
        await api(
          `/fleet/jobs/${encodeURIComponent(activeJobId)}/items/${encodeURIComponent(siteId)}/retry`,
          fleetJobRetryResponseSchema,
          "POST",
          {},
        );
        setDetailRevision(r => r + 1);
        toast("已重新下发该站点指令");
      } finally {
        setRetryingSiteId(undefined);
      }
    });
  };

  const resetWizard = () => {
    setStep(0);
    setPlan(undefined);
    setActiveJobId(undefined);
    planAction.clearError();
    execAction.clearError();
    retryAction.clearError();
  };

  const recentColumns = useMemo<Column<FleetJobSummary>[]>(() => [
    {
      id: "operation",
      title: "任务",
      width: "primary",
      grow: true,
      render: row => (
        <div className="fleet-cell-stack">
          <span className="fleet-cell-name">{operationLabel(row.operation)}</span>
          <span className="fleet-cell-sub code-mono">{row.id}</span>
        </div>
      ),
    },
    {
      id: "sites",
      title: "站点",
      width: "short",
      render: row => <span className="weir-digits">{row.total} 个站点</span>,
    },
    {
      id: "result",
      title: "结果",
      width: "status",
      render: row => {
        if (row.failed > 0) {
          return <Badge variant="soft" tone="warn">{row.succeeded} 成功 · {row.failed} 失败</Badge>;
        }
        if (row.waiting > 0) {
          return <Badge variant="soft" tone="info">{row.waiting} 等待中</Badge>;
        }
        if (row.status === "succeeded" || row.status === "completed") {
          return <Badge variant="soft" tone="ok">全部成功</Badge>;
        }
        if (row.status === "failed") {
          return <Badge variant="soft" tone="bad">失败</Badge>;
        }
        return <Badge variant="soft" tone="info">{row.status}</Badge>;
      },
    },
    {
      id: "time",
      title: "时间",
      width: "time",
      align: "end",
      render: row => (
        <span className="muted">
          {row.created_at > 0 ? formatTimeAgo(new Date(row.created_at * 1000).toISOString()) : "—"}
        </span>
      ),
    },
  ], []);

  return (
    <div className="fleet-page">
      <FleetPageHeader
        title="批量任务"
        summary="先预览每个站点会变什么，确认后由各站 Gate 执行。"
        actions={
          <RefreshButton
            busy={Boolean(jobsRes?.loading || jobDetailRes?.loading)}
            onClick={() => {
              setJobsRevision(r => r + 1);
              if (activeJobId) setDetailRevision(r => r + 1);
            }}
          />
        }
      />

      <ol className="fleet-steps" aria-label="批量任务向导步骤">
        {STEP_TITLES.map((title, idx) => (
          <li key={title} className="fleet-step" data-state={idx === step ? "active" : idx < step ? "done" : "pending"}>
            <span className="fleet-step-index weir-digits">{idx + 1}</span>
            <span>{title}</span>
          </li>
        ))}
      </ol>

      <ErrorLine value={planAction.error || execAction.error || retryAction.error} />

      {step === 0 && (
        <OperationStep
          operation={operation}
          canBatch={canBatchAny}
          onChange={setOperation}
          onNext={() => setStep(1)}
        />
      )}

      {step === 1 && (
        <SitesStep
          sites={sitesRes?.value?.items ?? []}
          selectedIds={selectedSites}
          loading={Boolean(sitesRes?.loading)}
          planning={planAction.busy}
          canPlan={canPlanSelected}
          canSelectSite={canRetrySite}
          onChangeSelected={setSelectedSites}
          onBack={() => setStep(0)}
          onPlan={generatePlan}
        />
      )}

      {step === 2 && plan && (
        <PreviewStep
          plan={plan}
          canExecute={canExecutePlan}
          stepUpEnabled={session.step_up_enabled}
          onBack={() => setStep(1)}
          onExecute={() => { execAction.clearError(); setStepUpOpen(true); }}
        />
      )}

      {step === 3 && (
        <ExecuteStep
          detail={jobDetail}
          loading={Boolean(jobDetailRes?.loading && !jobDetail)}
          retryingSiteId={retryingSiteId}
          canRetrySite={canRetrySite}
          onRetry={retrySite}
          onNewJob={resetWizard}
        />
      )}

      <section className="fleet-section">
        <FleetSectionHead title="最近任务" />
        <ErrorLine value={jobsRes?.error ?? ""} />
        <div className="fleet-card fleet-card-flush">
          <DataTable
            label="最近批量任务"
            columns={recentColumns}
            rows={jobsRes?.value?.items ?? []}
            rowID={row => row.id}
            onRowClick={row => { setActiveJobId(row.id); setStep(3); }}
            empty={<EmptyState title="暂无历史批量任务" description="完成向导提交后将在此展示执行记录。" />}
          />
        </div>
      </section>

      <StepUpDialog
        open={stepUpOpen}
        title="执行批量任务"
        description={`将执行「${operationLabel(operation)}」，影响 ${plan?.items.length ?? 0} 个站点。`}
        actionLabel="执行"
        busy={execAction.busy}
        error={execAction.error}
        fieldErrors={execAction.fieldErrors}
        onClose={() => { setStepUpOpen(false); execAction.clearError(); }}
        onConfirm={executePlan}
      />
    </div>
  );
}
