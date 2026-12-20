import {lazy, startTransition, Suspense, useEffect, useState} from "react";
import {createRoot} from "react-dom/client";
import {ApiError, api, clearSessionState, setSession} from "@/lib/http";
import {syncPlatforms} from "@/lib/platforms";
import {invalidateResourceCache, useResource} from "@/lib/requests";
import {configSchema, sessionProbeSchema, setupSchema, type SessionInfo, type StandaloneConfig} from "@/schemas";
import {
  interceptStandaloneLinks,
  interceptWorkspaceLinks,
  matchStandaloneRoute,
  navigatePath,
  navigateTo,
  resolvePublicRoute,
  STANDALONE_ADMIN_PATHS,
  STANDALONE_USER_PATHS,
} from "@/app/route";
import {Workspace} from "@/app/workspace";
import {
  StandaloneAdminWorkspace,
  StandaloneForbiddenView,
  StandaloneUnauthShell,
  StandaloneUserWorkspace,
} from "@/app/standalone-workspace";
import {Button, EmptyState, ErrorLine, PageSkeleton, Resource, StageCard, ToastViewport, TooltipProvider, WorkspaceErrorBoundary, WorkspaceStage} from "@/ui";
import {Login} from "@/features/public/login";
import {OperatorSetup} from "@/features/public/login/setup";
import "../styles.css";

const UIGallery = lazy(() => import("@/features/dev/ui-gallery").then(module => ({default: module.UIGallery})));

function useLocationTick(isStandalone: boolean) {
  const [, bump] = useState(0);
  useEffect(() => {
    const sync = () => startTransition(() => bump(v => v + 1));
    const onClick = isStandalone ? interceptStandaloneLinks : interceptWorkspaceLinks;
    window.addEventListener("popstate", sync);
    document.addEventListener("click", onClick);
    return () => {
      window.removeEventListener("popstate", sync);
      document.removeEventListener("click", onClick);
    };
  }, [isStandalone]);
}

function useOnDemandScrollbars() {
  useEffect(() => {
    const timers = new WeakMap<Element, number>();
    const onScroll = (event: Event) => {
      const target = event.target === document ? document.scrollingElement : event.target;
      if (!(target instanceof Element)) return;
      target.setAttribute("data-scrolling", "");
      const prev = timers.get(target);
      if (prev !== undefined) window.clearTimeout(prev);
      timers.set(
        target,
        window.setTimeout(() => {
          target.removeAttribute("data-scrolling");
          timers.delete(target);
        }, 850),
      );
    };
    document.addEventListener("scroll", onScroll, {capture: true, passive: true});
    return () => document.removeEventListener("scroll", onScroll, {capture: true});
  }, []);
}

function App() {
  useOnDemandScrollbars();
  const [configRevision, refreshConfig] = useState(0);
  const config = useResource(() => api("/config", configSchema, "GET", undefined, false), "config", true, configRevision);
  const isStandalone = config?.value?.mode === "standalone";
  useLocationTick(isStandalone);
  useEffect(() => {
    const refresh = () => refreshConfig(value => value + 1);
    window.addEventListener("panel-site-settings-saved", refresh);
    return () => window.removeEventListener("panel-site-settings-saved", refresh);
  }, []);
  const platforms = config?.value?.platforms;
  useEffect(() => {
    syncPlatforms(platforms);
  }, [platforms]);

  useEffect(() => {
    const timers = new WeakMap<Element, number>();
    const onScroll = (event: Event) => {
      const raw = event.target;
      const el = raw instanceof Document ? raw.documentElement : raw instanceof Element ? raw : null;
      if (!el) return;
      el.setAttribute("data-scrolling", "1");
      const prev = timers.get(el);
      if (prev !== undefined) window.clearTimeout(prev);
      timers.set(el, window.setTimeout(() => {
        el.removeAttribute("data-scrolling");
        timers.delete(el);
      }, 850));
    };
    window.addEventListener("scroll", onScroll, {capture: true, passive: true});
    return () => window.removeEventListener("scroll", onScroll, {capture: true});
  }, []);
  const setup = useResource(
    () => api("/setup", setupSchema, "GET", undefined, false),
    "setup",
    config?.value?.mode === "center",
  );
  const [sessionRevision, refreshSession] = useState(0);
  const current = useResource(() => api("/session", sessionProbeSchema).then(res => {
    if (!res.authenticated) {
      clearSessionState();
      return null;
    }
    return res;
  }).catch(error => {
    if (error instanceof ApiError && error.status === 401) {
      clearSessionState();
      return null;
    }
    throw error;
  }), "session", true, sessionRevision);
  const [changed, setChanged] = useState<SessionInfo | null>();
  const active = changed === undefined ? current?.value : changed;

  useEffect(() => {
    const refresh = () => {
      invalidateResourceCache("session");
      invalidateResourceCache("fleet-session");
      refreshSession(value => value + 1);
    };
    window.addEventListener("panel-session-updated", refresh);
    return () => window.removeEventListener("panel-session-updated", refresh);
  }, []);

  useEffect(() => {
    if (sessionRevision > 0 && current && !current.loading && current.value !== undefined) {
      setChanged(current.value);
    }
  }, [sessionRevision, current?.loading, current?.value]);

  useEffect(() => {
    setSession(active ?? undefined);
  }, [active]);

  useEffect(() => {
    const end = () => {
      clearSessionState();
      setChanged(null);
    };
    window.addEventListener("panel-session-ended", end);
    return () => window.removeEventListener("panel-session-ended", end);
  }, []);

  const pub = resolvePublicRoute();

  return (
    <TooltipProvider>
      <ToastViewport />
      <WorkspaceErrorBoundary resetKey={location.pathname + location.search}>
        <Resource state={config}>
          {value => {
            if (value.mode === "standalone") {
              if (current?.error && changed === undefined) {
                return (
                  <StageCard title="读不到登录状态">
                    <ErrorLine value={current.error} />
                    <Button size="lg" onClick={() => location.reload()}>重新加载</Button>
                  </StageCard>
                );
              }
              return (
                <StandaloneEntry
                  config={value}
                  active={active}
                  logout={() => setChanged(null)}
                />
              );
            }
            const allowGallery = import.meta.env.DEV || Boolean(value.dev_accounts.length);
            if (pub.page === "ui-gallery") {
              return allowGallery ? (
                <Suspense fallback={<PageSkeleton />}>
                  <UIGallery siteName={value.site_name} />
                </Suspense>
              ) : (
                <NotFoundState />
              );
            }
            if (setup?.value?.required) {
              return (
                <OperatorSetup
                  onComplete={next => {
                    setChanged(next);
                    navigateTo("overview", undefined, true);
                  }}
                />
              );
            }
            if (current?.error && changed === undefined) {
              return (
                <StageCard title="读不到登录状态">
                  <ErrorLine value={current.error} />
                  <Button size="lg" onClick={() => location.reload()}>重新加载</Button>
                </StageCard>
              );
            }
            if (active === undefined) return <PageSkeleton />;
            if (pub.page === "missing") return <NotFoundState />;
            if (active === null) {
              return (
                <Login
                  config={value}
                  onLogin={next => {
                    setChanged(next);
                    if (pub.page !== "workspace" || location.pathname === "/login") navigateTo("overview", undefined, true);
                  }}
                />
              );
            }
            if (active.mode !== "center") {
              return (
                <StageCard title="会话模式不匹配">
                  <EmptyState
                    title="当前会话与站点模式不一致"
                    description="请重新加载页面或重新登录。"
                    action={<Button onClick={() => location.reload()}>重新加载</Button>}
                  />
                </StageCard>
              );
            }
            return (
              <Workspace
                config={value}
                session={active}
                logout={() => setChanged(null)}
              />
            );
          }}
        </Resource>
      </WorkspaceErrorBoundary>
    </TooltipProvider>
  );
}

function StandaloneEntry({
  config,
  active,
  logout,
}: {
  config: StandaloneConfig;
  active: SessionInfo | null | undefined;
  logout: () => void;
}) {
  const matched = matchStandaloneRoute(location.pathname);
  const redirectTarget = (() => {
    if (!matched) return undefined;
    if (active && active.mode === "standalone") {
      if (matched.page === "login" || matched.page === "root") {
        return active.official_role === "admin"
          ? STANDALONE_ADMIN_PATHS["admin-dashboard"]
          : (matched.page === "login" ? STANDALONE_USER_PATHS.dashboard : "/home");
      }
    }
    return matched.redirectTo;
  })();

  useEffect(() => {
    if (redirectTarget && redirectTarget !== location.pathname) {
      navigatePath(redirectTarget + location.search, true);
    }
  }, [redirectTarget]);

  if (matched?.page === "ui-gallery") {
    return import.meta.env.DEV ? (
      <Suspense fallback={<PageSkeleton />}>
        <UIGallery siteName={config.site_name} />
      </Suspense>
    ) : (
      <NotFoundState />
    );
  }
  if (active === undefined) return <PageSkeleton />;
  if (!matched) return <NotFoundState />;
  if (redirectTarget && redirectTarget !== location.pathname) return <PageSkeleton />;
  if (active === null) {
    return <StandaloneUnauthShell config={config} route={matched} />;
  }
  if (active.mode !== "standalone") {
    return (
      <StageCard title="会话模式不匹配">
        <EmptyState
          title="当前会话与站点模式不一致"
          description="请重新加载页面或重新登录。"
          action={<Button onClick={() => location.reload()}>重新加载</Button>}
        />
      </StageCard>
    );
  }
  if (matched.area === "admin") {
    if (active.official_role !== "admin") {
      return <StandaloneForbiddenView siteName={config.site_name || "Sub2API"} />;
    }
    return <StandaloneAdminWorkspace config={config} session={active} route={matched} logout={logout} />;
  }
  return <StandaloneUserWorkspace config={config} session={active} route={matched} logout={logout} />;
}

function NotFoundState() {
  return (
    <WorkspaceStage>
      <div className="flex flex-1 items-center justify-center">
        <EmptyState
          title="页面不存在"
          action={<Button variant="outline" onClick={() => navigatePath("/")}>返回首页</Button>}
        />
      </div>
    </WorkspaceStage>
  );
}

const root = document.querySelector("#root");
if (root) createRoot(root).render(<App />);
