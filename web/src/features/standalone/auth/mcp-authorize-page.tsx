import {useEffect, useMemo, useRef, useState} from "react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {STANDALONE_USER_PATHS, navigatePath} from "@/app/route";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {
  userMCPAuthorizeResultSchema,
  userMCPConsentSchema,
  type UserMCPConsent,
} from "@/schemas/user";
import {
  Badge,
  Button,
  ChoiceCards,
  EllipsisText,
  ErrorLine,
  Feedback,
  FormActions,
  InsetGroup,
  InsetRow,
  PageSkeleton,
  Stack,
  StepUpDialog,
} from "@/ui";
import {formatUserError} from "@/features/standalone/user/logic";
import {
  buildMCPAuthorizeQueryString,
  needsMCPForcedTotp,
  parseMCPAuthorizationQuery,
  safeRedirectOrigin,
  validateMCPAuthorizeRedirect,
  validateMCPConsentPreview,
  type MCPAccessScope,
  type MCPAuthorization,
} from "@/features/standalone/user/mcp-logic";
import {StandaloneAuthShell} from "./auth-shell";

type PermissionMode = "read_only" | "read_write";

export function StandaloneMCPAuthorizePage({
  config,
  session,
  search,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo;
  search: string;
}) {
  const isAdmin = session.official_role === "admin";
  const [loading, setLoading] = useState(true);
  const [previewError, setPreviewError] = useState("");
  const [consent, setConsent] = useState<UserMCPConsent | null>(null);
  const [scope, setScope] = useState<MCPAccessScope>("user");
  const [permission, setPermission] = useState<PermissionMode>("read_only");
  const [stepUpOpen, setStepUpOpen] = useState(false);
  const [stepUpError, setStepUpError] = useState("");
  const [stepUpForceTotp, setStepUpForceTotp] = useState(false);
  const authRef = useRef<MCPAuthorization | null>(null);
  const generationRef = useRef(0);
  const action = useAction();

  useEffect(() => {
    const current = ++generationRef.current;
    setLoading(true);
    setPreviewError("");
    setConsent(null);
    setScope("user");
    setPermission("read_only");
    setStepUpOpen(false);
    setStepUpError("");
    action.clearError();
    authRef.current = null;

    if (!config.features.mcp) {
      setPreviewError("当前站点未启用 MCP 授权功能。");
      setLoading(false);
      return;
    }

    let request: MCPAuthorization;
    try {
      request = parseMCPAuthorizationQuery(search);
    } catch (err) {
      setPreviewError(err instanceof Error ? err.message : "授权请求参数无效。");
      setLoading(false);
      return;
    }

    void api(
      `/user/mcp/authorize${buildMCPAuthorizeQueryString(request)}`,
      userMCPConsentSchema,
    )
      .then(result => {
        if (current !== generationRef.current) return;
        validateMCPConsentPreview(result, request);
        authRef.current = Object.freeze({...request});
        setConsent(result);
      })
      .catch(err => {
        if (current !== generationRef.current) return;
        setPreviewError(formatUserError(err));
      })
      .finally(() => {
        if (current === generationRef.current) {
          setLoading(false);
        }
      });

    return () => {
      generationRef.current += 1;
      authRef.current = null;
    };
  }, [config.features.mcp, search]);

  const readOnly = permission === "read_only";
  const effectiveScope: MCPAccessScope = isAdmin ? scope : "user";
  const adminWrite = needsMCPForcedTotp(true, effectiveScope, readOnly);
  const redirectOrigin = useMemo(
    () => (consent ? safeRedirectOrigin(consent.redirect_uri) : ""),
    [consent],
  );

  const scopeOptions = useMemo(() => {
    const items: Array<{value: MCPAccessScope; title: string; description: string}> = [
      {
        value: "user",
        title: "用户范围",
        description: "仅访问当前账号的密钥、用量与个人资源。",
      },
    ];
    if (isAdmin) {
      items.push({
        value: "admin",
        title: "管理员范围",
        description: "允许调用本站管理接口，授权前需通过安全校验。",
      });
    }
    return items;
  }, [isAdmin]);

  const permissionOptions = useMemo(() => ([
    {
      value: "read_only" as const,
      title: "只读（推荐）",
      description: "仅允许查询信息，不执行创建、修改或删除操作。",
    },
    {
      value: "read_write" as const,
      title: "读写",
      description: "允许执行写操作；管理员读写授权强制要求 6 位动态码。",
    },
  ]), []);

  const submitDecision = (approved: boolean, totp = "") => {
    const current = generationRef.current;
    const authorization = authRef.current;
    if (!consent || !authorization) return;
    const expectedRedirect = consent.redirect_uri;
    const finalScope: MCPAccessScope = approved ? effectiveScope : "user";
    const finalReadOnly = approved ? readOnly : true;

    void action.run(async () => {
      setStepUpError("");
      try {
        const payload: Record<string, unknown> = {
          authorization: {...authorization},
          approved,
          scope: finalScope,
          read_only: finalReadOnly,
        };
        if (totp) payload.totp = totp;
        const res = await api(
          "/user/mcp/authorize",
          userMCPAuthorizeResultSchema,
          "POST",
          payload,
        );
        if (current !== generationRef.current) return;
        validateMCPAuthorizeRedirect(res.redirect_url, expectedRedirect);
        setStepUpOpen(false);
        window.location.assign(res.redirect_url);
      } catch (err) {
        if (current !== generationRef.current) return;
        if (err instanceof ApiError && err.code === "totp_required") {
          setStepUpForceTotp(finalScope === "admin" && !finalReadOnly);
          if (stepUpOpen) {
            setStepUpError("动态验证码不正确或已过期，请重新输入。");
          } else {
            setStepUpOpen(true);
          }
          return;
        }
        const message = formatUserError(err);
        if (stepUpOpen) setStepUpError(message);
        throw new Error(message);
      }
    });
  };

  const handleApprove = () => {
    if (adminWrite) {
      setStepUpForceTotp(true);
      setStepUpError("");
      setStepUpOpen(true);
      return;
    }
    submitDecision(true);
  };

  if (loading) {
    return (
      <StandaloneAuthShell config={config} title="MCP 授权确认" subtitle="正在校验授权请求…">
        <PageSkeleton />
      </StandaloneAuthShell>
    );
  }

  if (previewError || !consent) {
    return (
      <StandaloneAuthShell config={config} title="无法完成授权" subtitle={config.site_name || "Sub2API"}>
        <Stack>
          <ErrorLine value={previewError || "授权请求无效。"} />
          <Feedback tone="neutral">
            请确认客户端使用官方 MCP 地址发起 OAuth 2.1 PKCE 授权后重试。
          </Feedback>
          <FormActions>
            <Button variant="outline" onClick={() => navigatePath(STANDALONE_USER_PATHS["mcp-settings"], true)}>
              返回 MCP 连接
            </Button>
          </FormActions>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell
      config={config}
      title="MCP 授权确认"
      subtitle={`当前登录：${session.email || session.username || "当前账号"}`}
    >
      <Stack>
        <InsetGroup title="请求授权的客户端">
          <InsetRow label="应用名称"><strong>{consent.client_name}</strong></InsetRow>
          <InsetRow label="客户端标识">
            <EllipsisText text={consent.client_id} className="font-mono text-xs" />
          </InsetRow>
          <InsetRow label="回调来源">
            <Badge variant="soft" tone="info">{redirectOrigin || "未知"}</Badge>
          </InsetRow>
          <InsetRow label="完整回调地址">
            <EllipsisText text={consent.redirect_uri} className="font-mono text-xs" />
          </InsetRow>
          <InsetRow label="目标 MCP 端点">
            <EllipsisText text={consent.resource} className="font-mono text-xs" />
          </InsetRow>
        </InsetGroup>

        <Feedback tone="neutral">
          请确认你信任此客户端应用及回调来源；授权令牌的有效期长于当前浏览器会话，可在「MCP 连接」页随时吊销。
        </Feedback>

        <ChoiceCards
          label="授权范围"
          value={effectiveScope}
          options={scopeOptions}
          columns={isAdmin ? 2 : undefined}
          onChange={setScope}
        />

        <ChoiceCards
          label="读写权限"
          value={permission}
          options={permissionOptions}
          columns={2}
          onChange={setPermission}
        />

        {adminWrite && (
          <Feedback tone="error">
            管理员读写授权不受站点全局二次验证开关影响，提交时必须完成 6 位验证器动态码确认。
          </Feedback>
        )}

        <ErrorLine value={action.error} />

        <FormActions>
          <Button
            variant="outline"
            disabled={action.busy}
            onClick={() => submitDecision(false)}
          >
            拒绝
          </Button>
          <Button
            busy={action.busy && !stepUpOpen}
            disabled={action.busy}
            onClick={handleApprove}
          >
            同意授权
          </Button>
        </FormActions>
      </Stack>

      <StepUpDialog
        open={stepUpOpen}
        forceTotp={stepUpForceTotp}
        title="验证管理员 MCP 授权"
        description={
          stepUpForceTotp
            ? "即将向此客户端授予管理员读写权限，请输入验证器 6 位动态码以确认。"
            : "此管理员授权需要验证器 6 位动态码以确认。"
        }
        actionLabel="同意授权"
        busy={action.busy}
        error={stepUpError}
        onClose={() => {
          if (!action.busy) {
            setStepUpOpen(false);
            setStepUpError("");
          }
        }}
        onConfirm={({totp}) => submitDecision(true, totp)}
      />
    </StandaloneAuthShell>
  );
}
