import {useCallback, useEffect, useReducer, useState, type FormEvent} from "react";
import {KeyRound} from "lucide-react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {
  standaloneLoginResponseSchema,
  standalonePasskeyBeginResponseSchema,
  type StandaloneOAuthProvider,
} from "@/schemas/standalone-auth";
import {standaloneSessionSchema} from "@/schemas/auth";
import {navigatePath} from "@/app/route";
import {
  Button,
  CaptchaFrame,
  Checkbox,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormSection,
  Input,
  OtpInput,
  PasswordInput,
  Stack,
} from "@/ui";
import {StandaloneAuthShell} from "./auth-shell";
import {
  buildCaptchaPayload,
  formatStandaloneAuthError,
  getStandaloneAuthSwitches,
  reduceTwoFactorState,
  sanitizeInternalRedirect,
} from "./logic";
import {
  isWebAuthnSupported,
  prepareWebAuthnGetOptions,
  serializeWebAuthnAssertion,
} from "./webauthn";

export function StandaloneLoginPage({
  config,
  redirectParam,
  onAuthenticated,
}: {
  config: StandaloneConfig;
  redirectParam?: string | null;
  onAuthenticated: (session: StandaloneSessionInfo) => void;
}) {
  const siteName = config.site_name || "Sub2API";
  const switches = getStandaloneAuthSwitches(config);
  const safeRedirect = sanitizeInternalRedirect(redirectParam);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [remember, setRemember] = useState(true);
  const [showPwd, setShowPwd] = useState(false);
  const [totpCode, setTotpCode] = useState("");
  const [proof, setProof] = useState({token: "", randstr: ""});
  const [captchaRevision, setCaptchaRevision] = useState(0);
  const [twoFactor, dispatchTwoFactor] = useReducer(reduceTwoFactorState, {step: "idle"});
  const action = useAction();

  useEffect(() => {
    document.title = `登录 · ${siteName}`;
  }, [siteName]);

  const handleProof = useCallback((token: string, randstr: string) => {
    setProof({token, randstr});
  }, []);

  const resetCaptcha = useCallback(() => {
    setProof({token: "", randstr: ""});
    setCaptchaRevision(v => v + 1);
  }, []);

  function authHref(base: string): string {
    return safeRedirect ? `${base}?redirect=${encodeURIComponent(safeRedirect)}` : base;
  }

  function handleOAuthStart(provider: StandaloneOAuthProvider) {
    const query = safeRedirect ? `?redirect=${encodeURIComponent(safeRedirect)}` : "";
    location.assign(`/api/session/oauth/${encodeURIComponent(provider)}/start${query}`);
  }

  function handlePasskeyLogin() {
    void action.run(async () => {
      if (!isWebAuthnSupported()) {
        throw new Error("当前浏览器不支持通行密钥（WebAuthn）。");
      }
      const begin = await api("/session/passkey/begin", standalonePasskeyBeginResponseSchema, "POST", {}, false);
      const options = prepareWebAuthnGetOptions(begin.options);
      let credential: Credential | null;
      try {
        credential = await navigator.credentials.get({publicKey: options});
      } catch {
        throw new Error("已取消或未能完成通行密钥验证。");
      }
      if (!(credential instanceof PublicKeyCredential)) {
        throw new Error("未获取到有效的通行密钥凭据。");
      }
      const session = await api(
        "/session/passkey/finish",
        standaloneSessionSchema,
        "POST",
        {
          challenge_id: begin.challenge_id,
          credential: serializeWebAuthnAssertion(credential),
        },
        false,
      );
      onAuthenticated(session);
    });
  }

  function submitCredentials(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void action.run(async () => {
      const captchaFields = buildCaptchaPayload(switches.supportedCaptcha, proof);
      if (switches.supportedCaptcha && Object.keys(captchaFields).length === 0) {
        throw new Error("请先完成人机验证。");
      }
      try {
        const res = await api(
          "/session/login",
          standaloneLoginResponseSchema,
          "POST",
          {
            email: email.trim(),
            password,
            remember,
            ...captchaFields,
          },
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
        onAuthenticated(res);
      } catch (err) {
        resetCaptcha();
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
  }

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
        onAuthenticated(session);
      } catch (err) {
        if (err instanceof ApiError && err.code === "challenge_expired") {
          dispatchTwoFactor({type: "error", message: formatStandaloneAuthError(err.code, err.message), expired: true});
          setTotpCode("");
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

  const isTwoFactor = twoFactor.step === "required";

  return (
    <StandaloneAuthShell
      config={config}
      title={isTwoFactor ? "二次验证" : `登录 ${siteName}`}
      subtitle={
        isTwoFactor
          ? (twoFactor.maskedEmail ? `请输入 ${twoFactor.maskedEmail} 关联验证器的 6 位动态码` : "请输入验证器应用中的 6 位动态码")
          : (config.site_subtitle || "使用站点账号登录")
      }
      footer={
        !isTwoFactor && (switches.showRegister || (!switches.backendMode)) ? (
          <footer className="auth-links">
            {switches.showRegister ? (
              <Button size="xs" variant="link" onClick={() => navigatePath(authHref("/register"))}>
                还没有账号？立即注册
              </Button>
            ) : <span />}
            {!switches.backendMode && (
              <Button size="xs" variant="link" onClick={() => navigatePath("/key-usage")}>
                密钥用量查询
              </Button>
            )}
          </footer>
        ) : undefined
      }
    >
      {isTwoFactor ? (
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
              dispatchTwoFactor({type: "reset"});
              setTotpCode("");
              action.clearError();
            }}
          >
            返回更换账号
          </Button>
        </Form>
      ) : (
        <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={submitCredentials}>
          <FormSection plain>
            <Field label="邮箱">
              <Input
                name="email"
                type="email"
                autoComplete="username"
                value={email}
                onChange={event => setEmail(event.target.value)}
                required
              />
            </Field>
            <Field label="密码">
              <PasswordInput
                name="password"
                visible={showPwd}
                onVisibleChange={setShowPwd}
                autoComplete="current-password"
                value={password}
                onChange={event => setPassword(event.target.value)}
                required
              />
            </Field>
            <div className="auth-inline-row">
              <Checkbox name="remember" label="保持登录" checked={remember} onChange={setRemember} inline>
                保持登录
              </Checkbox>
              {switches.showForgotPassword ? (
                <Button size="xs" variant="link" onClick={() => navigatePath(authHref("/forgot-password"))}>
                  忘记密码？
                </Button>
              ) : <span />}
            </div>
          </FormSection>

          {switches.supportedCaptcha && (
            <CaptchaFrame key={captchaRevision} config={switches.supportedCaptcha} onProof={handleProof} />
          )}
          {switches.unsupportedCaptchaProvider && (
            <Feedback tone="neutral">
              当前验证码类型（{switches.unsupportedCaptchaProvider}）暂未对接单站认证接口，请联系管理员。
            </Feedback>
          )}

          <ErrorLine value={action.error} />
          <Button type="submit" size="lg" busy={action.busy}>
            登录
          </Button>

          {(switches.showPasskey || switches.oauthProviders.length > 0) && (
            <Stack>
              <div className="auth-divider">其他登录方式</div>
              {switches.showPasskey && (
                <Button size="sm" variant="outline" disabled={action.busy} onClick={handlePasskeyLogin}>
                  <KeyRound aria-hidden />
                  使用通行密钥登录
                </Button>
              )}
              {switches.oauthProviders.length > 0 && (
                <div className="auth-oauth-grid">
                  {switches.oauthProviders.map(provider => (
                    <Button
                      key={provider.id}
                      size="sm"
                      variant="outline"
                      disabled={action.busy}
                      onClick={() => handleOAuthStart(provider.id)}
                    >
                      {provider.label}
                    </Button>
                  ))}
                </div>
              )}
            </Stack>
          )}
        </Form>
      )}
    </StandaloneAuthShell>
  );
}
