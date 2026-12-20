import {useEffect} from "react";
import {ArrowLeft} from "lucide-react";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {navigatePath, STANDALONE_ADMIN_PATHS, STANDALONE_USER_PATHS} from "@/app/route";
import {Button, EmptyState, InlineStack, PublicLayout} from "@/ui";
import {canViewPublicRoute, sanitizeLinkHref} from "../auth/logic";
import {safeLogoUrl} from "../auth/auth-shell";

export function StandaloneModelPlazaPage({
  config,
  session,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo | null;
}) {
  const siteName = config.site_name || "Sub2API";
  const logo = safeLogoUrl(config.site_logo);
  const docUrl = sanitizeLinkHref(config.doc_url);
  const access = canViewPublicRoute("model-plaza", config, Boolean(session), session?.official_role);
  const backHref = config.backend_mode_enabled ? "/login" : "/home";

  useEffect(() => {
    document.title = `模型广场 · ${siteName}`;
  }, [siteName]);

  const actions = (
    <InlineStack density="compact">
      <Button variant="ghost" size="sm" onClick={() => navigatePath(backHref)}>
        <ArrowLeft aria-hidden />
        {config.backend_mode_enabled ? "返回登录" : "返回首页"}
      </Button>
      {session ? (
        <Button
          size="sm"
          onClick={() => navigatePath(session.official_role === "admin" ? STANDALONE_ADMIN_PATHS["admin-dashboard"] : STANDALONE_USER_PATHS.dashboard)}
        >
          进入控制台
        </Button>
      ) : (
        <Button size="sm" onClick={() => navigatePath("/login?redirect=%2Fmodel-plaza")}>
          登录
        </Button>
      )}
    </InlineStack>
  );

  return (
    <PublicLayout
      siteName={siteName}
      siteLogo={logo}
      subtitle={config.site_subtitle}
      contactInfo={config.contact_info}
      docUrl={docUrl}
      actions={actions}
    >
      {!access.allowed && access.reason === "feature_disabled" ? (
        <EmptyState
          title="模型广场未开启"
          description="当前站点未启用模型广场功能。"
          action={<Button variant="outline" onClick={() => navigatePath(backHref)}>返回</Button>}
        />
      ) : !access.allowed && access.reason === "auth_required" ? (
        <EmptyState
          title="需要登录后查看"
          description="当前站点已设置模型广场仅限登录用户访问。"
          action={
            <Button onClick={() => navigatePath("/login?redirect=%2Fmodel-plaza")}>
              前往登录
            </Button>
          }
        />
      ) : (
        <EmptyState
          title="暂不可用"
          description="公开模型广场列表接口尚未就绪，等待后端接口契约（如 GET /api/public/model-plaza）接入。"
        />
      )}
    </PublicLayout>
  );
}
