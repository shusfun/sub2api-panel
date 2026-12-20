import {lazy, startTransition, Suspense, useEffect, useState} from "react";
import {createRoot} from "react-dom/client";
import {ApiError, api, clearSessionState, setSession} from "@/lib/http";
import {setNavigationMode} from "@/lib/navigation";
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
  StandaloneUserWorkspace,
} from "@/app/standalone-workspace";
import {
  StandaloneAuthShell,
  StandaloneDingTalkEmailCompletionPage,
  StandaloneEmailVerifyPage,
  StandaloneForgotPasswordPage,
  StandaloneLoginPage,
  StandaloneOAuthCallbackPage,
  StandaloneRegisterPage,
  StandaloneResetPasswordPage,
  canViewPublicRoute,
  resolvePostAuthDestination,
  sanitizeInternalRedirect,
  type PendingOAuthEmailState,
  type PendingRegistrationDraft,
} from "@/features/standalone/auth";
import {
  StandaloneHomePage,
  StandaloneKeyUsagePage,
  StandaloneLegalPage,
  StandaloneModelPlazaPage,
} from "@/features/standalone/public";
import {Button, EmptyState, ErrorLine, Feedback, PageSkeleton, Resource, StageCard, ToastViewport, TooltipProvider, WorkspaceErrorBoundary, WorkspaceStage} from "@/ui";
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
  const deployMode = config?.value?.mode;
  useEffect(() => {
    setNavigationMode(deployMode);
  }, [deployMode]);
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
                  onLogin={next => setChanged(next)}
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
  onLogin,
  logout,
}: {
  config: StandaloneConfig;
  active: SessionInfo | null | undefined;
  onLogin: (session: SessionInfo) => void;
  logout: () => void;
}) {
  const [pendingReg, setPendingReg] = useState<PendingRegistrationDraft>();
  const [pendingOAuthEmail, setPendingOAuthEmail] = useState<PendingOAuthEmailState>();

  const matched = matchStandaloneRoute(location.pathname);
  const searchParams = new URLSearchParams(location.search);
  const redirectParam = searchParams.get("redirect");
  const standaloneSession = active && active.mode === "standalone" ? active : null;
  const isAuthOnlyPage = Boolean(
    matched && (
      matched.page === "login" ||
      matched.page === "register" ||
      matched.page === "email-verify" ||
      matched.page === "forgot-password" ||
      matched.page === "reset-password" ||
      matched.page === "setup" ||
      matched.page === "auth-callback" ||
      matched.page === "auth-oauth-callback" ||
      matched.page === "auth-linuxdo-callback" ||
      matched.page === "auth-wechat-callback" ||
      matched.page === "auth-dingtalk-callback" ||
      matched.page === "auth-dingtalk-email-completion" ||
      matched.page === "auth-oidc-callback"
    ),
  );

  const redirectTarget = (() => {
    if (!matched || active === undefined) return undefined;
    if (matched.page === "root") {
      if (standaloneSession) {
        if (standaloneSession.official_role === "admin") {
          return STANDALONE_ADMIN_PATHS["admin-dashboard"];
        }
        return config.backend_mode_enabled ? STANDALONE_USER_PATHS.dashboard : "/home";
      }
      if (active === null) {
        return config.backend_mode_enabled ? "/login" : "/home";
      }
    }
    if (matched.redirectTo) {
      return matched.redirectTo + location.search + location.hash;
    }
    if (standaloneSession) {
      if (isAuthOnlyPage) {
        return resolvePostAuthDestination(standaloneSession.official_role, redirectParam);
      }
      if (matched.page === "home") {
        const homeAccess = canViewPublicRoute("home", config, true, standaloneSession.official_role);
        if (!homeAccess.allowed && homeAccess.reason === "backend_mode_redirect") {
          return STANDALONE_USER_PATHS.dashboard;
        }
      }
      return undefined;
    }
    if (active === null) {
      if (matched.page === "home") {
        const homeAccess = canViewPublicRoute("home", config, false);
        if (!homeAccess.allowed && homeAccess.reason === "backend_mode_redirect") {
          return "/login";
        }
      }
      if (matched.area === "user" || matched.area === "admin") {
        const safeBack = sanitizeInternalRedirect(location.pathname + location.search);
        return safeBack ? `/login?redirect=${encodeURIComponent(safeBack)}` : "/login";
      }
    }
    return undefined;
  })();

  useEffect(() => {
    if (redirectTarget && redirectTarget !== location.pathname + location.search + location.hash) {
      navigatePath(redirectTarget, true);
    }
  }, [redirectTarget]);

  const finishAuth = (next: SessionInfo, overrideRedirect?: string) => {
    if (next.mode !== "standalone") return;
    setPendingReg(undefined);
    setPendingOAuthEmail(undefined);
    onLogin(next);
    navigatePath(resolvePostAuthDestination(next.official_role, overrideRedirect ?? redirectParam), true);
  };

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
  if (redirectTarget && redirectTarget !== location.pathname + location.search + location.hash) {
    return <PageSkeleton />;
  }
  if (active && active.mode !== "standalone") {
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

  if (matched.page === "home") {
    return <StandaloneHomePage config={config} session={standaloneSession} />;
  }
  if (matched.page === "key-usage") {
    return <StandaloneKeyUsagePage config={config} />;
  }
  if (matched.page === "legal") {
    return <StandaloneLegalPage config={config} documentId={matched.slug ?? ""} session={standaloneSession} />;
  }
  if (matched.page === "model-plaza" && !standaloneSession) {
    return <StandaloneModelPlazaPage config={config} session={null} />;
  }

  if (!standaloneSession) {
    switch (matched.page) {
      case "login":
        return (
          <StandaloneLoginPage
            config={config}
            redirectParam={redirectParam}
            onAuthenticated={session => finishAuth(session)}
          />
        );
      case "register":
        return (
          <StandaloneRegisterPage
            config={config}
            redirectParam={redirectParam}
            onAuthenticated={session => finishAuth(session)}
            onPendingVerify={setPendingReg}
          />
        );
      case "email-verify":
        return (
          <StandaloneEmailVerifyPage
            config={config}
            redirectParam={redirectParam}
            draft={pendingReg}
            onClearDraft={() => setPendingReg(undefined)}
            onAuthenticated={session => finishAuth(session)}
          />
        );
      case "forgot-password":
        return <StandaloneForgotPasswordPage config={config} redirectParam={redirectParam} />;
      case "reset-password":
        return <StandaloneResetPasswordPage config={config} redirectParam={redirectParam} />;
      case "auth-callback":
      case "auth-oauth-callback":
      case "auth-linuxdo-callback":
      case "auth-wechat-callback":
      case "auth-dingtalk-callback":
      case "auth-oidc-callback":
        return (
          <StandaloneOAuthCallbackPage
            config={config}
            pathname={matched.path}
            onAuthenticated={(session, dest) => finishAuth(session, dest)}
            onRequiresEmail={setPendingOAuthEmail}
          />
        );
      case "auth-dingtalk-email-completion":
        return (
          <StandaloneDingTalkEmailCompletionPage
            config={config}
            pending={pendingOAuthEmail}
            onClearPending={() => setPendingOAuthEmail(undefined)}
            onAuthenticated={(session, dest) => finishAuth(session, dest)}
          />
        );
      case "setup":
        return (
          <StandaloneAuthShell config={config} title="站点初始化" subtitle={config.site_name || "Sub2API"}>
            <Feedback tone="neutral">单站面板接管已初始化的官方 Sub2API 站点；如需初始化官方数据库，请在官方站点服务完成。</Feedback>
            <Button variant="outline" onClick={() => navigatePath("/login")}>前往登录</Button>
          </StandaloneAuthShell>
        );
      case "auth-wechat-payment-callback":
        return (
          <StandaloneAuthShell config={config} title="微信支付回调" subtitle={config.site_name || "Sub2API"}>
            <Feedback tone="neutral">支付回调结果将在用户端结算模块接入后展示。</Feedback>
            <Button variant="outline" onClick={() => navigatePath("/login")}>返回登录</Button>
          </StandaloneAuthShell>
        );
      default:
        return <PageSkeleton />;
    }
  }

  if (matched.area === "admin") {
    if (standaloneSession.official_role !== "admin") {
      return <StandaloneForbiddenView siteName={config.site_name || "Sub2API"} />;
    }
    return <StandaloneAdminWorkspace config={config} session={standaloneSession} route={matched} logout={logout} />;
  }
  return <StandaloneUserWorkspace config={config} session={standaloneSession} route={matched} logout={logout} />;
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
