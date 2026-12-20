import {useCallback, useEffect, useState, type FormEvent} from "react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {
  standaloneRegisterResponseSchema,
  standaloneSendCodeResponseSchema,
  type StandaloneOAuthProvider,
} from "@/schemas/standalone-auth";
import {navigatePath} from "@/app/route";
import {
  Button,
  CaptchaFrame,
  Checkbox,
  CountdownButton,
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
import {AgreementOverlay, StandaloneAuthShell} from "./auth-shell";
import {
  buildCaptchaPayload,
  formatStandaloneAuthError,
  getStandaloneAuthSwitches,
  sanitizeInternalRedirect,
} from "./logic";

export type PendingRegistrationDraft = {
  email: string;
  password: string;
  invitationCode: string;
  promoCode: string;
  agreementRevision: string;
  cooldownSeconds: number;
};

export function StandaloneRegisterPage({
  config,
  redirectParam,
  onAuthenticated,
  onPendingVerify,
}: {
  config: StandaloneConfig;
  redirectParam?: string | null;
  onAuthenticated: (session: StandaloneSessionInfo) => void;
  onPendingVerify: (draft: PendingRegistrationDraft) => void;
}) {
  const siteName = config.site_name || "Sub2API";
  const switches = getStandaloneAuthSwitches(config);
  const safeRedirect = sanitizeInternalRedirect(redirectParam);
  const params = new URLSearchParams(location.search);

  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirmPwd, setConfirmPwd] = useState("");
  const [verifyCode, setVerifyCode] = useState("");
  const [invitationCode, setInvitationCode] = useState(params.get("invite") ?? "");
  const [promoCode, setPromoCode] = useState(params.get("promo") ?? "");
  const [showPwd, setShowPwd] = useState(false);
  const [agreed, setAgreed] = useState(!switches.showAgreement);
  const [agreementOpen, setAgreementOpen] = useState(false);
  const [proof, setProof] = useState({token: "", randstr: ""});
  const [captchaRevision, setCaptchaRevision] = useState(0);
  const [countdown, setCountdown] = useState(0);
  const [doneRequiresLogin, setDoneRequiresLogin] = useState(false);
  const sendAction = useAction();
  const submitAction = useAction();

  useEffect(() => {
    document.title = `注册 · ${siteName}`;
  }, [siteName]);

  useEffect(() => {
    if (countdown <= 0) return;
    const timer = window.setInterval(() => setCountdown(v => Math.max(0, v - 1)), 1000);
    return () => window.clearInterval(timer);
  }, [countdown > 0]);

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

  async function handleSendCode(): Promise<number | false> {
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
    await sendAction.run(async () => {
      try {
        const res = await api(
          "/session/register/send-code",
          standaloneSendCodeResponseSchema,
          "POST",
          {
            email: trimmedEmail,
            ...captchaFields,
          },
          false,
        );
        const seconds = res.cooldown_seconds > 0 ? res.cooldown_seconds : 60;
        setCountdown(seconds);
        nextCooldown = seconds;
      } catch (err) {
        resetCaptcha();
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
    return nextCooldown;
  }

  function submitRegister(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void submitAction.run(async () => {
      if (password !== confirmPwd) {
        throw new Error("两次输入的密码不一致。");
      }
      if (switches.showAgreement && !agreed) {
        throw new Error("请先阅读并同意站点服务协议。");
      }
      const captchaFields = buildCaptchaPayload(switches.supportedCaptcha, proof);
      if (switches.supportedCaptcha && Object.keys(captchaFields).length === 0) {
        throw new Error("请先完成人机验证。");
      }

      if (switches.showEmailVerify && !verifyCode.trim()) {
        const res = await api(
          "/session/register/send-code",
          standaloneSendCodeResponseSchema,
          "POST",
          {
            email: email.trim(),
            ...captchaFields,
          },
          false,
        );
        onPendingVerify({
          email: email.trim(),
          password,
          invitationCode: invitationCode.trim(),
          promoCode: promoCode.trim(),
          agreementRevision: switches.showAgreement ? switches.agreementRevision : "",
          cooldownSeconds: res.cooldown_seconds > 0 ? res.cooldown_seconds : 60,
        });
        navigatePath(authHref("/email-verify"));
        return;
      }

      try {
        const body: Record<string, unknown> = {
          email: email.trim(),
          password,
          ...captchaFields,
        };
        if (switches.showEmailVerify && verifyCode.trim()) {
          body.verify_code = verifyCode.trim();
        }
        if (switches.showInviteCode && invitationCode.trim()) {
          body.invitation_code = invitationCode.trim();
        }
        if (switches.showPromoCode && promoCode.trim()) {
          body.promo_code = promoCode.trim();
        }
        if (switches.showAgreement && switches.agreementRevision) {
          body.agreement_revision = switches.agreementRevision;
        }
        const res = await api("/session/register", standaloneRegisterResponseSchema, "POST", body, false);
        if ("requires_login" in res) {
          setDoneRequiresLogin(true);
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

  if (!switches.showRegister) {
    return (
      <StandaloneAuthShell config={config} title="注册已关闭" subtitle={siteName}>
        <Stack>
          <Feedback tone="neutral">当前站点已关闭公开注册，请联系管理员获取账号。</Feedback>
          <Button size="lg" variant="outline" onClick={() => navigatePath(authHref("/login"))}>
            返回登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  if (doneRequiresLogin) {
    return (
      <StandaloneAuthShell config={config} title="注册成功" subtitle="请使用刚注册的账号登录">
        <Stack>
          <Feedback tone="success">账号已创建完成。</Feedback>
          <Button size="lg" onClick={() => navigatePath(authHref("/login"), true)}>
            前往登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <>
      <StandaloneAuthShell
        config={config}
        title="注册账号"
        subtitle={config.site_subtitle || `创建 ${siteName} 账号`}
        footer={
          <footer className="auth-links">
            <Button size="xs" variant="link" onClick={() => navigatePath(authHref("/login"))}>
              已有账号？返回登录
            </Button>
          </footer>
        }
      >
        <Form className="login-form" busy={submitAction.busy} errors={submitAction.fieldErrors} onSubmit={submitRegister}>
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
            <Field label="密码">
              <PasswordInput
                name="password"
                visible={showPwd}
                onVisibleChange={setShowPwd}
                autoComplete="new-password"
                value={password}
                onChange={event => setPassword(event.target.value)}
                required
              />
            </Field>
            <Field label="确认密码">
              <PasswordInput
                name="confirm_password"
                visible={showPwd}
                onVisibleChange={setShowPwd}
                autoComplete="new-password"
                value={confirmPwd}
                onChange={event => setConfirmPwd(event.target.value)}
                required
              />
            </Field>
            {switches.showEmailVerify && (
              <Field label="邮箱验证码" hint="也可直接点击下方按钮自动发送并前往验证页">
                <div className="auth-inline-row">
                  <OtpInput
                    name="verify_code"
                    value={verifyCode}
                    onChange={event => setVerifyCode(event.currentTarget.value)}
                  />
                  <CountdownButton
                    size="sm"
                    variant="outline"
                    countdown={countdown}
                    busy={sendAction.busy}
                    disabled={submitAction.busy}
                    onTrigger={handleSendCode}
                  />
                </div>
              </Field>
            )}
            {switches.showInviteCode && (
              <Field label="邀请码">
                <Input
                  name="invitation_code"
                  value={invitationCode}
                  onChange={event => setInvitationCode(event.target.value)}
                />
              </Field>
            )}
            {switches.showPromoCode && (
              <Field label="优惠码">
                <Input
                  name="promo_code"
                  value={promoCode}
                  onChange={event => setPromoCode(event.target.value)}
                />
              </Field>
            )}
          </FormSection>

          {switches.showAgreement && (
            <div className="auth-inline-row">
              <Checkbox name="agreement" label="同意站点服务协议" checked={agreed} onChange={setAgreed} inline>
                我已阅读并同意服务协议
              </Checkbox>
              <Button size="xs" variant="link" onClick={() => setAgreementOpen(true)}>
                查看协议
              </Button>
            </div>
          )}

          {switches.supportedCaptcha && (
            <CaptchaFrame key={captchaRevision} config={switches.supportedCaptcha} onProof={handleProof} />
          )}
          {switches.unsupportedCaptchaProvider && (
            <Feedback tone="neutral">
              当前验证码类型（{switches.unsupportedCaptchaProvider}）暂未对接单站认证接口，请联系管理员。
            </Feedback>
          )}

          <ErrorLine value={sendAction.error || submitAction.error} />
          <Button type="submit" size="lg" busy={submitAction.busy}>
            {switches.showEmailVerify && !verifyCode.trim() ? "发送验证码并继续" : "注册"}
          </Button>

          {switches.oauthProviders.length > 0 && (
            <Stack>
              <div className="auth-divider">或通过第三方注册</div>
              <div className="auth-oauth-grid">
                {switches.oauthProviders.map(provider => (
                  <Button
                    key={provider.id}
                    size="sm"
                    variant="outline"
                    disabled={submitAction.busy}
                    onClick={() => handleOAuthStart(provider.id)}
                  >
                    {provider.label}
                  </Button>
                ))}
              </div>
            </Stack>
          )}
        </Form>
      </StandaloneAuthShell>

      <AgreementOverlay
        open={agreementOpen}
        docs={config.agreement.docs}
        onClose={() => setAgreementOpen(false)}
        onAccept={() => {
          setAgreed(true);
          setAgreementOpen(false);
        }}
      />
    </>
  );
}
