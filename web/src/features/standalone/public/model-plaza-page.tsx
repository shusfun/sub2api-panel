import {useEffect, useState} from "react";
import {ArrowLeft} from "lucide-react";
import {api} from "@/lib/http";
import {money} from "@/lib/format";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {userModelPlazaSchema, type UserModelPlaza} from "@/schemas/user";
import {navigatePath, STANDALONE_ADMIN_PATHS, STANDALONE_USER_PATHS} from "@/app/route";
import {
  Badge,
  Button,
  EmptyState,
  ErrorLine,
  InlineStack,
  InsetGroup,
  InsetRow,
  PageSkeleton,
  PlatformBadge,
  PublicLayout,
  Stack,
} from "@/ui";
import {canViewPublicRoute, sanitizeLinkHref} from "../auth/logic";
import {safeLogoUrl} from "../auth/auth-shell";

function formatPricePerMillion(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "—";
  return money(value);
}

export function ModelPlazaContent({
  config,
  session,
  embedded = false,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo | null;
  embedded?: boolean;
}) {
  const access = canViewPublicRoute("model-plaza", config, Boolean(session), session?.official_role);
  const backHref = config.backend_mode_enabled ? "/login" : "/home";
  const endpoint = session ? "/user/models" : "/public/model-plaza";

  const [data, setData] = useState<UserModelPlaza>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!access.allowed) {
      setData(undefined);
      setError("");
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError("");
    api(endpoint, userModelPlazaSchema, "GET", undefined, Boolean(session))
      .then(result => {
        if (!cancelled) {
          setData(result);
        }
      })
      .catch(err => {
        if (cancelled) return;
        setError(err instanceof Error ? err.message : "加载模型广场失败，请稍后重试。");
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [access.allowed, endpoint, session]);

  const body = !access.allowed && access.reason === "feature_disabled" ? (
    <EmptyState
      title="模型广场未开启"
      description="当前站点未启用模型广场功能。"
      action={!embedded ? <Button variant="outline" onClick={() => navigatePath(backHref)}>返回</Button> : undefined}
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
  ) : loading ? (
    <PageSkeleton />
  ) : error ? (
    <Stack>
      <ErrorLine value={error} />
      <Button variant="outline" onClick={() => location.reload()}>重新加载</Button>
    </Stack>
  ) : !data || data.groups.length === 0 ? (
    <EmptyState title="暂无可展示模型" description="当前站点尚未配置公开模型分组。" />
  ) : (
    <Stack>
      {data.description && <p className={embedded ? "fleet-sec-hint" : "standalone-home-sub"}>{data.description}</p>}
      {data.groups.map(group => (
        <InsetGroup
          inset
          key={group.id}
          title={
            <InlineStack density="compact" wrap>
              <PlatformBadge platform={group.platform} />
              <span>{group.name}</span>
              <Badge variant="soft" tone="neutral">{group.rate_multiplier}x</Badge>
              {group.peak_rate_enabled && (
                <Badge variant="soft" tone="info">高峰 {group.peak_rate_multiplier}x</Badge>
              )}
            </InlineStack>
          }
        >
          {group.description && (
            <InsetRow label="分组说明">{group.description}</InsetRow>
          )}
          {group.models.length === 0 ? (
            <InsetRow label="模型">—</InsetRow>
          ) : (
            group.models.map(model => (
              <InsetRow key={`${group.id}:${model.name}`} label={model.name}>
                {model.pricing
                  ? model.pricing.per_request_price !== null
                    ? `${formatPricePerMillion(model.pricing.per_request_price)} / 次`
                    : `输入 ${formatPricePerMillion(model.pricing.input_price)} · 输出 ${formatPricePerMillion(model.pricing.output_price)}`
                  : "按分组费率计费"}
              </InsetRow>
            ))
          )}
        </InsetGroup>
      ))}
    </Stack>
  );

  if (embedded) {
    return (
      <div className="fleet-page">
        <header className="fleet-page-head">
          <div className="fleet-page-titles">
            <h1>模型广场</h1>
            <p className="fleet-page-summary">查看本站开放的模型分组、费率倍率与参考价格。</p>
          </div>
        </header>
        {body}
      </div>
    );
  }
  return body;
}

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
      <ModelPlazaContent config={config} session={session} />
    </PublicLayout>
  );
}
