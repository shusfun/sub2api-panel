import {useState, type FormEvent} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {centerSessionSchema, empty, type CenterSessionInfo} from "@/schemas";
import {
  Button, Checkbox, ErrorLine, Field, Form, FormSection, Input,
  InsetGroup, InsetRow, OtpInput, PasswordInput, StageCard,
} from "@/ui";

const setupInitSchema = z.object({
  pending: z.string(),
  totp_secret: z.string(),
  otpauth_uri: z.string(),
});

export function OperatorSetup({onComplete}: {onComplete: (session: CenterSessionInfo) => void}) {
  const [initToken, setInitToken] = useState("");
  const [email, setEmail] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [showPwd, setShowPwd] = useState(false);
  const [remember, setRemember] = useState(true);
  const [pending, setPending] = useState<{id: string; secret: string; uri: string}>();
  const [totp, setTotp] = useState("");
  const action = useAction();

  function submitInit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void action.run(async () => {
      const res = await api("/setup/init", setupInitSchema, "POST", {
        init_token: initToken.trim(),
        email: email.trim(),
        display_name: displayName.trim() || undefined,
        password,
      }, false);
      setPending({id: res.pending, secret: res.totp_secret, uri: res.otpauth_uri});
    });
  }

  function submitConfirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!pending) return;
    void action.run(async () => {
      await api("/setup/confirm", empty, "POST", {
        pending: pending.id,
        totp: totp.trim(),
        remember,
      }, false);
      onComplete(await api("/session", centerSessionSchema));
    });
  }

  if (pending) {
    return (
      <StageCard title="绑定站长验证器" subtitle="扫描或手动录入密钥后输入 6 位动态码完成初始化">
        <InsetGroup title="TOTP 密钥">
          <InsetRow label="密钥">{pending.secret}</InsetRow>
          <InsetRow label="OTPAuth URI">{pending.uri}</InsetRow>
        </InsetGroup>
        <Form busy={action.busy} errors={action.fieldErrors} onSubmit={submitConfirm}>
          <Field label="6 位动态验证码">
            <OtpInput autoFocus name="totp" placeholder="" value={totp} onChange={e => setTotp(e.target.value)} required />
          </Field>
          <Checkbox name="remember" label="保持登录（14 天）" checked={remember} onChange={setRemember} inline>
            保持登录（14 天）
          </Checkbox>
          <ErrorLine value={action.error} />
          <Button size="lg" type="submit" busy={action.busy}>验证并创建站长账号</Button>
        </Form>
      </StageCard>
    );
  }

  return (
    <StageCard title="初始化中控台" subtitle="输入安装时打印的一次性初始化凭证创建首个站长账号">
      <Form busy={action.busy} errors={action.fieldErrors} onSubmit={submitInit}>
        <FormSection plain>
          <Field label="一次性初始化凭证">
            <Input name="init_token" value={initToken} onChange={e => setInitToken(e.target.value)} required />
          </Field>
          <Field label="站长邮箱">
            <Input name="email" type="email" autoComplete="username" value={email} onChange={e => setEmail(e.target.value)} required />
          </Field>
          <Field label="显示名称">
            <Input name="display_name" value={displayName} onChange={e => setDisplayName(e.target.value)} />
          </Field>
          <Field label="登录密码（至少 12 位）">
            <PasswordInput
              name="password"
              visible={showPwd}
              onVisibleChange={setShowPwd}
              autoComplete="new-password"
              value={password}
              onChange={e => setPassword(e.target.value)}
              required
            />
          </Field>
        </FormSection>
        <ErrorLine value={action.error} />
        <Button size="lg" type="submit" busy={action.busy}>下一步：绑定验证器</Button>
      </Form>
    </StageCard>
  );
}
