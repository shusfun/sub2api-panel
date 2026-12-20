import {useCallback, useEffect, useState, type FormEvent} from "react";
import {ApiError, api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import type {StandaloneConfig} from "@/schemas";
import {standaloneOkResponseSchema} from "@/schemas/standalone-auth";
import {navigatePath} from "@/app/route";
import {
  Button,
  CaptchaFrame,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormSection,
  Input,
  PasswordInput,
  Stack,
} from "@/ui";
import {StandaloneAuthShell} from "./auth-shell";
import {
  buildCaptchaPayload,
  formatStandaloneAuthError,
  getStandaloneAuthSwitches,
  sanitizeInternalRedirect,
} from "./logic";

export function StandaloneForgotPasswordPage({
  config,
  redirectParam,
}: {
  config: StandaloneConfig;
  redirectParam?: string | null;
}) {
  const siteName = config.site_name || "Sub2API";
  const switches = getStandaloneAuthSwitches(config);
  const safeRedirect = sanitizeInternalRedirect(redirectParam);
  const [email, setEmail] = useState("");
  const [proof, setProof] = useState({token: "", randstr: ""});
  const [captchaRevision, setCaptchaRevision] = useState(0);
  const [sent, setSent] = useState(false);
  const action = useAction();

  useEffect(() => {
    document.title = `找回密码 · ${siteName}`;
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

  function submitForgot(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void action.run(async () => {
      const captchaFields = buildCaptchaPayload(switches.supportedCaptcha, proof);
      if (switches.supportedCaptcha && Object.keys(captchaFields).length === 0) {
        throw new Error("请先完成人机验证。");
      }
      try {
        await api(
          "/session/password/forgot",
          standaloneOkResponseSchema,
          "POST",
          {
            email: email.trim(),
            ...captchaFields,
          },
          false,
        );
        setSent(true);
      } catch (err) {
        resetCaptcha();
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
  }

  if (!switches.showForgotPassword) {
    return (
      <StandaloneAuthShell config={config} title="找回密码已关闭" subtitle={siteName}>
        <Stack>
          <Feedback tone="neutral">当前站点已关闭自助找回密码，请联系管理员重置。</Feedback>
          <Button size="lg" variant="outline" onClick={() => navigatePath(authHref("/login"))}>
            返回登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  if (sent) {
    return (
      <StandaloneAuthShell config={config} title="请求已提交" subtitle="请留意邮箱收件箱">
        <Stack>
          <Feedback tone="success">若该邮箱已注册，我们已发送密码重置链接，请在有效期内按邮件指引操作。</Feedback>
          <Button size="lg" variant="outline" onClick={() => navigatePath(authHref("/login"), true)}>
            返回登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell
      config={config}
      title="找回密码"
      subtitle="输入注册邮箱以接收重置链接"
      footer={
        <footer className="auth-links">
          <Button size="xs" variant="link" onClick={() => navigatePath(authHref("/login"))}>
            返回登录
          </Button>
        </footer>
      }
    >
      <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={submitForgot}>
        <FormSection plain>
          <Field label="注册邮箱">
            <Input
              name="email"
              type="email"
              autoComplete="username"
              value={email}
              onChange={event => setEmail(event.target.value)}
              required
            />
          </Field>
        </FormSection>

        {switches.supportedCaptcha && (
          <CaptchaFrame key={captchaRevision} config={switches.supportedCaptcha} onProof={handleProof} />
        )}
        <ErrorLine value={action.error} />
        <Button type="submit" size="lg" busy={action.busy}>
          发送重置邮件
        </Button>
      </Form>
    </StandaloneAuthShell>
  );
}

export function StandaloneResetPasswordPage({
  config,
  redirectParam,
}: {
  config: StandaloneConfig;
  redirectParam?: string | null;
}) {
  const siteName = config.site_name || "Sub2API";
  const safeRedirect = sanitizeInternalRedirect(redirectParam);
  const [email, setEmail] = useState(() => new URLSearchParams(location.search).get("email") ?? "");
  const [token] = useState(() => new URLSearchParams(location.search).get("token") ?? "");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPwd, setConfirmPwd] = useState("");
  const [showPwd, setShowPwd] = useState(false);
  const [done, setDone] = useState(false);
  const action = useAction();

  useEffect(() => {
    document.title = `重置密码 · ${siteName}`;
    // Remove reset token from the address bar immediately to limit referrer/history exposure.
    const url = new URL(location.href);
    if (url.searchParams.has("token")) {
      url.searchParams.delete("token");
      window.history.replaceState(null, "", url.pathname + url.search);
    }
  }, [siteName]);

  function authHref(base: string): string {
    return safeRedirect ? `${base}?redirect=${encodeURIComponent(safeRedirect)}` : base;
  }

  function submitReset(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void action.run(async () => {
      if (!token) {
        throw new Error("缺少有效的重置凭证，请重新通过邮件链接打开。");
      }
      if (newPassword !== confirmPwd) {
        throw new Error("两次输入的密码不一致。");
      }
      try {
        await api(
          "/session/password/reset",
          standaloneOkResponseSchema,
          "POST",
          {
            email: email.trim(),
            token,
            new_password: newPassword,
          },
          false,
        );
        setDone(true);
      } catch (err) {
        if (err instanceof ApiError) {
          throw new ApiError(err.status, err.code, err.requestId, formatStandaloneAuthError(err.code, err.message), err.fields);
        }
        throw err;
      }
    });
  }

  if (done) {
    return (
      <StandaloneAuthShell config={config} title="密码已重置" subtitle="请使用新密码登录">
        <Stack>
          <Feedback tone="success">密码更新成功。</Feedback>
          <Button size="lg" onClick={() => navigatePath(authHref("/login"), true)}>
            前往登录
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  if (!token) {
    return (
      <StandaloneAuthShell config={config} title="重置链接无效" subtitle="缺少重置凭证">
        <Stack>
          <Feedback tone="error">未检测到有效的密码重置凭证，请重新发起找回密码。</Feedback>
          <Button size="lg" variant="outline" onClick={() => navigatePath(authHref("/forgot-password"), true)}>
            重新找回密码
          </Button>
        </Stack>
      </StandaloneAuthShell>
    );
  }

  return (
    <StandaloneAuthShell
      config={config}
      title="重置密码"
      subtitle="设置一个新的登录密码"
      footer={
        <footer className="auth-links">
          <Button size="xs" variant="link" onClick={() => navigatePath(authHref("/login"))}>
            返回登录
          </Button>
        </footer>
      }
    >
      <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={submitReset}>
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
          <Field label="新密码">
            <PasswordInput
              name="new_password"
              visible={showPwd}
              onVisibleChange={setShowPwd}
              autoComplete="new-password"
              value={newPassword}
              onChange={event => setNewPassword(event.target.value)}
              required
            />
          </Field>
          <Field label="确认新密码">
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
        </FormSection>

        <ErrorLine value={action.error} />
        <Button type="submit" size="lg" busy={action.busy}>
          更新密码
        </Button>
      </Form>
    </StandaloneAuthShell>
  );
}
