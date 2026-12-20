import {useState, type FormEvent} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {empty, sessionSchema, type Config, type SessionInfo} from "@/schemas";
import {Brand} from "@/app/appearance";
import {
  Button, Checkbox, ErrorLine, Field, Form, FormSection, Input,
  OtpInput, PasswordInput, Select, ThemeControl,
} from "@/ui";

const loginSchema = z.object({pending: z.string().optional()});
type DevLoginAccount = NonNullable<Config["dev_accounts"]>[number];

export function Login({
  config,
  onLogin,
}: {
  config: Config;
  onLogin: (session: SessionInfo) => void;
}) {
  const siteName = config.site_name || "Sub2API 中控台";
  const [pending, setPending] = useState<{id: string; devOTP?: string}>();
  const [remember, setRemember] = useState(true);
  const [credentials, setCredentials] = useState({email: "", password: "", totp: ""});
  const [showPwd, setShowPwd] = useState(false);
  const [selectedAccount, setSelectedAccount] = useState<DevLoginAccount>();
  const action = useAction();

  function finishNavigate() {
    if (location.pathname === "/login") {
      window.history.replaceState(null, "", "/");
    }
  }

  function submitLogin(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void action.run(async () => {
      if (pending) {
        try {
          await api("/session/verify", empty, "POST", {
            pending: pending.id,
            otp: String(data.get("otp") ?? "").trim(),
            remember,
          }, false);
        } catch (error) {
          setPending(undefined);
          throw error;
        }
      } else {
        const otp = credentials.totp.trim();
        const result = await api("/session/login", loginSchema, "POST", {
          email: credentials.email.trim(),
          password: credentials.password,
          ...(otp ? {totp: otp} : {}),
          remember,
        }, false);
        if (result.pending) {
          setPending({id: result.pending, devOTP: selectedAccount?.otp});
          return;
        }
      }
      finishNavigate();
      onLogin(await api("/session", sessionSchema));
    });
  }

  return (
    <div className="auth-shell">
      <header className="auth-topbar">
        <span />
        <ThemeControl />
      </header>

      <main className="auth-stage">
        <section className="auth-card">
          <div className="auth-form-head">
            <div className="auth-brand-link">
              <Brand name={siteName} logo={config.site_logo || undefined} />
            </div>
            <div className="auth-form-titles">
              <h1>{pending ? "验证器动态码" : "登录中控台"}</h1>
              <p>{pending ? "输入验证器应用中的 6 位动态验证码" : "使用中控台操作者账号与动态码登录"}</p>
            </div>
          </div>

          <div className="auth-form-body">
            {pending ? (
              <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={submitLogin}>
                <Field key="otp" label="6 位动态验证码">
                  <OtpInput autoFocus name="otp" placeholder="" defaultValue={pending.devOTP} required />
                </Field>
                <ErrorLine value={action.error} />
                <Button type="submit" size="lg" busy={action.busy}>验证并登录</Button>
                <Button variant="link" disabled={action.busy} onClick={() => setPending(undefined)}>返回更换账号</Button>
              </Form>
            ) : (
              <Form className="login-form" busy={action.busy} errors={action.fieldErrors} onSubmit={submitLogin}>
                <FormSection plain>
                  <Field label="邮箱">
                    <Input
                      name="email"
                      type="email"
                      autoComplete="username"
                      value={credentials.email}
                      onChange={event => {
                        setCredentials(value => ({...value, email: event.target.value}));
                        if (selectedAccount && selectedAccount.email !== event.target.value) setSelectedAccount(undefined);
                      }}
                      required
                    />
                  </Field>
                  <Field label="密码">
                    <PasswordInput
                      name="password"
                      visible={showPwd}
                      onVisibleChange={setShowPwd}
                      autoComplete="current-password"
                      value={credentials.password}
                      onChange={event => {
                        setCredentials(value => ({...value, password: event.target.value}));
                        if (selectedAccount && selectedAccount.password !== event.target.value) setSelectedAccount(undefined);
                      }}
                      required
                    />
                  </Field>
                  <Field label="验证器动态码（可选两步）">
                    <OtpInput
                      name="totp"
                      placeholder=""
                      value={credentials.totp}
                      onChange={event => setCredentials(value => ({...value, totp: event.target.value}))}
                    />
                  </Field>
                  <div className="auth-inline-row">
                    <Checkbox name="remember" label="保持登录（14 天）" checked={remember} onChange={setRemember} inline>
                      保持登录（14 天）
                    </Checkbox>
                  </div>
                </FormSection>

                {config.dev_accounts && config.dev_accounts.length > 0 && (
                  <Select
                    aria-label="开发快捷账号"
                    value={selectedAccount?.email ?? ""}
                    onChange={event => {
                      const account = config.dev_accounts?.find(item => item.email === event.target.value);
                      setSelectedAccount(account);
                      if (account) {
                        setCredentials({
                          email: account.email,
                          password: account.password,
                          totp: account.otp ?? "",
                        });
                      }
                    }}
                  >
                    <option value="">选择快捷账号（仅填充）</option>
                    {config.dev_accounts.map(account => (
                      <option key={account.email} value={account.email}>{account.label}</option>
                    ))}
                  </Select>
                )}

                <ErrorLine value={action.error} />
                <Button type="submit" size="lg" busy={action.busy}>登录</Button>
              </Form>
            )}
          </div>
        </section>
      </main>
    </div>
  );
}
