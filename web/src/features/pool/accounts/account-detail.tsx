import {useMemo, useState} from "react";
import {Boxes, ExternalLink, Wrench} from "lucide-react";
import {api} from "@/lib/http";
import {account, accountBalance, accountQuota, accountStatsSummary, empty} from "@/schemas";
import {compactTokens, count, percent, relativeUntil} from "@/lib/format";
import {money, moneyMicros} from "@/lib/money";
import {useModelCatalog} from "@/lib/model-catalog";
import {invalidateResourceCache, useAction, useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {
  Button,
  ConfirmDialog,
  DetailHeader,
  DetailSkeleton,
  EmptyState,
  ErrorLine,
  InlineStack,
  InsetGroup,
  InsetRow,
  MeterBar,
  MetricStrip,
  MiniPills,
  MoreActions,
  PlatformBadge,
  Resource,
  Stack,
  Status,
  Tabs,
  WorkspaceContent,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";
import {AddAccountDialog} from "./account-add-dialog";
import {AccountConfigForm} from "./account-config";
import {AccountPrivacyAction, ShadowAccountAction} from "./account-privacy";
import {AccountLedger} from "./account-ledger";
import {AccountGuardForm} from "./account-guard";
import {canRefreshBalance, isQuotaCapable, resolveAccountJumpURL} from "./account-helpers";
import {AccountModelsDialog} from "./account-overlays";
import {AccountProbeSection, AccountScheduledTests} from "./account-probe";

type AccountTab = "config" | "guard" | "ledger" | "probe";

function normalizeTab(raw: string | null): AccountTab {
  if (raw === "guard") return "guard";
  if (raw === "ledger") return "ledger";
  if (raw === "probe" || raw === "health") return "probe";
  return "config";
}

export function AccountDetailWorkspace({id, queryString}: {id: number; queryString: string}) {
  const [revision, revise] = useState(0);
  const params = useMemo(() => Object.fromEntries(new URLSearchParams(queryString)), [queryString]);
  const activeTab = normalizeTab(params.tab ?? null);

  const back = () => {
    const listParams = {...params};
    delete listParams.tab;
    delete listParams.detail;
    navigateTo("accounts", listParams);
  };

  const selectTab = (next: AccountTab) => {
    if (next === activeTab && params.tab === next) return;
    navigateTo("accounts", {...params, detail: id, tab: next});
  };

  return (
    <AccountDetailPage
      id={id}
      revision={revision}
      activeTab={activeTab}
      onSelectTab={selectTab}
      onBack={back}
      onChanged={() => {
        invalidateResourceCache("/admin/accounts");
        invalidateResourceCache("admin-overview");
        revise(n => n + 1);
      }}
      onDeleted={() => {
        invalidateResourceCache("/admin/accounts");
        invalidateResourceCache(`acc-detail-${id}`);
        invalidateResourceCache(`acc-quota-${id}-`);
        invalidateResourceCache(`acc-stats-${id}-`);
        invalidateResourceCache("admin-overview");
        back();
      }}
    />
  );
}

function AccountDetailPage({
  id,
  revision,
  activeTab,
  onSelectTab,
  onBack,
  onChanged,
  onDeleted,
}: {
  id: number;
  revision: number;
  activeTab: AccountTab;
  onSelectTab: (next: AccountTab) => void;
  onBack: () => void;
  onChanged: () => void;
  onDeleted: () => void;
}) {
  const siteKey = useSiteKey();
  const [quotaSource, setQuotaSource] = useState<"passive" | "active">("passive");
  const [statsDays, setStatsDays] = useState<"1" | "7" | "30">("7");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [reauthOpen, setReauthOpen] = useState(false);
  const [modelsOpen, setModelsOpen] = useState(false);

  const detailPath = withSiteKey(`/admin/accounts/${id}`, siteKey);
  const quotaPath = withSiteKey(`/admin/accounts/${id}/quota?source=${quotaSource}`, siteKey);
  const statsPath = withSiteKey(`/admin/accounts/${id}/stats?days=${statsDays}`, siteKey);
  const detail = useResource(() => api(detailPath, account), detailPath, true, revision);
  const quota = useResource(() => api(quotaPath, accountQuota), quotaPath, true, revision);
  const models = useModelCatalog(withSiteKey(`/admin/accounts/${id}/models`, siteKey), revision, activeTab === "probe", true);
  const stats = useResource(
    () => api(statsPath, accountStatsSummary),
    statsPath,
    true,
    revision,
  );
  const op = useAction();
  const del = useAction();

  return (
    <WorkspaceContent>
      <Resource
        state={detail}
        fallback={<DetailSkeleton />}
        notFound={
          <EmptyState
            title="未找到该账号"
            action={<Button size="sm" variant="outline" onClick={onBack}>返回上游账号列表</Button>}
          />
        }
      >
        {acc => {
          const jumpURL = resolveAccountJumpURL(acc);
          const windows = [
            {label: "5 小时", win: quota?.value?.five_hours ?? null},
            {label: "7 天", win: quota?.value?.week ?? null},
            ...(quota?.value?.sonnet_week ? [{label: "Sonnet 7d", win: quota.value.sonnet_week}] : []),
            ...(quota?.value?.gemini_daily ? [{label: "日配额", win: quota.value.gemini_daily}] : []),
            ...(quota?.value?.gemini_pro_daily ? [{label: "Pro 日", win: quota.value.gemini_pro_daily}] : []),
            ...(quota?.value?.thirty_day ? [{label: "30 天", win: quota.value.thirty_day}] : []),
          ];
          const balanceValue = acc.ledger?.balance_micros != null
            ? moneyMicros(acc.ledger.balance_micros)
            : acc.balance
              ? acc.balance.balances && acc.balance.balances.length > 1
                ? acc.balance.balances.map(b => moneyMicros(b.balance_micros)).join(" · ")
                : moneyMicros(acc.balance.balance_micros)
              : null;

          return (
            <Stack>
              <DetailHeader
                backLabel="返回上游账号"
                title={acc.name}
                badges={<><PlatformBadge platform={acc.platform} type={acc.type} /><Status value={acc.status} /></>}
                onBack={onBack}
                actions={
                  <InlineStack wrap>
                    {jumpURL && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => window.open(jumpURL, "_blank", "noopener,noreferrer")}
                      >
                        <ExternalLink aria-hidden />打开上游站点
                      </Button>
                    )}
                    <Button size="sm" variant="outline" onClick={() => setModelsOpen(true)}>
                      <Boxes aria-hidden />可用模型
                    </Button>
                    <MoreActions keepMounted label={`${acc.name} 的更多操作`}>
                      <AccountPrivacyAction accountId={acc.id} onChanged={onChanged} />
                      <ShadowAccountAction accountId={acc.id} platform={acc.platform} type={acc.type} onChanged={onChanged} />
                    </MoreActions>
                  </InlineStack>
                }
              />

              <MetricStrip
                items={[
                  {
                    id: "conc",
                    label: "当前并发",
                    value: `${acc.current_concurrency} / ${acc.concurrency || "不限"}`,
                  },
                  {
                    id: "prio",
                    label: "优先级 / 倍率",
                    value: `P${acc.priority} · ×${acc.rate_multiplier}`,
                  },
                  {
                    id: "bal",
                    label: acc.ledger?.balance_micros != null ? "账本余额" : "渠道余额",
                    value: balanceValue,
                    hint: acc.ledger?.runway_hours != null ? `可撑约 ${Math.round(acc.ledger.runway_hours)}h` : undefined,
                  },
                  {
                    id: "stats",
                    label: statsDays === "1" ? "今日消耗" : `近 ${statsDays} 天`,
                    value: stats?.value ? moneyMicros(stats.value.summary.total_cost_micros) : null,
                    hint: stats?.value ? `${count.format(stats.value.summary.total_requests)} 次 · ${compactTokens(stats.value.summary.total_tokens)}` : undefined,
                  },
                ]}
                trailing={
                  <MiniPills
                    label="统计天数"
                    value={statsDays}
                    options={[["1", "今日"], ["7", "7d"], ["30", "30d"]] as const}
                    onChange={setStatsDays}
                  />
                }
              />

              <InsetGroup title="快捷维护">
                <InsetRow label="状态与凭据" vertical>
                  <InlineStack wrap>
                    <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(withSiteKey(`/admin/accounts/${acc.id}/recover`, siteKey), account, "POST", {}); toast("已恢复账号运行状态"); onChanged(); })}>
                      <Wrench aria-hidden />一键恢复
                    </Button>
                    <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(withSiteKey(`/admin/accounts/${acc.id}/clear-error`, siteKey), account, "POST", {}); toast("已清除错误标记"); onChanged(); })}>
                      清异常
                    </Button>
                    <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(withSiteKey(`/admin/accounts/${acc.id}/clear-rate-limit`, siteKey), account, "POST", {}); toast("已清除限流状态"); onChanged(); })}>
                      清限流
                    </Button>
                    <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(withSiteKey(`/admin/accounts/${acc.id}/temp-unschedulable`, siteKey), empty, "DELETE"); toast("已解除临时冷却"); onChanged(); })}>
                      解冷却
                    </Button>
                    <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(withSiteKey(`/admin/accounts/${acc.id}/refresh`, siteKey), account, "POST", {}); toast("已刷新上游凭据"); onChanged(); })}>
                      刷 Token
                    </Button>
                    {canRefreshBalance(acc) && (
                      <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(withSiteKey(`/admin/accounts/${acc.id}/balance`, siteKey), accountBalance, "POST", {}); toast("已刷新上游渠道余额"); onChanged(); })}>
                        刷余额
                      </Button>
                    )}
                    {(acc.type === "oauth" || acc.type === "setup-token") && (
                      <Button size="xs" variant="outline" onClick={() => setReauthOpen(true)}>重授权</Button>
                    )}
                    <Button size="xs" variant="ghost" onClick={() => navigateTo("usage", {site: siteKey, account: acc.id})}>查账单</Button>
                  </InlineStack>
                </InsetRow>
              </InsetGroup>

              {isQuotaCapable(acc, quota?.value) && (
                <InsetGroup
                  title="配额水位"
                  actions={
                    <Button size="xs" variant="ghost" onClick={() => setQuotaSource(prev => (prev === "passive" ? "active" : "passive"))}>
                      {quotaSource === "passive" ? "主动探测" : "被动快照"}
                    </Button>
                  }
                >
                  {windows.map(w => (
                    <InsetRow key={w.label} label={w.label} hint={w.win?.resets_at ? `重置于 ${relativeUntil(w.win.resets_at)}` : undefined}>
                      <MeterBar size="sm" value={w.win?.percent_used ?? null} label={percent(w.win?.percent_used ?? null)} />
                    </InsetRow>
                  ))}
                </InsetGroup>
              )}

              <ErrorLine value={op.error} />

              <Tabs
                label="账号详情分页"
                value={activeTab}
                onChange={onSelectTab}
                items={[
                  {value: "config", label: "基础与接入"},
                  {value: "guard", label: "并发与防封"},
                  {value: "ledger", label: "上游账本"},
                  {value: "probe", label: "测活与探测"},
                ]}
              />

              {activeTab === "config" && (
                <AccountConfigForm
                  key={`${acc.id}-${acc.updated_at ?? revision}`}
                  acc={acc}
                  revision={revision}
                  onSaved={() => {
                    toast("账号配置已更新");
                    onChanged();
                  }}
                  onRequestDelete={() => setConfirmDelete(true)}
                />
              )}

              {activeTab === "guard" && (
                <AccountGuardForm
                  key={`guard-${acc.id}-${acc.updated_at ?? revision}`}
                  acc={acc}
                  onSaved={() => {
                    toast("防封控量与生命周期已更新");
                    onChanged();
                  }}
                />
              )}

              {activeTab === "ledger" && (
                <AccountLedger account={acc} revision={revision} autoExpandConnect onChanged={onChanged} />
              )}

              {activeTab === "probe" && (
                <Stack>
                  <AccountProbeSection accountID={acc.id} models={models} busy={op.busy} runAction={op.run} />
                  <AccountScheduledTests accountID={acc.id} />
                </Stack>
              )}

              <AccountModelsDialog accountRow={modelsOpen ? acc : undefined} onClose={() => setModelsOpen(false)} />

              <AddAccountDialog
                open={reauthOpen}
                revision={revision}
                reauthAccount={acc}
                onClose={() => setReauthOpen(false)}
                onCreated={() => {
                  setReauthOpen(false);
                  toast("OAuth 重新授权成功");
                  onChanged();
                }}
                onInlineResourceCreated={onChanged}
              />

              <ConfirmDialog
                open={confirmDelete}
                title="删除上游账号"
                description={`确定删除账号「${acc.name}」吗？`}
                confirm="删除"
                busy={del.busy}
                error={del.error}
                onClose={() => setConfirmDelete(false)}
                onConfirm={() =>
                  void del.run(async () => {
                    await api(withSiteKey(`/admin/accounts/${acc.id}`, siteKey), empty, "DELETE");
                    setConfirmDelete(false);
                    onDeleted();
                  })
                }
              />
            </Stack>
          );
        }}
      </Resource>
    </WorkspaceContent>
  );
}
