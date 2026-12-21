import {useCallback, useMemo, useRef, useState} from "react";
import {
  Badge,
  Button,
  DetailSkeleton,
  EmptyState,
  Form,
  InlineStack,
  RefreshButton,
  Resource,
  SaveBar,
  StageHeader,
  Status,
  StatusDot,
  StepUpDialog,
  Tabs,
  WorkspaceStage,
  createDirtyTracker,
  toast,
  type TabItem,
} from "@/ui";
import {api, describeError} from "@/lib/http";
import {parseUsdToMicros} from "@/lib/money";
import {navigatePath, withQuery} from "@/lib/navigation";
import {useResource} from "@/lib/requests";
import {centerSessionSchema, type CenterSessionInfo} from "@/schemas/auth";
import {canActionAt} from "@/app/page-permissions";
import {
  fleetAccountDetailSchema,
  fleetCommandDispatchSchema,
  type FleetAccountDetail,
} from "@/schemas/fleet-supply";
import {hasOfficialRateDeviation, healthLabel, healthToStatusValue, useUrlSearchParams} from "../supply/supply-helpers";
import {AccountAccessTab} from "./account-access-tab";
import {AccountDispatchTab} from "./account-dispatch-tab";
import {AccountLedgerTab} from "./account-ledger-tab";
import {AccountModelsTab} from "./account-models-tab";
import {AccountOverviewTab} from "./account-overview-tab";
import {AccountProbeTab} from "./account-probe-tab";
import {CommandStatusBanner, useCommandPoller} from "./command-status";

export type AccountDetailTab = "overview" | "access" | "models" | "dispatch" | "probe" | "ledger";

const VALID_TABS = new Set<AccountDetailTab>(["overview", "access", "models", "dispatch", "probe", "ledger"]);
const SENSITIVE_PATCH_KEYS = new Set(["api_key", "base_url", "rate_micros", "proxy_name"]);

function parseTab(raw: string | null | undefined): AccountDetailTab {
  if (raw && VALID_TABS.has(raw as AccountDetailTab)) return raw as AccountDetailTab;
  return "overview";
}

function matchPathIds(): {siteKey: string; accountId: string} {
  if (typeof window === "undefined") return {siteKey: "", accountId: ""};
  const m = /^\/supply\/accounts\/([^/]+)\/([^/]+)$/.exec(window.location.pathname);
  if (!m) return {siteKey: "", accountId: ""};
  return {siteKey: decodeURIComponent(m[1]), accountId: decodeURIComponent(m[2])};
}

function buildUpdatePatch(draft: Record<string, string | boolean>, dirtyKeys: string[]): Record<string, unknown> {
  const patch: Record<string, unknown> = {};
  const groupPriorities: Array<{group_id: string; priority: number}> = [];

  for (const key of dirtyKeys) {
    const raw = draft[key];
    if (key === "rate") {
      if (typeof raw === "string") {
        const micros = parseUsdToMicros(raw, false);
        if (micros === null) throw new Error("账号倍率必须是大于等于 0 的有效数字（最多 6 位小数）。");
        patch.rate_micros = micros;
      }
    } else if (key === "window_5h_quota") {
      if (typeof raw === "string") {
        const micros = raw.trim() === "" ? null : parseUsdToMicros(raw, false);
        if (raw.trim() !== "" && micros === null) throw new Error("5 小时窗口额度格式不正确。");
        patch.window_5h_quota_micros = micros;
      }
    } else if (key === "concurrency_limit" || key === "rpm_limit" || key === "cooldown_429_sec") {
      if (typeof raw === "string") {
        const trimmed = raw.trim();
        if (trimmed === "") {
          patch[key] = null;
        } else if (/^\d+$/.test(trimmed)) {
          patch[key] = Number(trimmed);
        } else {
          throw new Error("限流参数必须为非负整数。");
        }
      }
    } else if (key.startsWith("group_priority:")) {
      const groupId = key.slice("group_priority:".length);
      if (typeof raw === "string" && /^\d+$/.test(raw.trim())) {
        groupPriorities.push({group_id: groupId, priority: Number(raw.trim())});
      } else {
        throw new Error("分组优先级必须为非负整数。");
      }
    } else if (key === "rate_sync_enabled" || key === "ledger_enabled") {
      patch[key] = Boolean(raw);
    } else if (typeof raw === "string") {
      patch[key] = raw;
    }
  }

  if (groupPriorities.length > 0) {
    patch.group_priorities = groupPriorities;
  }
  return patch;
}

function AccountDetailBody({
  detail,
  activeTab,
  session,
  onChangeTab,
  onBack,
  onNavigateSite,
  onRefresh,
}: {
  detail: FleetAccountDetail;
  activeTab: AccountDetailTab;
  session?: CenterSessionInfo | null;
  onChangeTab: (next: AccountDetailTab) => void;
  onBack: () => void;
  onNavigateSite: () => void;
  onRefresh: () => void;
}) {
  const ov = detail.overview;
  const canWrite = canActionAt(session, "pool.write", ov.site_key);
  const [formKey, setFormKey] = useState(0);
  const tracker = useMemo(() => createDirtyTracker(), []);
  const draftRef = useRef<Record<string, string | boolean>>({});
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState("");
  const [pendingPatch, setPendingPatch] = useState<Record<string, unknown> | null>(null);
  const [totpError, setTotpError] = useState("");
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleteError, setDeleteError] = useState("");
  const [deleteBusy, setDeleteBusy] = useState(false);

  const poller = useCommandPoller(ov.site_name, onRefresh);

  const actionEndpoint = `/fleet/accounts/${encodeURIComponent(ov.site_key)}/${encodeURIComponent(ov.account_id)}/actions`;

  const resetDraft = useCallback(() => {
    draftRef.current = {};
    tracker.clear();
    setSaveError("");
    setFormKey(v => v + 1);
  }, [tracker]);

  const dispatchAction = async (body: Record<string, unknown>) => {
    const res = await api(actionEndpoint, fleetCommandDispatchSchema, "POST", body);
    poller.track(res.command_id);
  };

  const commitPatch = async (patch: Record<string, unknown>, totp?: string, shouldResetDraft = true) => {
    setSaving(true);
    setSaveError("");
    setTotpError("");
    try {
      await dispatchAction({
        action: "update",
        patch,
        ...(totp ? {totp} : {}),
      });
      setPendingPatch(null);
      if (shouldResetDraft) resetDraft();
    } catch (err) {
      const msg = describeError(err);
      if (totp !== undefined) {
        setTotpError(msg);
      } else {
        setSaveError(msg);
      }
      throw err;
    } finally {
      setSaving(false);
    }
  };

  const handleFormSubmit = () => {
    const keys = tracker.getDirtyKeys();
    if (!keys.length) return;
    let patch: Record<string, unknown>;
    try {
      patch = buildUpdatePatch(draftRef.current, keys);
    } catch (err) {
      setSaveError(describeError(err));
      return;
    }
    const needsTotp = Object.keys(patch).some(k => SENSITIVE_PATCH_KEYS.has(k));
    if (needsTotp) {
      setTotpError("");
      setPendingPatch(patch);
      return;
    }
    void commitPatch(patch).catch(() => {});
  };

  const handleQuickAction = async (action: "update" | "enable" | "disable" | "test" | "sync_rate" | "sync_models", patch?: Record<string, unknown>) => {
    setSaving(true);
    setSaveError("");
    try {
      await dispatchAction({action, ...(patch ? {patch} : {})});
    } catch (err) {
      toast(describeError(err), "error");
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async ({totp}: {totp: string}) => {
    setDeleteBusy(true);
    setDeleteError("");
    try {
      const res = await api(actionEndpoint, fleetCommandDispatchSchema, "POST", {action: "delete", totp});
      setDeleteOpen(false);
      poller.track(res.command_id);
      toast(`已提交删除指令，等待 ${ov.site_name} Gate 执行`);
    } catch (err) {
      setDeleteError(describeError(err));
    } finally {
      setDeleteBusy(false);
    }
  };

  const mismatch = detail.model_compare.mismatch;
  const officialDiff = hasOfficialRateDeviation(
    detail.model_compare.rate_micros,
    detail.model_compare.effective_rate_micros,
    ov.official,
  );
  const ledgerAlert = !ov.official && detail.ledger.balance_micros !== null && detail.ledger.balance_micros < 0;

  const tabItems: TabItem<AccountDetailTab>[] = [
    {value: "overview", label: "概览"},
    {value: "access", label: "接入"},
    {value: "models", label: "模型"},
    {value: "dispatch", label: "调度与防封", badge: mismatch || officialDiff ? <StatusDot tone="warn" /> : undefined},
    {value: "probe", label: "测活与巡检"},
    {value: "ledger", label: "账本", badge: ledgerAlert ? <StatusDot tone="warn" /> : undefined},
  ];

  const statusValue = ov.status === "ok" && (mismatch || officialDiff) ? "warn" : healthToStatusValue(ov.status);
  const statusText = ov.status === "ok" && mismatch
    ? "倍率不一致"
    : ov.status === "ok" && officialDiff
      ? "倍率偏差"
      : (ov.status_text || healthLabel(ov.status));
  const busy = saving || poller.polling;

  return (
    <div className="flex flex-col flex-1 min-h-0">
      <StageHeader
        title={ov.name}
        leading={
          <InlineStack density="compact">
            <Button size="xs" variant="ghost" onClick={onBack}>货源</Button>
            <span className="muted">/</span>
            <Button size="xs" variant="ghost" onClick={onNavigateSite}>{ov.site_name}</Button>
            <span className="muted">/</span>
          </InlineStack>
        }
        meta={
          <InlineStack density="compact">
            {ov.official && <Badge variant="secondary">官号</Badge>}
            <Status value={statusValue} label={statusText} />
            <span>·</span>
            <span>{ov.platform}</span>
            {ov.group_name && <><span>·</span><span>{ov.group_name}</span></>}
          </InlineStack>
        }
        actions={
          <>
            <RefreshButton busy={busy} onClick={onRefresh} />
            {canWrite && (
              <>
                <Button size="sm" variant="outline" disabled={busy} onClick={() => void handleQuickAction("test")}>
                  测活
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => void handleQuickAction(ov.schedulable ? "disable" : "enable")}
                >
                  {ov.schedulable ? "停用调度" : "启用调度"}
                </Button>
                <Button size="sm" variant="destructive" disabled={busy} onClick={() => setDeleteOpen(true)}>
                  删除
                </Button>
              </>
            )}
          </>
        }
      />

      <WorkspaceStage>
        <CommandStatusBanner
          siteName={ov.site_name}
          command={poller.command}
          polling={poller.polling}
          pollError={poller.pollError}
        />

        <Tabs
          label="账号详情标签页"
          value={activeTab}
          items={tabItems}
          onChange={onChangeTab}
        />

        <Form key={formKey} id="fleet-account-detail-form" onSubmit={handleFormSubmit}>
          <div hidden={activeTab !== "overview"}>
            <AccountOverviewTab detail={detail} onJumpTab={onChangeTab} />
          </div>

          <div hidden={activeTab !== "access"}>
            <AccountAccessTab
              detail={detail}
              tracker={tracker}
              draftRef={draftRef}
              canWrite={canWrite}
              busy={busy}
              onReplaceKey={async (apiKey, totp) => {
                await commitPatch({api_key: apiKey}, totp, false);
              }}
              onReauthorize={() => {
                void handleQuickAction("update", {reauthorize: true});
              }}
            />
          </div>

          <div hidden={activeTab !== "models"}>
            <AccountModelsTab
              detail={detail}
              canWrite={canWrite}
              busy={busy}
              onSyncModels={payload => void handleQuickAction("sync_models", payload)}
            />
          </div>

          <div hidden={activeTab !== "dispatch"}>
            <AccountDispatchTab
              detail={detail}
              tracker={tracker}
              draftRef={draftRef}
              canWrite={canWrite}
              busy={busy}
            />
          </div>

          <div hidden={activeTab !== "probe"}>
            <AccountProbeTab
              detail={detail}
              tracker={tracker}
              draftRef={draftRef}
              canWrite={canWrite}
              busy={busy}
              onRunProbe={() => void handleQuickAction("test")}
            />
          </div>

          <div hidden={activeTab !== "ledger"}>
            <AccountLedgerTab
              detail={detail}
              tracker={tracker}
              draftRef={draftRef}
              canWrite={canWrite}
              busy={busy}
            />
          </div>

          <SaveBar
            tracker={tracker}
            busy={busy}
            error={saveError}
            onReset={resetDraft}
          />
        </Form>
      </WorkspaceStage>

      <StepUpDialog
        open={pendingPatch !== null}
        description={`本次保存包含敏感配置，确认后将由 ${ov.site_name} 的 Gate 写入。`}
        actionLabel="保存"
        busy={saving}
        error={totpError}
        onClose={() => {
          setPendingPatch(null);
          setTotpError("");
        }}
        onConfirm={({totp}) => {
          if (!pendingPatch) return;
          void commitPatch(pendingPatch, totp).catch(() => {});
        }}
      />

      <StepUpDialog
        open={deleteOpen}
        title="删除上游账号"
        description={`删除后将由 ${ov.site_name} 的 Gate 调用官方接口移除「${ov.name}」，请按住确认。`}
        confirmLabel="按住删除"
        critical
        busy={deleteBusy}
        error={deleteError}
        onClose={() => {
          setDeleteOpen(false);
          setDeleteError("");
        }}
        onConfirm={handleDelete}
      />
    </div>
  );
}

export function AccountDetailPage({
  session: sessionProp,
  siteKey: siteKeyProp,
  accountId: accountIdProp,
  tab: tabProp,
  onBack,
  onNavigateSite,
}: {
  session?: CenterSessionInfo | null;
  siteKey?: string;
  accountId?: string;
  tab?: AccountDetailTab;
  onBack?: () => void;
  onNavigateSite?: (siteKey: string) => void;
} = {}) {
  const urlParams = useUrlSearchParams();
  const pathIds = matchPathIds();
  const siteKey = siteKeyProp ?? pathIds.siteKey;
  const accountId = accountIdProp ?? pathIds.accountId;
  const activeTab = parseTab(tabProp ?? urlParams.get("tab"));
  const [revision, setRevision] = useState(0);

  const sessionState = useResource(() => api("/session", centerSessionSchema), "fleet-session", sessionProp === undefined);
  const session = sessionProp ?? sessionState?.value ?? null;

  const ready = Boolean(siteKey && accountId);
  const detailPath = `/fleet/accounts/${encodeURIComponent(siteKey)}/${encodeURIComponent(accountId)}`;
  const detailState = useResource(
    () => api(detailPath, fleetAccountDetailSchema),
    detailPath,
    ready,
    revision,
  );

  const handleTabChange = (next: AccountDetailTab) => {
    navigatePath(withQuery(`/supply/accounts/${encodeURIComponent(siteKey)}/${encodeURIComponent(accountId)}`, {tab: next}), true);
  };

  if (!ready) {
    return (
      <WorkspaceStage>
        <EmptyState title="未指定上游账号" description="请从货源列表点击具体账号进入详情页。" />
      </WorkspaceStage>
    );
  }

  return (
    <Resource
      state={detailState}
      fallback={<DetailSkeleton />}
    >
      {data => (
        <AccountDetailBody
          key={`${data.overview.site_key}:${data.overview.account_id}`}
          detail={data}
          activeTab={activeTab}
          session={session}
          onChangeTab={handleTabChange}
          onBack={() => (onBack ? onBack() : navigatePath("/supply?view=accounts"))}
          onNavigateSite={() => (onNavigateSite ? onNavigateSite(data.overview.site_key) : navigatePath(withQuery("/supply", {site: data.overview.site_key, view: "accounts"})))}
          onRefresh={() => setRevision(v => v + 1)}
        />
      )}
    </Resource>
  );
}
