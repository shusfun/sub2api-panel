import {useCallback, useEffect, useState, type FormEvent} from "react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import {
  standaloneRegisterResponseSchema,
  standaloneSendCodeResponseSchema,
} from "@/schemas/standalone-auth";
import {navigatePath} from "@/app/route";
import {
  Button,
  CaptchaFrame,
  CountdownButton,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormSection,
  OtpInput,
  Stack,
} from "@/ui";
import {StandaloneAuthShell} from "./auth-shell";
import {
  buildCaptchaPayload,
  formatStandaloneAuthError,
  getStandaloneAuthSwitches,
  sanitizeInternalRedirect,
} from "./logic";
import type {PendingRegistrationDraft} from "./register-page";

export function StandaloneEmailVerifyPage({
  config,
  redirectParam,
  draft,
  onClearDraft,
  onAuthenticated,
}: {
  config: StandaloneConfig;
  redirectParam?: string | null;
  draft?: PendingRegistrationDraft;
  onClearDraft: () => void;
  onAuthenticated: (session: StandaloneSessionInfo) => void;
}) {
  const siteName = config.site_name || "Sub2API";
  const switches = getStandaloneAuthSwitches(config);
  const safeRedirect = sanitizeInternalRedirect(redirectParam);
  const [verifyCode, setVerifyCode] = useState("");
  const [countdown, setCountdown] = useState(draft?.cooldownSeconds ?? 0);
  const [proof, setProof] = useState({token: "", randstr: ""});
  const [captchaRevision, setCaptchaRevision] = useState(0);
  const [doneRequiresLogin, setDoneRequiresLogin] = useState(false);
  const [resentNotice, setResentNotice] = useState("");
  const sendAction = useAction();
  const submitAction = useAction();

  useEffect(() => {
    document.title = `邮箱验证 · ${siteName}`;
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

  async function handleResend(): Promise<number | false> {
    if (!draft) return false;
    setResentNotice("");
    const captchaFields = buildCaptchaPayload(switches.supportedCaptcha, proof);
    if (switches.supportedCaptcha && Object.keys(captchaFields).length === 0) {
      await sendAction.run(async () => {
        throw new Error("请先完成人机验证后再重新发送。");
      });
      return false;
    }
    let nextSeconds: number | false = false;
    await sendAction.run(async () => {
      try {
        const res = await api(
          "/session/register/send-code",
          standaloneSendCodeResponseSchema,
          "POST",
          {
            email: draft.email,
            ...captchaFields,
          },
          false,
        );
        const seconds = res.cooldown_seconds > 0 ? res.cooldown_seconds : 60;
        setCountdown(seconds);
        setResentNotice("验证码已重新发送，请注意查收邮箱。");
        resetCaptcha();
        nextSeconds = seconds;
      } catch (err) {
        resetCaptcha();
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
    return nextSeconds;
  }

  function submitVerify(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!draft) return;
    void submitAction.run(async () => {
      const captchaFields = buildCaptchaPayload(switches.supportedCaptcha, proof);
      const body: Record<string, unknown> = {
        email: draft.email,
        password: draft.password,
        verify_code: verifyCode.trim(),
        ...captchaFields,
      };
      if (switches.showInviteCode && draft.invitationCode) {
        body.invitation_code = draft.invitationCode;
      }
      if (switches.showPromoCode && draft.promoCode) {
        body.promo_code = draft.promoCode;
      }
      if (switches.showAgreement && draft.agreementRevision) {
        body.agreement_revision = draft.agreementRevision;
      }
      try {
        const res = await api("/session/register", standaloneRegisterResponseSchema, "POST", body, false);
        onClearDraft();
        if ("requires_login" in res) {
          setDoneRequiresLogin(true);
          return;
        }
        onAuthenticated(res);
      } catch (err) {
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
  }

  if (doneRequiresLogin) {
    return (
      <StandaloneAuthShell config={config} title="验证成功" subtitle="账号已创建完成">
        <Stack>
          <Feedback tone="success">邮箱验证已完成，请使用注册邮箱登录。</Feedback>
          <Button size="lg" onClick={() => navigatePath(authHref("/login"), true)}>
            前往登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  if (!draft) {
    return (
      <StandaloneAuthShell
        config={config}
        title="邮箱验证"
        subtitle="请先填写注册信息"
      >
        <Stack>
          <Feedback tone="neutral">未检测到待验证的注册会话（为保护密码安全，刷新页面后不会在浏览器本地保存注册信息）。</Feedback>
          <Button size="lg" onClick={() => navigatePath(authHref("/register"), true)}>
            返回注册
          </Button>
          <Button variant="link" onClick={() => navigatePath(authHref("/login"), true)}>
            返回登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell
      config={config}
      title="验证邮箱"
      subtitle={`请输入发送至 ${draft.email} 的 6 位验证码`}
      footer={
        <footer className="auth-links">
          <Button
            size="xs"
            variant="link"
            onClick={() => {
              onClearDraft();
              navigatePath(authHref("/register"), true);
            }}
          >
            返回修改注册信息
          </Button>
        </footer>
      }
    >
      <Form className="login-form" busy={submitAction.busy} errors={submitAction.fieldErrors} onSubmit={submitVerify}>
        <FormSection plain>
          <Field label="6 位邮箱验证码">
            <OtpInput
              autoFocus
              name="verify_code"
              value={verifyCode}
              onChange={event => setVerifyCode(event.currentTarget.value)}
              required
            />
          </Field>
        </FormSection>

        {switches.supportedCaptcha && (
          <CaptchaFrame key={captchaRevision} config={switches.supportedCaptcha} onProof={handleProof} />
        )}

        {resentNotice && <Feedback tone="success">{resentNotice}</Feedback>}
        <ErrorLine value={sendAction.error || submitAction.error} />

        <Button type="submit" size="lg" busy={submitAction.busy}>
          完成注册
        </Button>
        <CountdownButton
          size="sm"
          variant="outline"
          idleLabel="重新发送验证码"
          resendLabel="重新发送验证码"
          countdown={countdown}
          busy={sendAction.busy}
          disabled={submitAction.busy}
          onTrigger={handleResend}
        />
      </Form>
    </StandaloneAuthShell>
  );
}
