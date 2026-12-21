import {useCallback, useEffect, useMemo, useRef, useState} from "react";
import {
  Activity, BarChart3, Compass, DatabaseBackup, DollarSign, FileText, Gift,
  Globe, Image as ImageIcon, KeyRound, Layers3, LayoutGrid, Megaphone, MessageSquareWarning,
  Package, Plug, Puzzle, ReceiptText, Server, Settings, Share2, ShieldAlert, ShoppingBag,
  Sparkles, Ticket, UserCog, UsersRound, type LucideIcon,
} from "lucide-react";
import {api, clearSessionState} from "@/lib/http";
import {withQuery} from "@/lib/navigation";
import {useLocation} from "@/lib/use-location";
import {clearResourceCache, useAction} from "@/lib/requests";
import {empty, type StandaloneConfig, type StandaloneSessionInfo} from "@/schemas";
import {FLEET_PERIOD_OPTIONS} from "@/features/fleet/shared";
import {
  AccountMenu, Brand, Button, EmptyState, ErrorLine, MenuToggle, RailNav,
  Segmented, SidebarToggleMorphIcon, ThemeControl,
  WorkspaceContent, WorkspaceErrorBoundary, WorkspaceStage,
  type AccountMenuLink, type RailNavSection,
} from "@/ui";
import {STANDALONE_ADMIN_ROUTE_MAP} from "./admin-page-map";
import {renderStandaloneAdminPage} from "./admin-pages";
import {
  STANDALONE_ADMIN_PATHS, STANDALONE_PAGE_TITLES, STANDALONE_USER_PATHS,
  navigatePath, readFleetPeriod, type StandaloneAdminPageID, type StandaloneRouteMatch,
} from "./route";
import {
  buildStandaloneAdminNav, isNavItemActive,
  type StandaloneNavIconKey, type StandaloneNavSection,
} from "./standalone-nav";
import {
  AnnouncementsControl,
  AnnouncementsDrawer,
  StandaloneUserRouter,
  buildImplementedStandaloneUserNav,
  useUserAnnouncements,
} from "@/features/standalone/user";

const NAV_ICONS: Record<StandaloneNavIconKey, LucideIcon> = {
  dashboard: LayoutGrid,
  ops: Activity,
  usage: BarChart3,
  users: UsersRound,
  subscriptions: Package,
  "orders-dashboard": BarChart3,
  orders: ReceiptText,
  plans: Package,
  redeem: Ticket,
  promo: Gift,
  affiliates: Share2,
  groups: Layers3,
  accounts: Server,
  pricing: DollarSign,
  monitor: Activity,
  proxies: Globe,
  plugins: Puzzle,
  announcements: Megaphone,
  risk: ShieldAlert,
  "prompt-audit": MessageSquareWarning,
  "audit-logs": FileText,
  backups: DatabaseBackup,
  settings: Settings,
  keys: KeyRound,
  "batch-image": ImageIcon,
  "model-plaza": Sparkles,
  "available-channels": Compass,
  purchase: ShoppingBag,
  profile: UserCog,
  mcp: Plug,
  custom: FileText,
};

function toRailNavSections(
  sections: readonly StandaloneNavSection[],
  pathname: string,
  onSelect: () => void,
): RailNavSection[] {
  return sections.map(section => ({
    id: section.id,
    label: section.label,
    items: section.items.map(item => ({
      id: item.id,
      label: item.label,
      href: item.href,
      icon: NAV_ICONS[item.icon],
      visible: item.visible,
      active: isNavItemActive(item, pathname),
      onSelect,
    })),
  }));
}

function formatBadge(name: string): string {
  const cleaned = name.replace(/[^a-zA-Z0-9\u4e00-\u9fa5]/g, "");
  return (/^[\u4e00-\u9fa5]/.test(cleaned) ? cleaned.slice(0, 1) : cleaned.slice(0, 2).toUpperCase()) || "U";
}

function standaloneRouteTitle(route: StandaloneRouteMatch): string {
  if (route.page === "ui-gallery") return "组件目录";
  return STANDALONE_PAGE_TITLES[route.page];
}

export function StandaloneForbiddenView({
  siteName,
}: {
  siteName: string;
}) {
  useEffect(() => {
    document.title = `无权访问 · ${siteName}`;
  }, [siteName]);

  return (
    <WorkspaceStage>
      <WorkspaceContent>
        <EmptyState
          title="无权访问管理端"
          description="当前登录账号为普通用户，仅可访问用户端页面。"
          action={<Button onClick={() => navigatePath(STANDALONE_USER_PATHS.dashboard, true)}>返回仪表盘</Button>}
        />
      </WorkspaceContent>
    </WorkspaceStage>
  );
}

function StandaloneShell({
  config,
  session,
  route,
  surface,
  logout,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo;
  route: StandaloneRouteMatch;
  surface: "admin" | "user";
  logout: () => void;
}) {
  const [mobile, openMobile] = useState(false);
  const [collapsed, setCollapsed] = useState(() => {
    try {
      return localStorage.getItem("standalone-rail-collapsed-v1") === "1";
    } catch {
      return false;
    }
  });
  const toggleRail = useCallback(() => setCollapsed(prev => {
    const next = !prev;
    try { localStorage.setItem("standalone-rail-collapsed-v1", next ? "1" : "0"); } catch { /* ignore */ }
    return next;
  }), []);
  const action = useAction();
  const mainContentRef = useRef<HTMLElement>(null);
  const [announcementsOpen, setAnnouncementsOpen] = useState(false);
  const userAnnouncements = useUserAnnouncements(surface === "user");

  const siteName = config.site_name || "Sub2API";
  const pageTitle = standaloneRouteTitle(route);
  const locationKey = useLocation();
  const parsedSearch = useMemo(() => new URL(locationKey, window.location.origin).search, [locationKey]);
  const searchParams = useMemo(() => {
    const next = new URLSearchParams(parsedSearch);
    if (route.entityId) {
      next.set(route.page === "admin-accounts" ? "detail" : "inspect", route.entityId);
    }
    return next;
  }, [parsedSearch, route.entityId, route.page]);
  const queryString = searchParams.toString();
  const period = useMemo(() => readFleetPeriod(searchParams), [searchParams]);
  const updateQueryParam = useCallback((key: string, value: string, replace = false) => {
    const merged: Record<string, string | undefined> = {};
    new URLSearchParams(location.search).forEach((v, k) => { merged[k] = v; });
    if (value) merged[key] = value;
    else delete merged[key];
    navigatePath(withQuery(location.pathname, merged), replace);
  }, []);
  const adminPageId = surface === "admin" && Object.prototype.hasOwnProperty.call(STANDALONE_ADMIN_ROUTE_MAP, route.page)
    ? (route.page as StandaloneAdminPageID)
    : undefined;

  useEffect(() => {
    document.title = `${pageTitle} · ${siteName}`;
    openMobile(false);
    if (mainContentRef.current) mainContentRef.current.scrollTop = 0;
  }, [pageTitle, route.path, siteName]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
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

  const navSections = useMemo(() => {
    const raw = surface === "admin" ? buildStandaloneAdminNav() : buildImplementedStandaloneUserNav(config);
    return toRailNavSections(raw, route.path, () => openMobile(false));
  }, [config, route.path, surface]);

  const accountName = session.display_name || session.username || session.email || "用户";
  const roleLabel = session.official_role === "admin" ? "站点管理员" : "普通用户";
  const accountLinks: readonly AccountMenuLink[] = surface === "admin"
    ? [
        {id: "admin-settings", label: "系统设置", href: STANDALONE_ADMIN_PATHS["admin-settings"], icon: Settings},
        {id: "user-portal", label: "前往用户端", href: STANDALONE_USER_PATHS.dashboard, icon: Compass},
      ]
    : [
        {id: "profile", label: "个人资料与安全", href: STANDALONE_USER_PATHS.profile, icon: UserCog},
        ...(session.official_role === "admin"
          ? [{id: "admin-portal", label: "返回管理端", href: STANDALONE_ADMIN_PATHS["admin-dashboard"], icon: LayoutGrid}]
          : []),
      ];

  const doLogout = () => void action.run(async () => {
    await api("/session/logout", empty, "POST");
    clearSessionState();
    clearResourceCache();
    navigatePath("/login", true);
    logout();
  });

  return (
    <div className="workspace" data-collapsed={collapsed || undefined}>
      <aside className="rail" data-open={mobile} id="panel-nav">
        <div className="rail-head">
          <div className="rail-brand-row">
            <Brand name={siteName} />
          </div>
          {!collapsed && (
            <span className="fleet-brand-sub">{surface === "admin" ? "站点管理端" : "用户端"}</span>
          )}
        </div>

        <div className="rail-groups">
          <RailNav label={surface === "admin" ? "管理导航" : "用户导航"} sections={navSections} collapsed={collapsed} />
        </div>

        <div className="fleet-rail-footer">
          <AccountMenu
            name={accountName}
            meta={`${roleLabel} · ${siteName}`}
            badge={formatBadge(accountName)}
            tone={session.official_role === "admin" ? "accent" : "neutral"}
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

              <span className="rail-site-pill" aria-label="当前站点">{siteName}</span>
            </div>

            <div className="fleet-topbar-actions">
              {surface === "user" && (
                <AnnouncementsControl
                  unreadCount={userAnnouncements.unreadCount}
                  onOpen={() => setAnnouncementsOpen(true)}
                />
              )}
              {surface === "admin" && adminPageId === "admin-dashboard" && (
                <Segmented
                  label="统计区间"
                  value={period}
                  options={FLEET_PERIOD_OPTIONS}
                  onChange={next => updateQueryParam("period", next === "7d" ? "" : next, true)}
                />
              )}
              {session.official_role === "admin" && (
                surface === "admin" ? (
                  <Button variant="outline" size="sm" onClick={() => navigatePath(STANDALONE_USER_PATHS.dashboard)}>
                    切换用户端
                  </Button>
                ) : (
                  <Button variant="outline" size="sm" onClick={() => navigatePath(STANDALONE_ADMIN_PATHS["admin-dashboard"])}>
                    返回管理端
                  </Button>
                )
              )}
              <ThemeControl />
            </div>
          </header>

          <main ref={mainContentRef} className="fleet-main-scroll" aria-label={pageTitle}>
            <ErrorLine value={action.error} />
            <WorkspaceErrorBoundary resetKey={`${route.path}?${queryString}`}>
              {surface === "admin" ? (
                adminPageId ? (
                  renderStandaloneAdminPage({
                    pageId: adminPageId,
                    session,
                    fixedSiteKey: config.site_key,
                    period,
                    params: searchParams,
                    queryString,
                    onSectionChange: section => updateQueryParam("section", section, false),
                  })
                ) : (
                  <WorkspaceContent>
                    <EmptyState
                      title="页面不存在"
                      action={<Button variant="outline" onClick={() => navigatePath(STANDALONE_ADMIN_PATHS["admin-dashboard"], true)}>返回仪表盘</Button>}
                    />
                  </WorkspaceContent>
                )
              ) : (
                <StandaloneUserRouter
                  config={config}
                  session={session}
                  route={route}
                  announcements={userAnnouncements.items}
                  onOpenAnnouncements={() => setAnnouncementsOpen(true)}
                />
              )}
            </WorkspaceErrorBoundary>
          </main>
        </div>
      </div>
      {surface === "user" && (
        <AnnouncementsDrawer
          open={announcementsOpen}
          onClose={() => setAnnouncementsOpen(false)}
          items={userAnnouncements.items}
          loading={Boolean(userAnnouncements.state?.loading)}
          error={userAnnouncements.state?.error}
          onRefresh={userAnnouncements.refresh}
        />
      )}
    </div>
  );
}

export function StandaloneAdminWorkspace(props: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo;
  route: StandaloneRouteMatch;
  logout: () => void;
}) {
  return <StandaloneShell {...props} surface="admin" />;
}

export function StandaloneUserWorkspace(props: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo;
  route: StandaloneRouteMatch;
  logout: () => void;
}) {
  return <StandaloneShell {...props} surface="user" />;
}
