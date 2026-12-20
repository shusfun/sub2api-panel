import {lazy, startTransition, Suspense, useEffect, useState} from "react";
import {createRoot} from "react-dom/client";
import {ApiError, api, clearSessionState, setSession} from "@/lib/http";
import {syncPlatforms} from "@/lib/platforms";
import {useResource} from "@/lib/requests";
import {configSchema, sessionProbeSchema, setupSchema, type SessionInfo} from "@/schemas";
import {interceptWorkspaceLinks, navigatePath, navigateTo, resolvePublicRoute} from "@/app/route";
import {Workspace} from "@/app/workspace";
import {Button, EmptyState, ErrorLine, PageSkeleton, Resource, StageCard, ToastViewport, TooltipProvider, WorkspaceErrorBoundary, WorkspaceStage} from "@/ui";
import {PublicHome} from "@/features/public/home";
import {Login} from "@/features/public/login";
import {OperatorSetup} from "@/features/public/login/setup";
import {PublicKeyUsage} from "@/features/public/public-key-usage";
import "../styles.css";

const PublicModelPlaza = lazy(() => import("@/features/workspace/model-plaza").then(module => ({default: module.PublicModelPlaza})));
const MCPConsent = lazy(() => import("@/features/workspace/mcp").then(module => ({default: module.MCPConsent})));
const PaymentResult = lazy(() => import("@/features/billing/payment").then(module => ({default: module.PaymentResult})));
const UIGallery = lazy(() => import("@/features/dev/ui-gallery").then(module => ({default: module.UIGallery})));

function useLocationTick() {
  const [, bump] = useState(0);
  useEffect(() => {
    const sync = () => startTransition(() => bump(v => v + 1));
    window.addEventListener("popstate", sync);
    document.addEventListener("click", interceptWorkspaceLinks);
    return () => {
      window.removeEventListener("popstate", sync);
      document.removeEventListener("click", interceptWorkspaceLinks);
    };
  }, []);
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
  useLocationTick();
  useOnDemandScrollbars();
  const [configRevision, refreshConfig] = useState(0);
  const config = useResource(() => api("/config", configSchema, "GET", undefined, false), "config", true, configRevision);
  useEffect(() => {
    const refresh = () => refreshConfig(value => value + 1);
    window.addEventListener("panel-site-settings-saved", refresh);
    return () => window.removeEventListener("panel-site-settings-saved", refresh);
  }, []);
  const logo = config?.value?.site_logo;
  const platforms = config?.value?.platforms;
  useEffect(() => {
    syncPlatforms(platforms);
  }, [platforms]);
  useEffect(() => {
    const href = logo || "/favicon.svg";
    const icons = Array.from(document.querySelectorAll<HTMLLinkElement>('link[rel~="icon"]'));
    if (icons.length === 0) {
      const link = document.createElement("link");
      link.rel = "icon";
      link.dataset.siteIcon = "";
      link.href = href;
      document.head.appendChild(link);
    } else {
      for (const link of icons) {
        link.href = href;
        if (href.startsWith("data:image/png")) link.type = "image/png";
        else if (href.startsWith("data:image/jpeg")) link.type = "image/jpeg";
        else if (href.startsWith("data:image/webp")) link.type = "image/webp";
        else if (href.startsWith("data:image/x-icon") || href.endsWith(".ico")) link.type = "image/x-icon";
        else if (href.endsWith(".svg")) link.type = "image/svg+xml";
        else link.removeAttribute("type");
      }
    }
  }, [logo]);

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
  const setup = useResource(() => api("/setup", setupSchema, "GET", undefined, false), "setup");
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
  }), "session");
  const [changed, setChanged] = useState<SessionInfo | null>();
  const [browsingPublic, setBrowsingPublic] = useState(false);
  const active = changed === undefined ? current?.value : changed;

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
            const allowGallery = import.meta.env.DEV || Boolean(value.dev_accounts?.length);
            if (pub.page === "ui-gallery") {
              return allowGallery ? (
                <Suspense fallback={<PageSkeleton />}>
                  <UIGallery siteName={value.site_name} siteLogo={value.site_logo} />
                </Suspense>
              ) : (
                <NotFoundState />
              );
            }
            if (setup?.value?.required) {
              return (
                <OperatorSetup
                  onComplete={next => {
                    setBrowsingPublic(false);
                    setChanged(next);
                    navigateTo("ops", undefined, true);
                  }}
                />
              );
            }
            if (pub.page === "key-usage") return <PublicKeyUsage config={value} />;
            if (pub.page === "payment-result") {
              return (
                <Suspense fallback={<PageSkeleton />}>
                  <PaymentResult config={value} session={active} params={pub.params} />
                </Suspense>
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
            if (pub.page === "mcp-consent" && active) {
              return <Suspense fallback={<PageSkeleton />}><MCPConsent config={value} admin={active.admin} query={pub.params.toString()} /></Suspense>;
            }
            if (active === null) {
              if (pub.page === "model-plaza" && (!value.model_plaza_enabled || !value.model_plaza_require_auth)) {
                return <Suspense fallback={<PageSkeleton />}><PublicModelPlaza config={value} /></Suspense>;
              }
              if (pub.page === "home" || pub.page === "public-patrol") {
                return <PublicHome config={value} session={null} page={pub.page} onEnterWorkspace={() => {}} />;
              }
              return (
                <Login
                  config={value}
                  onLogin={next => {
                    setBrowsingPublic(false);
                    setChanged(next);
                    if (pub.page !== "workspace" && pub.page !== "model-plaza" && pub.page !== "mcp-consent") navigateTo(next.admin ? "ops" : "keys", undefined, true);
                  }}
                />
              );
            }
            if ((browsingPublic && pub.page !== "model-plaza") || pub.page === "public-patrol") {
              return (
                <PublicHome
                  config={value}
                  session={active}
                  page={pub.page === "public-patrol" ? "public-patrol" : "home"}
                  onEnterWorkspace={() => {
                    setBrowsingPublic(false);
                    navigateTo(active.admin ? "ops" : "keys");
                  }}
                />
              );
            }
            return (
              <Workspace
                config={value}
                session={active}
                onOpenPublicHome={() => {
                  setBrowsingPublic(true);
                  navigatePath("/");
                }}
                logout={() => setChanged(null)}
              />
            );
          }}
        </Resource>
      </WorkspaceErrorBoundary>
    </TooltipProvider>
  );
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
