import {useEffect} from "react";
import {ArrowRight} from "lucide-react";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {navigatePath, STANDALONE_ADMIN_PATHS, STANDALONE_USER_PATHS} from "@/app/route";
import {Badge, Button, InlineStack, PlatformBadge, PublicLayout} from "@/ui";
import {
  classifyHomeContent,
  getStandaloneAuthSwitches,
  sanitizeLinkHref,
} from "../auth/logic";
import {safeLogoUrl} from "../auth/auth-shell";
import {SafeRichContent} from "./safe-content";

export function StandaloneHomePage({
  config,
  session,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo | null;
}) {
  const siteName = config.site_name || "Sub2API";
  const subtitle = config.site_subtitle || "统一模型网关控制台";
  const switches = getStandaloneAuthSwitches(config);
  const logo = safeLogoUrl(config.site_logo);
  const docUrl = sanitizeLinkHref(config.doc_url);
  const homeContent = classifyHomeContent(config.home_content);
  const isAdmin = session?.official_role === "admin";
  const consoleHref = isAdmin
    ? STANDALONE_ADMIN_PATHS["admin-dashboard"]
    : STANDALONE_USER_PATHS.dashboard;

  useEffect(() => {
    document.title = siteName;
  }, [siteName]);

  const topActions = (
    <InlineStack density="compact">
      {!config.backend_mode_enabled && config.features.model_plaza && (
        (!config.features.model_plaza_require_auth || Boolean(session)) && (
          <Button variant="ghost" size="sm" onClick={() => navigatePath("/model-plaza")}>
            模型广场
          </Button>
        )
      )}
      {!config.backend_mode_enabled && (
        <Button variant="ghost" size="sm" onClick={() => navigatePath("/key-usage")}>
          密钥用量
        </Button>
      )}
      {session ? (
        <Button size="sm" onClick={() => navigatePath(consoleHref)}>
          进入控制台
        </Button>
      ) : (
        <>
          {switches.showRegister && (
            <Button variant="outline" size="sm" onClick={() => navigatePath("/register")}>
              注册
            </Button>
          )}
          <Button size="sm" onClick={() => navigatePath("/login")}>
            登录
          </Button>
        </>
      )}
    </InlineStack>
  );

  if (homeContent.kind === "url") {
    return (
      <PublicLayout
        siteName={siteName}
        siteLogo={logo}
        subtitle={config.site_subtitle}
        contactInfo={config.contact_info}
        docUrl={docUrl}
        actions={topActions}
        flush
      >
        <div className="standalone-home-frame-wrap">
          <iframe
            className="standalone-home-frame"
            title={siteName}
            src={homeContent.url}
            sandbox="allow-scripts allow-forms allow-popups"
            referrerPolicy="no-referrer"
          />
        </div>
      </PublicLayout>
    );
  }

  const endpointDisplay = config.api_base_url || location.origin;
  const primaryActions = (
    <InlineStack wrap>
      {session ? (
        <Button size="lg" onClick={() => navigatePath(consoleHref)}>
          进入控制台
          <ArrowRight aria-hidden />
        </Button>
      ) : (
        <>
          <Button size="lg" onClick={() => navigatePath("/login")}>
            登录
            <ArrowRight aria-hidden />
          </Button>
          {switches.showRegister && (
            <Button size="lg" variant="outline" onClick={() => navigatePath("/register")}>
              创建账号
            </Button>
          )}
        </>
      )}
      <Button size="lg" variant="ghost" onClick={() => navigatePath("/key-usage")}>
        查询密钥用量
      </Button>
    </InlineStack>
  );

  return (
    <PublicLayout
      siteName={siteName}
      siteLogo={logo}
      subtitle={config.site_subtitle}
      contactInfo={config.contact_info}
      docUrl={docUrl}
      actions={topActions}
    >
      <section className="standalone-home-hero" data-compact={config.compact_home_enabled || undefined}>
        {!config.compact_home_enabled && (
          <InlineStack wrap>
            <Badge variant="soft" tone={switches.showRegister ? "ok" : "neutral"}>
              {switches.showRegister ? "开放注册" : "受邀访问"}
            </Badge>
            {config.features.model_plaza && <Badge variant="soft" tone="info">模型广场</Badge>}
            {config.features.channel_monitor && <Badge variant="soft" tone="neutral">渠道监控</Badge>}
          </InlineStack>
        )}
        <h1 className="standalone-home-title">{siteName}</h1>
        <p className="standalone-home-sub">{subtitle}</p>
        {homeContent.kind !== "empty" && (
          <SafeRichContent content={homeContent.raw} mode={homeContent.kind} />
        )}
        {primaryActions}
      </section>

      {!config.compact_home_enabled && (
        <section className="standalone-info-grid" aria-label="站点信息">
          <article className="standalone-info-card">
            <h3>网关地址</h3>
            <span className="code-mono">{endpointDisplay}</span>
            {config.custom_endpoints.length > 0 && (
              <InlineStack wrap>
                {config.custom_endpoints.slice(0, 3).map(ep => (
                  <Badge key={ep.endpoint} variant="soft" tone="neutral">
                    {ep.name}
                  </Badge>
                ))}
              </InlineStack>
            )}
          </article>

          {config.platforms.length > 0 && (
            <article className="standalone-info-card">
              <h3>支持平台</h3>
              <InlineStack wrap>
                {config.platforms.map(platform => (
                  <PlatformBadge key={platform.id} platform={platform.id} />
                ))}
              </InlineStack>
            </article>
          )}

          {config.agreement.enabled && config.agreement.docs.length > 0 && (
            <article className="standalone-info-card">
              <h3>站点协议</h3>
              <InlineStack wrap>
                {config.agreement.docs.map(doc => (
                  <Button
                    key={doc.id}
                    variant="link"
                    size="xs"
                    onClick={() => navigatePath(`/legal/${encodeURIComponent(doc.id)}`)}
                  >
                    {doc.title}
                  </Button>
                ))}
              </InlineStack>
            </article>
          )}
        </section>
      )}
    </PublicLayout>
  );
}
