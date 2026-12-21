import {lazy, Suspense, type ReactNode} from "react";
import type {SessionInfo} from "@/schemas";
import type {FleetPeriod} from "@/schemas/fleet-overview";
import {
  DashboardSkeleton,
  DetailSkeleton,
  EmptyState,
  NoPermissionState,
  PageSkeleton,
  SettingsSkeleton,
  SiteScopeGate,
  WorkspaceContent,
  type SiteGateStatus,
  type SiteScope,
} from "@/ui";
import {navigatePath, withQuery} from "@/lib/navigation";
import {
  CENTER_ADMIN_ROUTE_MAP,
  STANDALONE_ADMIN_ROUTE_MAP,
  resolveStandaloneAdminPath,
  type AdminComponentID,
  type StandaloneAdminAffiliateView,
} from "./admin-page-map";
import {PageAccessProvider} from "./page-access";
import {canAccessPage, canActionAt, pageNoPermissionDescription} from "./page-permissions";
import type {LegacyWorkspaceID, StandaloneAdminPageID} from "./route-tables";

const OverviewPage = lazy(() => import("@/features/fleet/overview").then(m => ({default: m.OverviewPage})));
const UsersPage = lazy(() => import("@/features/fleet/users").then(m => ({default: m.UsersPage})));
const UserDetailPage = lazy(() => import("@/features/fleet/users").then(m => ({default: m.UserDetailPage})));
const OpsWorkspace = lazy(() => import("@/features/observe/ops").then(m => ({default: m.OpsWorkspace})));
const PatrolWorkspace = lazy(() => import("@/features/observe/patrol").then(m => ({default: m.PatrolWorkspace})));
const ChannelMonitor = lazy(() => import("@/features/observe/patrol/channel-monitor").then(m => ({default: m.ChannelMonitor})));
const UsageDashboard = lazy(() => import("@/features/observe/usage").then(m => ({default: m.UsageDashboard})));
const AccountsWorkspace = lazy(() => import("@/features/pool/accounts").then(m => ({default: m.AccountsWorkspace})));
const AccountDetailWorkspace = lazy(() => import("@/features/pool/accounts").then(m => ({default: m.AccountDetailWorkspace})));
const GroupsWorkspace = lazy(() => import("@/features/pool/groups").then(m => ({default: m.GroupsWorkspace})));
const ProxiesWorkspace = lazy(() => import("@/features/pool/proxies").then(m => ({default: m.ProxiesWorkspace})));
const CodesWorkspace = lazy(() => import("@/features/billing/codes").then(m => ({default: m.CodesWorkspace})));
const PromoCodes = lazy(() => import("@/features/billing/codes/promo-codes").then(m => ({default: m.PromoCodes})));
const GatewayPluginsWorkspace = lazy(() => import("@/features/system/gateway-plugins").then(m => ({default: m.GatewayPluginsWorkspace})));
const SettingsWorkspace = lazy(() => import("@/features/system/settings").then(m => ({default: m.SettingsWorkspace})));
const ManageAnnouncements = lazy(() => import("@/features/system/announcements").then(m => ({default: m.ManageAnnouncements})));
const AuditLogs = lazy(() => import("@/features/system/audit-logs").then(m => ({default: m.AuditLogs})));
const PaymentOrders = lazy(() => import("@/features/billing/payment").then(m => ({default: m.PaymentOrders})));
const PaymentDashboardPanel = lazy(() => import("@/features/billing/payment-dashboard").then(m => ({default: m.PaymentDashboardPanel})));
const PaymentPlansPanel = lazy(() => import("@/features/billing/payment-plans").then(m => ({default: m.PaymentPlansPanel})));
const RiskControl = lazy(() => import("@/features/system/risk-control").then(m => ({default: m.RiskControl})));
const PromptAudit = lazy(() => import("@/features/system/prompt-audit").then(m => ({default: m.PromptAudit})));
const BackupWorkspace = lazy(() => import("@/features/system/backups").then(m => ({default: m.BackupWorkspace})));
const SubscriptionsWorkspace = lazy(() => import("@/features/users/subscriptions").then(m => ({default: m.SubscriptionsWorkspace})));
const ChannelsWorkspace = lazy(() => import("@/features/pool/channels").then(m => ({default: m.ChannelsWorkspace})));
const UpstreamRulesWorkspace = lazy(() => import("@/features/pool/upstream-rules").then(m => ({default: m.UpstreamRulesWorkspace})));
const AffiliatesWorkspace = lazy(() => import("@/features/users/affiliates").then(m => ({default: m.AffiliatesWorkspace})));

export {OverviewPage, UsersPage};

export type AdminRenderContext = {
  session: SessionInfo;
  siteKey: string;
  fixedSiteKey?: string;
  scope: SiteScope;
  sites?: readonly SiteGateStatus[];
  period: FleetPeriod;
  params: URLSearchParams;
  queryString: string;
  selectedSiteKey: string;
  onSectionChange: (section: string) => void;
  defaultAffiliateView?: StandaloneAdminAffiliateView;
  showUpstreamRules?: boolean;
  showCodeIssues?: boolean;
  showSettingsToggle?: boolean;
};

function canWriteSite(session: SessionInfo, action: string, siteKey: string): boolean {
  return canActionAt(session, action, siteKey);
}

function legacyAccountDetailID(params: URLSearchParams): number | undefined {
  return legacyEntityDetailID(params, "detail");
}

function legacyEntityDetailID(params: URLSearchParams, key: string): number | undefined {
  const raw = params.get(key);
  if (!raw || !/^[1-9][0-9]*$/.test(raw)) return undefined;
  const num = Number(raw);
  return Number.isSafeInteger(num) ? num : undefined;
}

const ADMIN_COMPONENT_RENDERERS: Readonly<Record<AdminComponentID, (ctx: AdminRenderContext) => ReactNode>> = {
  overview: ctx => (
    <OverviewPage
      session={ctx.session}
      scope={ctx.scope}
      period={ctx.period}
      params={ctx.params}
      fixedSiteKey={ctx.fixedSiteKey}
    />
  ),
  users: ctx => {
    const detailID = legacyEntityDetailID(ctx.params, "inspect");
    if (detailID) {
      return (
        <UserDetailPage
          key={`${ctx.siteKey}:${detailID}`}
          session={ctx.session}
          siteKey={ctx.siteKey}
          userId={String(detailID)}
          tab={ctx.params.get("tab") ?? undefined}
          onBack={() => navigatePath(resolveStandaloneAdminPath("users"))}
          onTabChange={nextTab => {
            const target = withQuery(
              `/admin/users/${encodeURIComponent(String(detailID))}`,
              nextTab === "overview" ? undefined : {tab: nextTab},
            );
            navigatePath(target, true);
          }}
        />
      );
    }
    return (
      <UsersPage
        session={ctx.session}
        site={ctx.fixedSiteKey}
      />
    );
  },
  ops: ctx => (
    <OpsWorkspace
      siteKey={ctx.siteKey}
      stepUpEnabled={ctx.session.step_up_enabled}
      queryString={ctx.queryString}
      showUpstreamRules={ctx.showUpstreamRules}
    />
  ),
  patrol: ctx => (
    <PatrolWorkspace
      session={ctx.session}
      scope={ctx.scope}
      sites={ctx.sites}
      fixedSiteKey={ctx.fixedSiteKey}
      queryString={ctx.queryString}
    />
  ),
  "channel-monitor": ctx => (
    <ChannelMonitor canWrite={canWriteSite(ctx.session, "pool.write", ctx.siteKey)} />
  ),
  usage: ctx => (
    <UsageDashboard
      keyID={ctx.params.get("key") ?? ""}
      queryString={ctx.queryString}
      canCleanup={canWriteSite(ctx.session, "site.write", ctx.siteKey)}
    />
  ),
  accounts: ctx => {
    const detailID = legacyAccountDetailID(ctx.params);
    return detailID
      ? <AccountDetailWorkspace key={detailID} id={detailID} queryString={ctx.queryString} />
      : <AccountsWorkspace queryString={ctx.queryString} />;
  },
  groups: ctx => <GroupsWorkspace queryString={ctx.queryString} />,
  proxies: ctx => <ProxiesWorkspace queryString={ctx.queryString} />,
  codes: ctx => <CodesWorkspace showIssues={ctx.showCodeIssues} />,
  "promo-codes": () => <PromoCodes />,
  plugins: ctx => (
    <GatewayPluginsWorkspace
      siteKey={ctx.siteKey}
      allowPluginUI={ctx.session.mode === "standalone"}
    />
  ),
  "manage-announcements": () => <ManageAnnouncements onChanged={() => {}} />,
  "audit-logs": ctx => <AuditLogs fixedSiteKey={ctx.fixedSiteKey} />,
  backups: ctx => (
    <BackupWorkspace
      stepUpEnabled={ctx.session.step_up_enabled}
      queryString={ctx.queryString}
    />
  ),
  "payment-orders": () => <PaymentOrders />,
  "orders-dashboard": () => (
    <WorkspaceContent>
      <PaymentDashboardPanel />
    </WorkspaceContent>
  ),
  "orders-plans": () => (
    <WorkspaceContent>
      <PaymentPlansPanel />
    </WorkspaceContent>
  ),
  "risk-control": () => <RiskControl />,
  "prompt-audit": () => (
    <WorkspaceContent>
      <PromptAudit />
    </WorkspaceContent>
  ),
  subscriptions: ctx => <SubscriptionsWorkspace queryString={ctx.queryString} />,
  channels: ctx => <ChannelsWorkspace queryString={ctx.queryString} />,
  "upstream-rules": ctx => <UpstreamRulesWorkspace queryString={ctx.queryString} />,
  affiliates: ctx => (
    <AffiliatesWorkspace
      key={ctx.defaultAffiliateView ?? "center"}
      queryString={ctx.queryString}
      defaultView={ctx.defaultAffiliateView}
    />
  ),
  "site-settings": ctx => (
    <SettingsWorkspace
      scope="site"
      siteScope={ctx.scope}
      canSiteSettings={ctx.showSettingsToggle ?? canAccessPage(ctx.session, "site-settings", ctx.selectedSiteKey)}
      stepUpEnabled={ctx.session.step_up_enabled}
      section={ctx.params.get("section") ?? ""}
      onSection={ctx.onSectionChange}
    />
  ),
  settings: ctx => (
    <SettingsWorkspace
      scope="personal"
      siteScope={ctx.scope}
      canSiteSettings={canAccessPage(ctx.session, "site-settings", ctx.selectedSiteKey)}
      stepUpEnabled={ctx.session.step_up_enabled}
      section={ctx.params.get("section") ?? ""}
      onSection={ctx.onSectionChange}
    />
  ),
};

export function adminPageSkeleton(component: AdminComponentID, params: URLSearchParams): ReactNode {
  if (component === "overview") return <DashboardSkeleton />;
  if (component === "accounts" && legacyAccountDetailID(params)) return <DetailSkeleton />;
  if (component === "users" && legacyEntityDetailID(params, "inspect")) return <DetailSkeleton />;
  if (component === "settings" || component === "site-settings") return <SettingsSkeleton />;
  return <PageSkeleton />;
}

export function renderCenterAdminPage({
  pageId,
  session,
  scope,
  period,
  params,
  queryString,
  selectedSiteKey,
  sites,
  sitesLoading,
  onOpenSite,
  onSectionChange,
}: {
  pageId: LegacyWorkspaceID;
  session: SessionInfo;
  scope: SiteScope;
  period: FleetPeriod;
  params: URLSearchParams;
  queryString: string;
  selectedSiteKey: string;
  sites: readonly SiteGateStatus[];
  sitesLoading: boolean;
  onOpenSite: (siteKey: string) => void;
  onSectionChange: (section: string) => void;
}): ReactNode {
  const entry = CENTER_ADMIN_ROUTE_MAP[pageId];
  if (entry.permissionPage !== "settings" && !canAccessPage(session, entry.permissionPage, selectedSiteKey)) {
    return (
      <WorkspaceContent>
        <NoPermissionState description={pageNoPermissionDescription(entry.permissionPage)} />
      </WorkspaceContent>
    );
  }
  const render = ADMIN_COMPONENT_RENDERERS[entry.component];
  const makeContext = (siteKey: string): AdminRenderContext => ({
    session,
    siteKey,
    scope,
    sites,
    period,
    params,
    queryString,
    selectedSiteKey,
    onSectionChange,
  });
  const renderWithAccess = (siteKey: string) => (
    <PageAccessProvider session={session} siteKey={siteKey}>
      {render(makeContext(siteKey))}
    </PageAccessProvider>
  );
  if (!entry.requiresSiteScope) {
    return renderWithAccess(selectedSiteKey);
  }
  return (
    <SiteScopeGate
      siteScope={scope}
      sites={sites}
      sitesLoading={sitesLoading}
      onOpenSite={onOpenSite}
      feature={entry.feature}
      wrapEmpty
    >
      {siteKey => renderWithAccess(siteKey)}
    </SiteScopeGate>
  );
}

export function renderStandaloneAdminPage({
  pageId,
  session,
  fixedSiteKey,
  period,
  params,
  queryString,
  onSectionChange,
}: {
  pageId: StandaloneAdminPageID;
  session: SessionInfo;
  fixedSiteKey: string;
  period: FleetPeriod;
  params: URLSearchParams;
  queryString: string;
  onSectionChange: (section: string) => void;
}): ReactNode {
  const entry = STANDALONE_ADMIN_ROUTE_MAP[pageId];
  if (entry.kind === "redirect") {
    return <PageSkeleton />;
  }
  if (entry.kind === "unimplemented") {
    return (
      <WorkspaceContent>
        <EmptyState title={`${entry.feature}（暂未接入）`} description={entry.reason} />
      </WorkspaceContent>
    );
  }
  if (!canAccessPage(session, "site-settings", fixedSiteKey)) {
    return (
      <WorkspaceContent>
        <NoPermissionState description="当前账号为普通用户，无权访问管理端页面。" />
      </WorkspaceContent>
    );
  }
  const fixedScope: SiteScope = {kind: "site", id: fixedSiteKey};
  const render = ADMIN_COMPONENT_RENDERERS[entry.component];
  const content = (siteKey: string) => (
    <PageAccessProvider session={session} siteKey={siteKey}>
      <Suspense fallback={adminPageSkeleton(entry.component, params)}>
        {render({
          session,
          siteKey,
          fixedSiteKey: siteKey,
          scope: fixedScope,
          period,
          params,
          queryString,
          selectedSiteKey: siteKey,
          onSectionChange,
          defaultAffiliateView: entry.defaultAffiliateView,
          showUpstreamRules: false,
          showCodeIssues: false,
          showSettingsToggle: false,
        })}
      </Suspense>
    </PageAccessProvider>
  );
  if (!entry.requiresSiteScope) {
    return content(fixedSiteKey);
  }
  return (
    <SiteScopeGate siteScope={fixedScope} feature={entry.feature} wrapEmpty>
      {content}
    </SiteScopeGate>
  );
}
