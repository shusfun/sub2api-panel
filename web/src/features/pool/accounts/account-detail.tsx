import {useEffect, useState} from "react";
import {Boxes, ExternalLink, Wrench} from "lucide-react";
import {api} from "@/lib/http";
import {account, accountBalance, accountQuota, accountStatsSummary, empty} from "@/schemas";
import {compactTokens, count, currencyMoney, percent, relativeUntil, smartMoney} from "@/lib/format";
import {useModelCatalog} from "@/lib/model-catalog";
import {useAction, useResource} from "@/lib/requests";
import {navigateTo} from "@/app/route";
import {
  Button,
  ConfirmDialog,
  DetailHeader,
  DetailSkeleton,
  ErrorLine,
  InlineStack,
  scrollElementIntoView,
  InsetGroup,
  InsetRow,
  MeterBar,
  MiniPills,
  MoreActions,
  PlatformBadge,
  Resource,
  Status,
  toast,
} from "@/ui";
import {PluginContextActions} from "@/features/system/plugins/plugin-actions";
import {AddAccountDialog} from "./account-add-dialog";
import {AccountConfigForm} from "./account-config";
import {AccountPrivacyAction, ShadowAccountAction} from "./account-privacy";
import {AccountLedger} from "./account-ledger";
import {AccountGuardForm} from "./account-guard";
import {canRefreshBalance, isQuotaCapable, resolveAccountJumpURL} from "./account-helpers";
import {AccountModelsDialog} from "./account-overlays";
import {AccountProbeSection, AccountScheduledTests} from "./account-probe";

const DETAIL_SECTIONS = [
  {id: "sec-config", key: "config", label: "基础与接入"},
  {id: "sec-guard", key: "guard", label: "并发与防封"},
  {id: "sec-ledger", key: "ledger", label: "上游账本"},
  {id: "sec-probe", key: "probe", label: "测活与探测"},
] as const;

type DetailSectionID = (typeof DETAIL_SECTIONS)[number]["id"];

function initialSectionFromTab(tab?: string): DetailSectionID {
  if (tab === "guard") return "sec-guard";
  if (tab === "ledger") return "sec-ledger";
  if (tab === "probe" || tab === "health") return "sec-probe";
  return "sec-config";
}

export function AccountDetailWorkspace({id, queryString}: {id: number; queryString: string}) {
  const [revision, revise] = useState(0);
  const params = Object.fromEntries(new URLSearchParams(queryString));
  const initialTab = params.tab;
  const back = () => {
    const listParams = {...params};
    delete listParams.tab;
    delete listParams.detail;
    navigateTo("accounts", listParams);
  };
  return (
    <AccountDetailPage
      id={id}
      revision={revision}
      initialTab={initialTab}
      onBack={back}
      onChanged={() => revise(n => n + 1)}
      onDeleted={back}
    />
  );
}

function AccountDetailPage({
  id,
  revision,
  initialTab,
  onBack,
  onChanged,
  onDeleted,
}: {
  id: number;
  revision: number;
  initialTab?: string;
  onBack: () => void;
  onChanged: () => void;
  onDeleted: () => void;
}) {
  const [activeSec, setActiveSec] = useState<DetailSectionID>(() => initialSectionFromTab(initialTab));
  const [quotaSource, setQuotaSource] = useState<"passive" | "active">("passive");
  const [statsDays, setStatsDays] = useState<"1" | "7" | "30">("7");
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [reauthOpen, setReauthOpen] = useState(false);
  const [modelsOpen, setModelsOpen] = useState(false);

  const detail = useResource(() => api(`/admin/accounts/${id}`, account), `acc-detail-${id}`, true, revision);
  const quota = useResource(() => api(`/admin/accounts/${id}/quota?source=${quotaSource}`, accountQuota), `acc-quota-${id}-${quotaSource}`, true, revision);
  const models = useModelCatalog(`/admin/accounts/${id}/models`, revision, true, true);
  const stats = useResource(
    () => api(`/admin/accounts/${id}/stats?days=${statsDays}`, accountStatsSummary),
    `acc-stats-${id}-${statsDays}`,
    true,
    revision,
  );
  const op = useAction();
  const del = useAction();

  useEffect(() => {
    if (!initialTab || !detail?.value) return;
    const targetID = initialSectionFromTab(initialTab);
    if (targetID === "sec-config") return;
    setActiveSec(targetID);
    let raf2 = 0;
    const raf1 = requestAnimationFrame(() => {
      raf2 = requestAnimationFrame(() => {
        scrollElementIntoView(document.getElementById(targetID));
      });
    });
    return () => {
      cancelAnimationFrame(raf1);
      cancelAnimationFrame(raf2);
    };
  }, [initialTab, detail?.value?.id]);

  function jumpToSection(secID: DetailSectionID) {
    setActiveSec(secID);
    scrollElementIntoView(document.getElementById(secID));
  }

  return (
    <div className="workspace-section acct-detail-page">
      <Resource state={detail} fallback={<DetailSkeleton />}>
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
          return (
            <>
              <DetailHeader
                backLabel="返回上游账号"
                title={acc.name}
                badges={<><PlatformBadge platform={acc.platform} type={acc.type} /><Status value={acc.status} /></>}
                onBack={onBack}
                actions={
                  <InlineStack>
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

              <div className="acct-detail-shell">
                <nav className="acct-detail-nav" aria-label="账号详情目录">
                  {DETAIL_SECTIONS.map(sec => (
                    <Button
                      key={sec.id}
                      size="sm"
                      variant={activeSec === sec.id ? "secondary" : "ghost"}
                      className="acct-detail-nav-item"
                      onClick={() => jumpToSection(sec.id)}
                    >
                      {sec.label}
                    </Button>
                  ))}
                </nav>

                <div className="acct-detail-main">
                  <section id="sec-config" className="acct-detail-section acct-detail-card">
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
                  </section>

                  <section id="sec-guard" className="acct-detail-section acct-detail-card">
                    <h3 className="acct-detail-sec-title">并发与防封控</h3>
                    <AccountGuardForm
                      key={`guard-${acc.id}-${acc.updated_at ?? revision}`}
                      acc={acc}
                      onSaved={() => {
                        toast("防封控量与生命周期已更新");
                        onChanged();
                      }}
                    />
                  </section>

                  <section id="sec-ledger" className="acct-detail-section">
                    <h3 className="acct-detail-sec-title">上游账本</h3>
                    <AccountLedger account={acc} revision={revision} autoExpandConnect={initialTab === "ledger"} onChanged={onChanged} />
                  </section>

                  <section id="sec-probe" className="acct-detail-section acct-detail-card">
                    <h3 className="acct-detail-sec-title">测活与定时探测</h3>
                    <AccountProbeSection accountID={acc.id} models={models} busy={op.busy} runAction={op.run} />
                    <AccountScheduledTests accountID={acc.id} />
                  </section>
                </div>

                <aside className="acct-detail-aside" aria-label="账号实时状态与快捷操作">
                  <InsetGroup
                    title="运行概览"
                    actions={
                      <MiniPills
                        label="统计天数"
                        value={statsDays}
                        options={[
                          ["1", "今日"],
                          ["7", "7d"],
                          ["30", "30d"],
                        ] as const}
                        onChange={setStatsDays}
                      />
                    }
                  >
                    <InsetRow label="平台与接入"><PlatformBadge platform={acc.platform} type={acc.type} /></InsetRow>
                    <InsetRow label="运行状态"><Status value={acc.status} /></InsetRow>
                    <InsetRow label="当前并发"><span className="weir-digits">{acc.current_concurrency} / {acc.concurrency || "不限"}</span></InsetRow>
                    <InsetRow label="优先级 / 倍率"><span className="weir-digits">{acc.priority} · ×{acc.rate_multiplier}</span></InsetRow>
                    {acc.balance && (
                      <InsetRow label="渠道余额">
                        <span className="weir-digits">
                          {acc.balance.balances && acc.balance.balances.length > 1
                            ? acc.balance.balances.map(b => currencyMoney(b.balance, b.currency)).join(" · ")
                            : currencyMoney(acc.balance.balance, acc.balance.currency)}
                        </span>
                      </InsetRow>
                    )}
                    {stats?.value && (
                      <InsetRow label={statsDays === "1" ? "今日消耗" : `近 ${statsDays} 天`}>
                        <span className="weir-digits">
                          {count.format(stats.value.summary.total_requests)} 次 · {compactTokens(stats.value.summary.total_tokens)} · {smartMoney(stats.value.summary.total_cost)}
                        </span>
                      </InsetRow>
                    )}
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

                  <InsetGroup title="快捷维护">
                    <InsetRow label="状态与凭据" vertical>
                      <InlineStack wrap>
                        <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(`/admin/accounts/${acc.id}/recover`, account, "POST", {}); toast("已恢复账号运行状态"); onChanged(); })}>
                          <Wrench aria-hidden />一键恢复
                        </Button>
                        <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(`/admin/accounts/${acc.id}/clear-error`, account, "POST", {}); toast("已清除错误标记"); onChanged(); })}>
                          清异常
                        </Button>
                        <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(`/admin/accounts/${acc.id}/clear-rate-limit`, account, "POST", {}); toast("已清除限流状态"); onChanged(); })}>
                          清限流
                        </Button>
                        <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(`/admin/accounts/${acc.id}/temp-unschedulable`, empty, "DELETE"); toast("已解除临时冷却"); onChanged(); })}>
                          解冷却
                        </Button>
                        <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(`/admin/accounts/${acc.id}/refresh`, account, "POST", {}); toast("已在服务端刷新上游凭据"); onChanged(); })}>
                          刷 Token
                        </Button>
                        {canRefreshBalance(acc) && (
                          <Button size="xs" variant="outline" busy={op.busy} onClick={() => void op.run(async () => { await api(`/admin/accounts/${acc.id}/balance`, accountBalance, "POST", {}); toast("已探测刷新上游渠道余额"); onChanged(); })}>
                            刷余额
                          </Button>
                        )}
                        {(acc.type === "oauth" || acc.type === "setup-token") && (
                          <Button size="xs" variant="outline" onClick={() => setReauthOpen(true)}>重授权</Button>
                        )}
                      </InlineStack>
                    </InsetRow>
                    <InsetRow label="跨工作台">
                      <InlineStack>
                        <Button size="xs" variant="ghost" onClick={() => navigateTo("usage", {account: acc.id})}>查账单</Button>
                        <Button size="xs" variant="ghost" onClick={() => navigateTo("ops", {tab: "errors", account_id: acc.id})}>查报错</Button>
                      </InlineStack>
                    </InsetRow>
                  </InsetGroup>

                  <PluginContextActions target="account" entityId={acc.id} />
                  <ErrorLine value={op.error} />
                </aside>
              </div>

              <AccountModelsDialog accountRow={modelsOpen ? acc : undefined} onClose={() => setModelsOpen(false)} />

              <AddAccountDialog
                open={reauthOpen}
                revision={revision}
                reauthAccount={acc}
                onClose={() => setReauthOpen(false)}
                onCreated={() => {
                  setReauthOpen(false);
                  toast("OAuth 重新授权成功，凭据已在服务端更新");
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
                    await api(`/admin/accounts/${acc.id}`, empty, "DELETE");
                    setConfirmDelete(false);
                    onDeleted();
                  })
                }
              />
            </>
          );
        }}
      </Resource>
    </div>
  );
}
