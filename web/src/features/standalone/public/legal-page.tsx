import {useEffect} from "react";
import {ArrowLeft} from "lucide-react";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {navigatePath, STANDALONE_ADMIN_PATHS, STANDALONE_USER_PATHS} from "@/app/route";
import {date} from "@/lib/format";
import {Badge, Button, EmptyState, InlineStack, PublicLayout} from "@/ui";
import {sanitizeLinkHref} from "../auth/logic";
import {safeLogoUrl} from "../auth/auth-shell";
import {SafeRichContent} from "./safe-content";

export function StandaloneLegalPage({
  config,
  documentId,
  session,
}: {
  config: StandaloneConfig;
  documentId: string;
  session: StandaloneSessionInfo | null;
}) {
  const siteName = config.site_name || "Sub2API";
  const doc = config.agreement.docs.find(item => item.id === documentId);
  const logo = safeLogoUrl(config.site_logo);
  const docUrl = sanitizeLinkHref(config.doc_url);
  const backHref = config.backend_mode_enabled ? "/login" : "/home";

  useEffect(() => {
    document.title = `${doc?.title ?? "协议文档"} · ${siteName}`;
  }, [doc?.title, siteName]);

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
        <Button size="sm" onClick={() => navigatePath("/login")}>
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
      {!doc ? (
        <EmptyState
          title="未找到协议文档"
          description="所请求的协议文档不存在或已下线。"
          action={<Button variant="outline" onClick={() => navigatePath(backHref)}>返回</Button>}
        />
      ) : (
        <article className="standalone-legal-surface">
          <div className="standalone-legal-meta">
            <h1>{doc.title}</h1>
            {config.agreement.revision && (
              <Badge variant="soft" tone="neutral">版本 {config.agreement.revision}</Badge>
            )}
            {config.agreement.updated_at && (
              <span>更新时间：{date(config.agreement.updated_at)}</span>
            )}
          </div>
          <SafeRichContent content={doc.content_md} mode="markdown" />
        </article>
      )}
    </PublicLayout>
  );
}
