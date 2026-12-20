import {useCallback, useEffect, useReducer, useRef, useState, type FormEvent} from "react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {
  standaloneOAuthCompleteEmailResponseSchema,
  standaloneOAuthCompleteResponseSchema,
  standaloneSendCodeResponseSchema,
  standaloneSessionSchema,
  type StandaloneOAuthProvider,
} from "@/schemas/auth";
import {navigatePath} from "@/app/route";
import {
  Button,
  CaptchaFrame,
  CountdownButton,
  EmptyState,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormSection,
  InlineStack,
  Input,
  OtpInput,
  PasswordInput,
  Stack,
} from "@/ui";
import {StandaloneAuthShell} from "./auth-shell";
import {
  OAUTH_PROVIDER_LABELS,
  buildCaptchaPayload,
  filterOAuthCallbackPayload,
  formatStandaloneAuthError,
  getStandaloneAuthSwitches,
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
  onAuthenticated,
}: {
  config: StandaloneConfig;
  pending?: PendingOAuthEmailState;
  onClearPending: () => void;
  onAuthenticated: (session: StandaloneSessionInfo, redirect?: string) => void;
}) {
  const siteName = config.site_name || "Sub2API";
  const switches = getStandaloneAuthSwitches(config);
  const [challengeId, setChallengeId] = useState(pending?.challengeId ?? "");
  const [mode, setMode] = useState<"create" | "bind">("create");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPwd, setShowPwd] = useState(false);
  const [verifyCode, setVerifyCode] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [notice, setNotice] = useState("");
  const [countdown, setCountdown] = useState(0);
  const [proof, setProof] = useState({token: "", randstr: ""});
  const [captchaRevision, setCaptchaRevision] = useState(0);
  const [twoFactor, dispatchTwoFactor] = useReducer(reduceTwoFactorState, {step: "idle"});
  const sendAction = useAction();
  const action = useAction();

  useEffect(() => {
    document.title = `补全邮箱 · ${siteName}`;
  }, [siteName]);

  useEffect(() => {
    if (countdown <= 0) return;
    const timer = window.setInterval(() => setCountdown(v => Math.max(0, v - 1)), 1000);
    return () => window.clearInterval(timer);
  }, [countdown > 0]);

  useEffect(() => {
    if (pending?.challengeId) {
      setChallengeId(pending.challengeId);
    }
  }, [pending?.challengeId]);

  const handleProof = useCallback((token: string, randstr: string) => {
    setProof({token, randstr});
  }, []);

  const resetCaptcha = useCallback(() => {
    setProof({token: "", randstr: ""});
    setCaptchaRevision(v => v + 1);
  }, []);

  async function handleSendVerifyCode(): Promise<number | false> {
    if (!pending || !challengeId) return false;
    const trimmedEmail = email.trim();
    if (!trimmedEmail) {
      await sendAction.run(async () => {
        throw new Error("请先填写邮箱地址。");
      });
      return false;
    }
    const captchaFields = buildCaptchaPayload(switches.supportedCaptcha, proof);
    if (switches.supportedCaptcha && Object.keys(captchaFields).length === 0) {
      await sendAction.run(async () => {
        throw new Error("请先完成人机验证。");
      });
      return false;
    }
    let nextCooldown: number | false = false;
    setNotice("");
    await sendAction.run(async () => {
      try {
        const res = await api(
          "/session/oauth/send-verify-code",
          standaloneSendCodeResponseSchema,
          "POST",
          {
            challenge_id: challengeId,
            email: trimmedEmail,
            ...captchaFields,
          },
          false,
        );
        const seconds = res.cooldown_seconds > 0 ? res.cooldown_seconds : 60;
        setCountdown(seconds);
        setNotice("验证码已发送，请查收邮箱。");
        if (switches.supportedCaptcha) {
          resetCaptcha();
        }
        nextCooldown = seconds;
      } catch (err) {
        resetCaptcha();
        if (err instanceof ApiError && err.code === "email_taken") {
          setMode("bind");
          setNotice("该邮箱已存在账号，请使用原账号密码完成绑定。");
          return;
        }
        if (err instanceof ApiError && err.code === "challenge_expired") {
          onClearPending();
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
    return nextCooldown;
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!pending || !challengeId) return;
    setNotice("");
    sendAction.clearError();
    void action.run(async () => {
      const trimmedEmail = email.trim();
      if (!trimmedEmail) {
        throw new Error("请输入邮箱地址。");
      }
      if (mode === "create" && password.length < 6) {
        throw new Error("新账号密码至少需要 6 个字符。");
      }
      if (!password) {
        throw new Error("请输入密码。");
      }
      if (mode === "create" && switches.showEmailVerify && !verifyCode.trim()) {
        throw new Error("请输入邮箱验证码。");
      }
      const captchaFields = mode === "create" ? buildCaptchaPayload(switches.supportedCaptcha, proof) : {};
      if (mode === "create" && switches.supportedCaptcha && Object.keys(captchaFields).length === 0) {
        throw new Error("请先完成人机验证。");
      }
      const body: Record<string, unknown> = {
        challenge_id: challengeId,
        email: trimmedEmail,
        password,
        action: mode,
        ...captchaFields,
      };
      if (mode === "create" && verifyCode.trim()) {
        body.verify_code = verifyCode.trim();
      }
      try {
        const res = await api(
          "/session/oauth/complete-email",
          standaloneOAuthCompleteEmailResponseSchema,
          "POST",
          body,
          false,
        );
        if ("requires_2fa" in res) {
          setTotpCode("");
          dispatchTwoFactor({
            type: "require",
            challengeId: res.challenge_id,
            maskedEmail: res.user_email_masked,
          });
          resetCaptcha();
          return;
        }
        if ("requires_bind" in res) {
          setChallengeId(res.challenge_id);
          if (res.email) setEmail(res.email);
          setMode("bind");
          setNotice("该邮箱已存在账号，请使用原账号密码完成绑定。");
          resetCaptcha();
          return;
        }
        onClearPending();
        onAuthenticated(res, pending.redirect);
      } catch (err) {
        resetCaptcha();
        if (err instanceof ApiError && err.code === "challenge_expired") {
          onClearPending();
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
  }

  function submitTwoFactor(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (twoFactor.step !== "required" || !pending) return;
    const activeChallengeId = twoFactor.challengeId;
    dispatchTwoFactor({type: "submit"});
    void action.run(async () => {
      try {
        const session = await api(
          "/session/login/2fa",
          standaloneSessionSchema,
          "POST",
          {
            challenge_id: activeChallengeId,
            totp_code: totpCode.trim(),
          },
          false,
        );
        dispatchTwoFactor({type: "authenticated"});
        onClearPending();
        onAuthenticated(session, pending.redirect);
      } catch (err) {
        if (err instanceof ApiError && err.code === "challenge_expired") {
          dispatchTwoFactor({type: "error", message: formatStandaloneAuthError(err.code, err.message), expired: true});
          onClearPending();
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        const message = err instanceof ApiError
          ? formatStandaloneAuthError(err.code, err.message)
          : (err instanceof Error ? err.message : "验证失败。");
        dispatchTwoFactor({type: "error", message});
        throw new Error(message);
      }
    });
  }

  const providerLabel = pending ? OAUTH_PROVIDER_LABELS[pending.provider] : "第三方";

  if (!pending) {
    return (
      <StandaloneAuthShell config={config} title="补全邮箱" subtitle={`${providerLabel}登录`}>
        <Stack>
          <Feedback tone="neutral">未检测到待补全邮箱的登录会话，请重新发起第三方登录。</Feedback>
          <Button size="lg" onClick={() => navigatePath("/login", true)}>
            返回登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  if (twoFactor.step === "required") {
    return (
      <StandaloneAuthShell
        config={config}
        title="二次验证"
        subtitle={
          twoFactor.maskedEmail
            ? `请输入 ${twoFactor.maskedEmail} 关联验证器的 6 位动态码`
            : `完成 ${providerLabel} 账号绑定前请输入 6 位动态码`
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
          <Button
            variant="link"
            disabled={action.busy}
            onClick={() => {
              onClearPending();
              navigatePath("/login", true);
            }}
          >
            取消并返回登录
          </Button>
        </Form>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell
      config={config}
      title={mode === "bind" ? "绑定已有账号" : "补全邮箱"}
      subtitle={mode === "bind" ? `验证已有账号密码以关联 ${providerLabel}` : `${providerLabel} 账号首次登录需绑定邮箱并设置密码`}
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
      <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={handleSubmit}>
        <InlineStack density="compact">
          <Button
            size="sm"
            variant={mode === "create" ? "outline" : "ghost"}
            disabled={action.busy}
            onClick={() => {
              setMode("create");
              setNotice("");
              sendAction.clearError();
              action.clearError();
            }}
          >
            创建新账号
          </Button>
          <Button
            size="sm"
            variant={mode === "bind" ? "outline" : "ghost"}
            disabled={action.busy}
            onClick={() => {
              setMode("bind");
              setNotice("");
              sendAction.clearError();
              action.clearError();
            }}
          >
            绑定已有账号
          </Button>
        </InlineStack>
        <FormSection plain>
          <Field label="邮箱">
            <Input
              name="email"
              type="email"
              autoComplete="email"
              value={email}
              onChange={event => setEmail(event.target.value)}
              required
            />
          </Field>
          <Field label={mode === "bind" ? "原账号密码" : "设置密码"}>
            <PasswordInput
              name="password"
              visible={showPwd}
              onVisibleChange={setShowPwd}
              autoComplete={mode === "bind" ? "current-password" : "new-password"}
              value={password}
              onChange={event => setPassword(event.target.value)}
              required
            />
          </Field>
          {mode === "create" && switches.showEmailVerify && (
            <Field label="邮箱验证码">
              <div className="auth-inline-row">
                <OtpInput
                  name="verify_code"
                  value={verifyCode}
                  onChange={event => setVerifyCode(event.currentTarget.value)}
                  required
                />
                <CountdownButton
                  size="sm"
                  variant="outline"
                  countdown={countdown}
                  busy={sendAction.busy}
                  disabled={action.busy}
                  onTrigger={handleSendVerifyCode}
                />
              </div>
            </Field>
          )}
        </FormSection>
        {mode === "create" && switches.supportedCaptcha && (
          <CaptchaFrame key={captchaRevision} config={switches.supportedCaptcha} onProof={handleProof} />
        )}
        {notice && <Feedback tone="neutral">{notice}</Feedback>}
        <ErrorLine value={sendAction.error || action.error} />
        <Button type="submit" size="lg" busy={action.busy}>
          {mode === "bind" ? "验证并绑定" : "提交并继续"}
        </Button>
      </Form>
    </StandaloneAuthShell>
  );
}
