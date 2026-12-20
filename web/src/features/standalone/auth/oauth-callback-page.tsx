import {useEffect, useReducer, useRef, useState, type FormEvent} from "react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {standaloneSessionSchema} from "@/schemas/auth";
import {
  standaloneOAuthCompleteResponseSchema,
  type StandaloneOAuthProvider,
} from "@/schemas/standalone-auth";
import {navigatePath} from "@/app/route";
import {
  Button,
  EmptyState,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormSection,
  Input,
  OtpInput,
  Stack,
} from "@/ui";
import {StandaloneAuthShell} from "./auth-shell";
import {
  OAUTH_PROVIDER_LABELS,
  filterOAuthCallbackPayload,
  formatStandaloneAuthError,
  reduceTwoFactorState,
  resolveOAuthProviderFromPath,
} from "./logic";

export type PendingOAuthEmailState = {
  provider: StandaloneOAuthProvider;
  challengeId: string;
  redirect?: string;
};

export function StandaloneOAuthCallbackPage({
  config,
  pathname,
  onAuthenticated,
  onRequiresEmail,
}: {
  config: StandaloneConfig;
  pathname: string;
  onAuthenticated: (session: StandaloneSessionInfo, redirect?: string) => void;
  onRequiresEmail: (pending: PendingOAuthEmailState) => void;
}) {
  const siteName = config.site_name || "Sub2API";
  const startedRef = useRef(false);
  const [status, setStatus] = useState<"loading" | "error" | "2fa">("loading");
  const [errorMsg, setErrorMsg] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [callbackRedirect, setCallbackRedirect] = useState<string>();
  const [twoFactor, dispatchTwoFactor] = useReducer(reduceTwoFactorState, {step: "idle"});
  const action = useAction();

  useEffect(() => {
    document.title = `第三方登录回调 · ${siteName}`;
  }, [siteName]);

  useEffect(() => {
    if (startedRef.current) return;
    startedRef.current = true;

    const provider = resolveOAuthProviderFromPath(pathname, location.search);
    const filtered = filterOAuthCallbackPayload(location.search, location.hash);
    if (filtered.redirect) {
      setCallbackRedirect(filtered.redirect);
    }

    // Clear query and fragment from the URL immediately so codes/tokens never linger in history.
    if (location.search || location.hash) {
      window.history.replaceState(null, "", pathname);
    }

    if (filtered.hasError) {
      setStatus("error");
      setErrorMsg(filtered.errorText || "第三方授权未完成或已取消。");
      return;
    }

    if (!provider) {
      setStatus("error");
      setErrorMsg("无法识别第三方登录提供商，请重新发起登录。");
      return;
    }

    if (Object.keys(filtered.payload).length === 0) {
      setStatus("error");
      setErrorMsg("未接收到有效的授权回调参数，请重新发起登录。");
      return;
    }

    void (async () => {
      try {
        const res = await api(
          "/session/oauth/complete",
          standaloneOAuthCompleteResponseSchema,
          "POST",
          {
            provider,
            payload: filtered.payload,
          },
          false,
        );
        if ("requires_2fa" in res) {
          dispatchTwoFactor({
            type: "require",
            challengeId: res.challenge_id,
            maskedEmail: res.user_email_masked,
          });
          setStatus("2fa");
          return;
        }
        if ("requires_email" in res) {
          onRequiresEmail({
            provider,
            challengeId: res.challenge_id,
            redirect: filtered.redirect,
          });
          navigatePath("/auth/dingtalk/email-completion", true);
          return;
        }
        onAuthenticated(res, filtered.redirect);
      } catch (err) {
        setStatus("error");
        setErrorMsg(
          err instanceof ApiError
            ? formatStandaloneAuthError(err.code, err.message)
            : (err instanceof Error ? err.message : "第三方登录验证失败。"),
        );
      }
    })();
  }, [onAuthenticated, onRequiresEmail, pathname]);

  function submitTwoFactor(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (twoFactor.step !== "required") return;
    const challengeId = twoFactor.challengeId;
    dispatchTwoFactor({type: "submit"});
    void action.run(async () => {
      try {
        const session = await api(
          "/session/login/2fa",
          standaloneSessionSchema,
          "POST",
          {
            challenge_id: challengeId,
            totp_code: totpCode.trim(),
          },
          false,
        );
        dispatchTwoFactor({type: "authenticated"});
        onAuthenticated(session, callbackRedirect);
      } catch (err) {
        if (err instanceof ApiError && err.code === "challenge_expired") {
          dispatchTwoFactor({type: "error", message: formatStandaloneAuthError(err.code, err.message), expired: true});
          setStatus("error");
          setErrorMsg(formatStandaloneAuthError(err.code, err.message));
          return;
        }
        const message = err instanceof ApiError
          ? formatStandaloneAuthError(err.code, err.message)
          : (err instanceof Error ? err.message : "验证失败。");
        dispatchTwoFactor({type: "error", message});
        throw new Error(message);
      }
    });
  }

  const provider = resolveOAuthProviderFromPath(pathname, "");
  const providerLabel = provider ? OAUTH_PROVIDER_LABELS[provider] : "第三方";

  if (status === "2fa" && twoFactor.step === "required") {
    return (
      <StandaloneAuthShell
        config={config}
        title="二次验证"
        subtitle={
          twoFactor.maskedEmail
            ? `请输入 ${twoFactor.maskedEmail} 关联验证器的 6 位动态码`
            : `完成 ${providerLabel} 登录前请输入 6 位动态码`
        }
      >
        <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={submitTwoFactor}>
          <Field label="6 位动态验证码">
            <OtpInput
              autoFocus
              name="totp_code"
              value={totpCode}
              onChange={event => setTotpCode(event.currentTarget.value)}
              required
            />
          </Field>
          <ErrorLine value={action.error} />
          <Button type="submit" size="lg" busy={action.busy}>
            验证并登录
          </Button>
          <Button variant="link" disabled={action.busy} onClick={() => navigatePath("/login", true)}>
            返回登录
          </Button>
        </Form>
      </StandaloneAuthShell>
    );
  }

  if (status === "error") {
    return (
      <StandaloneAuthShell config={config} title="登录未完成" subtitle={`${providerLabel} 登录回调`}>
        <Stack>
          <Feedback tone="error">{errorMsg}</Feedback>
          <Button size="lg" onClick={() => navigatePath("/login", true)}>
            返回登录重试
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell config={config} title="正在完成登录" subtitle={`正在校验 ${providerLabel} 授权结果…`}>
      <EmptyState title="验证中" description="请稍候，完成后将自动进入对应页面。" />
    </StandaloneAuthShell>
  );
}

export function StandaloneDingTalkEmailCompletionPage({
  config,
  pending,
  onClearPending,
}: {
  config: StandaloneConfig;
  pending?: PendingOAuthEmailState;
  onClearPending: () => void;
}) {
  const siteName = config.site_name || "Sub2API";
  const [email, setEmail] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    document.title = `补全邮箱 · ${siteName}`;
  }, [siteName]);

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!email.trim()) return;
    // Backend S-B2 contract does not define an email-completion endpoint yet.
    setNotice("暂不可用：等待后端补全邮箱提交接口契约（例如 POST /api/session/oauth/complete-email）接入。");
  }

  if (!pending) {
    return (
      <StandaloneAuthShell config={config} title="补全邮箱" subtitle="钉钉登录">
        <Stack>
          <Feedback tone="neutral">未检测到待补全邮箱的登录会话，请重新通过钉钉发起登录。</Feedback>
          <Button size="lg" onClick={() => navigatePath("/login", true)}>
            返回登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell
      config={config}
      title="补全邮箱"
      subtitle="钉钉账号首次登录需绑定邮箱地址"
      footer={
        <footer className="auth-links">
          <Button
            size="xs"
            variant="link"
            onClick={() => {
              onClearPending();
              navigatePath("/login", true);
            }}
          >
            取消并返回登录
          </Button>
        </footer>
      }
    >
      <Form className="login-form" onSubmit={handleSubmit}>
        <FormSection plain>
          <Field label="绑定邮箱">
            <Input
              name="email"
              type="email"
              autoComplete="email"
              value={email}
              onChange={event => setEmail(event.target.value)}
              required
            />
          </Field>
        </FormSection>
        {notice && <Feedback tone="neutral">{notice}</Feedback>}
        <Button type="submit" size="lg">
          提交并继续
        </Button>
      </Form>
    </StandaloneAuthShell>
  );
}
