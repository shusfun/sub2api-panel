import {lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState} from "react";
import {
  ArrowUpFromLine, BarChart3, Layers3, LayoutGrid, ListChecks,
  Search, Settings, UsersRound,
} from "lucide-react";
import {api, clearSessionState} from "@/lib/http";
import {clearResourceCache, useAction, useResource} from "@/lib/requests";
import {canOperatorAny, canOperatorAt, empty, type CenterConfig, type CenterSessionInfo} from "@/schemas";
import {fleetSitesResponseSchema, type FleetSiteItem} from "@/schemas/fleet-sites";
import {roleDisplayName, FLEET_PERIOD_OPTIONS} from "@/features/fleet/shared";
import {FleetCommandPalette} from "./fleet-palette";
import {canAccessPage, pageNoPermissionDescription} from "./page-permissions";
import {
  buildHref, buildScopedHref, customPageSlug, navigatePath,
  readFleetPeriod, readSiteScope, useRoute, type FleetPageID, type LegacyWorkspaceID, type WorkspaceID,
} from "./route";
import {
  AccountMenu, Brand, Button, CardsPageSkeleton, DashboardSkeleton, DetailSkeleton,
  ErrorLine, Feedback, MenuToggle, NoPermissionState, PageSkeleton, ScopeSelect, Segmented,
  SettingsSkeleton, SidebarToggleMorphIcon, SiteScopeGate, ThemeControl, WorkspaceContent,
  WorkspaceErrorBoundary, singleSiteKey, type AccountMenuLink, type ScopeGroupOption, type ScopeHealth, type ScopeSiteOption,
} from "@/ui";

const OverviewPage = lazy(() => import("@/features/fleet/overview").then(m => ({default: m.OverviewPage})));
const SitesPage = lazy(() => import("@/features/fleet/sites").then(m => ({default: m.SitesPage})));
const UsersPage = lazy(() => import("@/features/fleet/users").then(m => ({default: m.UsersPage})));
const SupplyPage = lazy(() => import("@/features/fleet/supply").then(m => ({default: m.SupplyPage})));
const AccountDetailPage = lazy(() => import("@/features/fleet/account").then(m => ({default: m.AccountDetailPage})));
const JobsPage = lazy(() => import("@/features/fleet/jobs").then(m => ({default: m.JobsPage})));
const UpgradePage = lazy(() => import("@/features/fleet/upgrade").then(m => ({default: m.UpgradePage})));
const SystemPage = lazy(() => import("@/features/fleet/system").then(m => ({default: m.SystemPage})));

const PatrolWorkspace = lazy(() => import("@/features/observe/patrol").then(m => ({default: m.PatrolWorkspace})));
const UsageDashboard = lazy(() => import("@/features/observe/usage").then(m => ({default: m.UsageDashboard})));
const AccountsWorkspace = lazy(() => import("@/features/pool/accounts").then(m => ({default: m.AccountsWorkspace})));
const AccountDetailWorkspace = lazy(() => import("@/features/pool/accounts").then(m => ({default: m.AccountDetailWorkspace})));
const GroupsWorkspace = lazy(() => import("@/features/pool/groups").then(m => ({default: m.GroupsWorkspace})));
const ProxiesWorkspace = lazy(() => import("@/features/pool/proxies").then(m => ({default: m.ProxiesWorkspace})));
const CodesWorkspace = lazy(() => import("@/features/billing/codes").then(m => ({default: m.CodesWorkspace})));
const PluginsWorkspace = lazy(() => import("@/features/system/plugins").then(m => ({default: m.PluginsWorkspace})));
const SettingsWorkspace = lazy(() => import("@/features/system/settings").then(m => ({default: m.SettingsWorkspace})));
const ManageAnnouncements = lazy(() => import("@/features/system/announcements").then(m => ({default: m.ManageAnnouncements})));
const AuditLogs = lazy(() => import("@/features/system/audit-logs").then(m => ({default: m.AuditLogs})));
const PaymentOrders = lazy(() => import("@/features/billing/payment").then(m => ({default: m.PaymentOrders})));
const RiskControl = lazy(() => import("@/features/system/risk-control").then(m => ({default: m.RiskControl})));
const BackupWorkspace = lazy(() => import("@/features/system/backups").then(m => ({default: m.BackupWorkspace})));
const SubscriptionsWorkspace = lazy(() => import("@/features/users/subscriptions").then(m => ({default: m.SubscriptionsWorkspace})));
const ChannelsWorkspace = lazy(() => import("@/features/pool/channels").then(m => ({default: m.ChannelsWorkspace})));
const UpstreamRulesWorkspace = lazy(() => import("@/features/pool/upstream-rules").then(m => ({default: m.UpstreamRulesWorkspace})));
const AffiliatesWorkspace = lazy(() => import("@/features/users/affiliates").then(m => ({default: m.AffiliatesWorkspace})));

type NavItem = {
  id: FleetPageID;
  label: string;
  icon: typeof BarChart3;
};

const FLEET_NAV: readonly NavItem[] = [
  {id: "overview", label: "总览", icon: BarChart3},
  {id: "sites", label: "站点", icon: LayoutGrid},
  {id: "users", label: "用户", icon: UsersRound},
  {id: "supply", label: "货源", icon: Layers3},
  {id: "jobs", label: "批量任务", icon: ListChecks},
  {id: "upgrade", label: "升级", icon: ArrowUpFromLine},
  {id: "system", label: "系统", icon: Settings},
];

const PAGE_TITLES: Record<WorkspaceID, string> = {
  overview: "总览",
  sites: "站点",
  users: "用户",
  supply: "货源",
  account: "上游账号详情",
  jobs: "批量任务",
  upgrade: "升级",
  system: "系统",
  patrol: "渠道健康",
  usage: "用量分析",
  accounts: "旧上游账号",
  groups: "旧调度分组",
  proxies: "代理节点",
  codes: "卡密与优惠",
  plugins: "内置插件",
  settings: "账户设置",
  "manage-announcements": "站点公告",
  "audit-logs": "操作审计",
  "risk-control": "风控与审计",
  backups: "备份与恢复",
  "payment-orders": "支付订单",
  subscriptions: "订阅",
  channels: "渠道定价",
  "upstream-rules": "上游规则",
  affiliates: "推广返利",
  "site-settings": "站点设置",
};

function toScopeHealth(health: FleetSiteItem["health"]): ScopeHealth {
  return health === "offline" ? "off" : health;
}

function summarizeGroupHealth(sites: readonly FleetSiteItem[]): ScopeHealth {
  if (!sites.length) return "off";
  if (sites.some(s => s.health === "bad")) return "bad";
  if (sites.some(s => s.health === "warn" || s.health === "offline")) return "warn";
  return "ok";
}

export function Workspace({
  config,
  session,
  logout,
}: {
  config: CenterConfig;
  session: CenterSessionInfo;
  logout: () => void;
}) {
  const route = useRoute();
  const scope = useMemo(() => readSiteScope(route.params), [route.params]);
  const period = useMemo(() => readFleetPeriod(route.params), [route.params]);
  const [mobile, openMobile] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(() => {
    try {
      return localStorage.getItem("fleet-rail-collapsed-v1") === "1";
    } catch {
      return false;
    }
  });
  const toggleRail = useCallback(() => setCollapsed(prev => {
    const next = !prev;
    try { localStorage.setItem("fleet-rail-collapsed-v1", next ? "1" : "0"); } catch { /* ignore */ }
    return next;
  }), []);
  const action = useAction();

  const sitesRes = useResource(
    () => api("/fleet/sites?filter=all", fleetSitesResponseSchema),
    "fleet-sites-all",
    true,
  );

  const allSites = sitesRes?.value?.items ?? [];
  const attentionCount = useMemo(() => allSites.filter(s => s.health !== "ok").length, [allSites]);
  const upgradableCount = useMemo(() => allSites.filter(s => s.upgrade_available === true).length, [allSites]);

  const scopeSites = useMemo<ScopeSiteOption[]>(() => (
    allSites.map(s => ({
      id: s.site_key,
      name: s.name,
      domain: s.domain,
      health: toScopeHealth(s.health),
      tags: s.tags,
    }))
  ), [allSites]);

  const scopeGroups = useMemo<ScopeGroupOption[]>(() => {
    const byTag = new Map<string, FleetSiteItem[]>();
    for (const s of allSites) {
      for (const tag of s.tags) {
        const list = byTag.get(tag) ?? [];
        list.push(s);
        byTag.set(tag, list);
      }
    }
    return [...byTag.entries()]
      .sort((a, b) => a[0].localeCompare(b[0], "zh-CN"))
      .map(([tag, list]) => ({
        id: tag,
        name: tag,
        count: list.length,
        health: summarizeGroupHealth(list),
      }));
  }, [allSites]);

  const canBatch = canOperatorAny(session, "batch.execute");
  const canUpgrade = canOperatorAt(session, "upgrade.execute", "");
  const selectedSiteKey = singleSiteKey(scope);
  const canPage = (pageId: LegacyWorkspaceID) => canAccessPage(session, pageId, selectedSiteKey);
  const renderDenied = (pageId: LegacyWorkspaceID) => (
    <WorkspaceContent>
      <NoPermissionState description={pageNoPermissionDescription(pageId)} />
    </WorkspaceContent>
  );
  const sitesLoading = sitesRes?.value === undefined && !sitesRes?.error;
  const openSiteDetail = useCallback(
    (targetSiteKey: string) => navigatePath(buildScopedHref("sites", route.params, undefined, {siteKey: targetSiteKey})),
    [route.params],
  );
  const gateProps = {
    siteScope: scope,
    sites: allSites,
    sitesLoading,
    onOpenSite: openSiteDetail,
    wrapEmpty: true,
  };

  const accountLinks: readonly AccountMenuLink[] = [
    {id: "settings", label: "账户设置", href: buildHref("settings"), icon: Settings},
  ];
  const accountName = session.display_name || session.email || "站长";
  const badgeRaw = accountName.replace(/[^a-zA-Z0-9\u4e00-\u9fa5]/g, "");
  const accountBadge = (/^[\u4e00-\u9fa5]/.test(badgeRaw) ? badgeRaw.slice(0, 1) : badgeRaw.slice(0, 2).toUpperCase()) || "OP";
  const roleLabel = roleDisplayName(session.role_code);
  const consoleName = config.site_name || "中控台";
  const slug = customPageSlug();
  const stageTitle = slug ? "自定义页面" : PAGE_TITLES[route.page];
  const activeNavId: FleetPageID = route.page === "account"
    ? "supply"
    : (FLEET_NAV.some(item => item.id === route.page) ? route.page as FleetPageID : "system");

  const mainContentRef = useRef<HTMLElement>(null);

  useEffect(() => {
    document.title = `${stageTitle} · ${consoleName}`;
    openMobile(false);
    if (mainContentRef.current) mainContentRef.current.scrollTop = 0;
  }, [stageTitle, route.page, route.siteKey, consoleName]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen(prev => !prev);
        return;
      }
      const target = event.target instanceof HTMLElement ? event.target : null;
      const typing = !!target && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName));
      if (event.key === "[" && !event.metaKey && !event.ctrlKey && !event.altKey && !typing) {
        event.preventDefault();
        toggleRail();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [toggleRail]);

  const legacyAccountDetail = route.page === "accounts" ? route.params.get("detail") : null;
  const doLogout = () => void action.run(async () => {
    await api("/session/logout", empty, "POST");
    clearSessionState();
    clearResourceCache();
    navigatePath("/login", true);
    logout();
  });

  const navCounts: Partial<Record<FleetPageID, number>> = {
    sites: attentionCount,
    upgrade: upgradableCount,
  };

  return (
    <div className="workspace" data-collapsed={collapsed || undefined}>
      <aside className="rail" data-open={mobile} id="panel-nav">
        <div className="rail-head">
          <div className="rail-brand-row">
            <Brand name={consoleName} />
          </div>
          {!collapsed && allSites.length > 0 && (
            <span className="fleet-brand-sub weir-digits">{allSites.length} 个站点</span>
          )}
        </div>

        <div className="rail-groups">
          <nav aria-label="主导航" className="fleet-nav">
            {FLEET_NAV.map(({id, label, icon: Icon}) => {
              const count = navCounts[id] ?? 0;
              return (
                <a
                  key={id}
                  href={buildScopedHref(id, route.params)}
                  title={collapsed ? label : undefined}
                  aria-current={!slug && activeNavId === id ? "page" : undefined}
                  onClick={() => openMobile(false)}
                >
                  <Icon className="rail-icon" aria-hidden />
                  <span className="rail-label">{label}</span>
                  {count > 0 && (
                    <span className="rail-badge weir-digits" aria-label={`${count} 项待处理`}>{count}</span>
                  )}
                </a>
              );
            })}
          </nav>
        </div>

        <div className="fleet-rail-footer">
          <AccountMenu
            name={accountName}
            meta={scope.kind === "all" ? `${roleLabel} · 全部站点` : roleLabel}
            badge={accountBadge}
            tone={session.role_code === "owner" ? "accent" : "neutral"}
            links={accountLinks}
            logoutBusy={action.busy}
            onLogout={doLogout}
          />
          {!collapsed && (
            <div className="fleet-rail-me-copy">
              <strong className="fleet-rail-me-name">{accountName}</strong>
              <span className="fleet-rail-me-meta">{roleLabel}</span>
            </div>
          )}
        </div>
      </aside>

      <div className="workspace-stage-frame">
        <div className="workspace-viewport">
          <header className="fleet-topbar">
            <div className="fleet-topbar-lead">
              <Button
                className="rail-toggle-btn"
                variant="ghost"
                size="icon-sm"
                title={collapsed ? "展开侧栏 ([)" : "折叠侧栏 ([)"}
                aria-label={collapsed ? "展开侧栏" : "折叠侧栏"}
                onClick={toggleRail}
              >
                <SidebarToggleMorphIcon collapsed={collapsed} />
              </Button>
              <Button
                className="mobile-toggle"
                variant="ghost"
                size="icon-sm"
                title={mobile ? "关闭菜单" : "打开菜单"}
                aria-label={mobile ? "关闭菜单" : "打开菜单"}
                aria-controls="panel-nav"
                aria-expanded={mobile}
                onClick={() => openMobile(v => !v)}
              >
                <MenuToggle open={mobile} />
              </Button>

              <ScopeSelect
                value={scope}
                sites={scopeSites}
                groups={scopeGroups}
                loading={sitesRes?.loading && !allSites.length}
                onChange={route.setScope}
              />

              <Button
                variant="outline"
                size="sm"
                className="fleet-search-trigger"
                aria-label="搜索站点或跳转 (Ctrl/⌘+K)"
                onClick={() => setPaletteOpen(true)}
              >
                <Search aria-hidden />
                <span className="fleet-search-label">搜索站点、用户，或输入操作</span>
                <kbd>⌘K</kbd>
              </Button>
            </div>

            <div className="fleet-topbar-actions">
              {route.page === "overview" && (
                <Segmented
                  label="统计区间"
                  value={period}
                  options={FLEET_PERIOD_OPTIONS}
                  onChange={route.setPeriod}
                />
              )}
              <ThemeControl />
            </div>
          </header>

          <main ref={mainContentRef} className="fleet-main-scroll" aria-label={stageTitle}>
            <ErrorLine value={action.error} />
            {slug ? (
              <Feedback>此自定义页面暂不可用。</Feedback>
            ) : (
              <WorkspaceErrorBoundary resetKey={`${route.page}:${route.siteKey ?? ""}:${route.accountId ?? ""}:${route.queryString}`}>
                <Suspense fallback={
                  route.page === "overview" ? <DashboardSkeleton /> :
                  route.page === "sites" && !route.siteKey ? <CardsPageSkeleton /> :
                  route.page === "account" || legacyAccountDetail ? <DetailSkeleton /> :
                  route.page === "settings" || route.page === "site-settings" ? <SettingsSkeleton /> :
                  <PageSkeleton />
                }>
                  {route.page === "overview" && (
                    <OverviewPage session={session} scope={scope} period={period} params={route.params} />
                  )}
                  {route.page === "sites" && (
                    <SitesPage
                      session={session}
                      scope={scope}
                      params={route.params}
                      detailSiteKey={route.siteKey}
                    />
                  )}
                  {route.page === "users" && <UsersPage />}
                  {route.page === "supply" && <SupplyPage />}
                  {route.page === "account" && <AccountDetailPage />}
                  {route.page === "jobs" && (
                    <JobsPage session={session} scope={scope} params={route.params} />
                  )}
                  {route.page === "upgrade" && (
                    <UpgradePage session={session} scope={scope} params={route.params} />
                  )}
                  {route.page === "system" && <SystemPage session={session} params={route.params} />}

                  {route.page === "patrol" && (
                    canPage("patrol") ? (
                      <SiteScopeGate {...gateProps} feature="渠道健康">
                        {siteKey => (
                          <PatrolWorkspace
                            canWrite={canOperatorAt(session, "pool.write", siteKey)}
                            queryString={route.queryString}
                          />
                        )}
                      </SiteScopeGate>
                    ) : renderDenied("patrol")
                  )}
                  {route.page === "usage" && (
                    canPage("usage") ? (
                      <SiteScopeGate {...gateProps} feature="用量分析">
                        {siteKey => (
                          <UsageDashboard
                            keyID={route.params.get("key") ?? ""}
                            queryString={route.queryString}
                            canCleanup={canOperatorAt(session, "site.write", siteKey)}
                          />
                        )}
                      </SiteScopeGate>
                    ) : renderDenied("usage")
                  )}
                  {route.page === "accounts" && (
                    canPage("accounts") ? (
                      <SiteScopeGate {...gateProps} feature="旧上游账号">
                        {() => legacyAccountDetail && /^[1-9][0-9]*$/.test(legacyAccountDetail) && Number.isSafeInteger(Number(legacyAccountDetail))
                          ? <AccountDetailWorkspace key={legacyAccountDetail} id={Number(legacyAccountDetail)} queryString={route.queryString} />
                          : <AccountsWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("accounts")
                  )}
                  {route.page === "groups" && (
                    canPage("groups") ? (
                      <SiteScopeGate {...gateProps} feature="旧调度分组">
                        {() => <GroupsWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("groups")
                  )}
                  {route.page === "proxies" && (
                    canPage("proxies") ? (
                      <SiteScopeGate {...gateProps} feature="代理节点">
                        {() => <ProxiesWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("proxies")
                  )}
                  {route.page === "codes" && (
                    canPage("codes") ? (
                      <SiteScopeGate {...gateProps} feature="卡密与优惠">
                        {() => <CodesWorkspace />}
                      </SiteScopeGate>
                    ) : renderDenied("codes")
                  )}
                  {route.page === "plugins" && (
                    canPage("plugins") ? <PluginsWorkspace /> : renderDenied("plugins")
                  )}
                  {route.page === "manage-announcements" && (
                    canPage("manage-announcements") ? (
                      <SiteScopeGate {...gateProps} feature="站点公告">
                        {() => <ManageAnnouncements onChanged={() => {}} />}
                      </SiteScopeGate>
                    ) : renderDenied("manage-announcements")
                  )}
                  {route.page === "audit-logs" && (
                    canPage("audit-logs") ? <AuditLogs /> : renderDenied("audit-logs")
                  )}
                  {route.page === "backups" && (
                    canPage("backups") ? (
                      <SiteScopeGate {...gateProps} feature="备份与恢复">
                        {() => <BackupWorkspace stepUpEnabled={session.step_up_enabled} queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("backups")
                  )}
                  {route.page === "payment-orders" && (
                    canPage("payment-orders") ? (
                      <SiteScopeGate {...gateProps} feature="支付订单">
                        {() => <PaymentOrders />}
                      </SiteScopeGate>
                    ) : renderDenied("payment-orders")
                  )}
                  {route.page === "risk-control" && (
                    canPage("risk-control") ? (
                      <SiteScopeGate {...gateProps} feature="风控与审计">
                        {() => <RiskControl />}
                      </SiteScopeGate>
                    ) : renderDenied("risk-control")
                  )}
                  {route.page === "subscriptions" && (
                    canPage("subscriptions") ? (
                      <SiteScopeGate {...gateProps} feature="订阅">
                        {() => <SubscriptionsWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("subscriptions")
                  )}
                  {route.page === "channels" && (
                    canPage("channels") ? (
                      <SiteScopeGate {...gateProps} feature="渠道定价">
                        {() => <ChannelsWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("channels")
                  )}
                  {route.page === "upstream-rules" && (
                    canPage("upstream-rules") ? (
                      <SiteScopeGate {...gateProps} feature="上游规则">
                        {() => <UpstreamRulesWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("upstream-rules")
                  )}
                  {route.page === "affiliates" && (
                    canPage("affiliates") ? (
                      <SiteScopeGate {...gateProps} feature="推广返利">
                        {() => <AffiliatesWorkspace queryString={route.queryString} />}
                      </SiteScopeGate>
                    ) : renderDenied("affiliates")
                  )}
                  {route.page === "site-settings" && (
                    canPage("site-settings") ? (
                      <SettingsWorkspace
                        scope="site"
                        siteScope={scope}
                        canSiteSettings={canAccessPage(session, "site-settings", selectedSiteKey)}
                        stepUpEnabled={session.step_up_enabled}
                        section={route.params.get("section") ?? ""}
                        onSection={section => route.setParams({section}, false)}
                      />
                    ) : renderDenied("site-settings")
                  )}
                  {route.page === "settings" && (
                    <SettingsWorkspace
                      scope="personal"
                      siteScope={scope}
                      canSiteSettings={canAccessPage(session, "site-settings", selectedSiteKey)}
                      stepUpEnabled={session.step_up_enabled}
                      section={route.params.get("section") ?? ""}
                      onSection={section => route.setParams({section}, false)}
                    />
                  )}
                </Suspense>
              </WorkspaceErrorBoundary>
            )}
          </main>
        </div>
      </div>

      <FleetCommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        sites={allSites}
        params={route.params}
        canBatch={canBatch}
        canUpgrade={canUpgrade}
      />
    </div>
  );
}
