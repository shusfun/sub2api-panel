import {useMemo, useRef, useState} from "react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {
  userMessageSchema,
  userProfileSchema,
  userSuccessSchema,
  userTOTPSetupSchema,
  userTOTPStatusSchema,
  type UserProfile,
  type UserTOTPSetup,
} from "@/schemas/user";
import {
  Button,
  CopyValue,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormActions,
  FormGrid,
  Input,
  OtpInput,
  Overlay,
  PasswordInput,
  QrCode,
  Resource,
  SaveBar,
  Stack,
  Status,
  Switch,
  createDirtyTracker,
  toast,
} from "@/ui";
import {
  buildUpdateProfilePayload,
  classifyTotpQrUrl,
  formatUserError,
  formatUserStatusLabel,
} from "./logic";

function ProfileDetailsForm({
  profile,
  onSaved,
}: {
  profile: UserProfile;
  onSaved: () => void;
}) {
  const tracker = useMemo(() => createDirtyTracker(), []);
  const usernameRef = useRef<HTMLInputElement>(null);
  const avatarRef = useRef<HTMLInputElement>(null);
  const thresholdRef = useRef<HTMLInputElement>(null);
  const [notifyEnabled, setNotifyEnabled] = useState(profile.balance_notify_enabled);
  const action = useAction();

  const origUsername = profile.username;
  const origAvatar = profile.avatar_url ?? "";
  const origThreshold = profile.balance_notify_threshold === null ? "" : String(profile.balance_notify_threshold);
  const origNotify = profile.balance_notify_enabled;

  const resetForm = () => {
    if (usernameRef.current) usernameRef.current.value = origUsername;
    if (avatarRef.current) avatarRef.current.value = origAvatar;
    if (thresholdRef.current) thresholdRef.current.value = origThreshold;
    setNotifyEnabled(origNotify);
    tracker.clear();
    action.clearError();
  };

  const submit = () => {
    void action.run(async () => {
      try {
        const payload = buildUpdateProfilePayload({
          username: usernameRef.current?.value ?? origUsername,
          avatarUrl: avatarRef.current?.value ?? origAvatar,
          balanceNotifyEnabled: notifyEnabled,
          balanceNotifyThreshold: thresholdRef.current?.value ?? origThreshold,
        });
        await api("/user/profile", userProfileSchema, "PUT", payload);
        tracker.clear();
        window.dispatchEvent(new Event("panel-session-updated"));
        onSaved();
        toast("资料已保存", "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <Form busy={action.busy} onSubmit={submit}>
      <FormGrid cols={2}>
        <Field label="邮箱">
          <Input value={profile.email} readOnly disabled />
        </Field>
        <Field label="账号状态">
          <Status value={profile.status} label={formatUserStatusLabel(profile.status)} />
        </Field>
        <Field label="用户名">
          <Input
            ref={usernameRef}
            defaultValue={origUsername}
            maxLength={64}
            onChange={e => tracker.set("username", e.currentTarget.value, origUsername)}
          />
        </Field>
        <Field label="头像地址（http/https）">
          <Input
            ref={avatarRef}
            defaultValue={origAvatar}
            placeholder="https://example.com/avatar.png"
            onChange={e => tracker.set("avatar_url", e.currentTarget.value, origAvatar)}
          />
        </Field>
      </FormGrid>

      <FormGrid cols={2}>
        <Field label="余额不足提醒">
          <Switch
            checked={notifyEnabled}
            label="启用余额不足提醒"
            onChange={next => {
              setNotifyEnabled(next);
              tracker.mark("balance_notify_enabled", next !== origNotify);
            }}
          />
        </Field>
        <Field label="提醒阈值（USD）">
          <Input
            ref={thresholdRef}
            defaultValue={origThreshold}
            inputMode="decimal"
            prefix="$"
            placeholder="留空不限制"
            onChange={e => tracker.set("balance_notify_threshold", e.currentTarget.value, origThreshold)}
          />
        </Field>
      </FormGrid>

      <ErrorLine value={action.error} />
      <SaveBar
        tracker={tracker}
        busy={action.busy}
        error={action.error}
        submitLabel="保存资料"
        resetLabel="撤销修改"
        onReset={resetForm}
      />
    </Form>
  );
}

function PasswordSection() {
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const action = useAction();

  const submit = () => {
    void action.run(async () => {
      if (newPassword.length < 6) {
        throw new Error("新密码至少需要 6 个字符。");
      }
      if (newPassword !== confirmPassword) {
        throw new Error("两次输入的新密码不一致。");
      }
      try {
        await api("/user/profile/password", userMessageSchema, "PUT", {
          old_password: oldPassword,
          new_password: newPassword,
        });
        setOldPassword("");
        setNewPassword("");
        setConfirmPassword("");
        toast("密码修改成功", "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <section className="fleet-card fleet-card-pad" aria-label="修改密码">
      <div className="fleet-sec-head">
        <h2>修改密码</h2>
      </div>
      <Form busy={action.busy} onSubmit={submit}>
        <FormGrid cols={3}>
          <Field label="当前密码">
            <PasswordInput
              value={oldPassword}
              onChange={e => setOldPassword(e.currentTarget.value)}
              autoComplete="current-password"
              required
            />
          </Field>
          <Field label="新密码（至少 6 位）">
            <PasswordInput
              value={newPassword}
              onChange={e => setNewPassword(e.currentTarget.value)}
              autoComplete="new-password"
              required
            />
          </Field>
          <Field label="确认新密码">
            <PasswordInput
              value={confirmPassword}
              onChange={e => setConfirmPassword(e.currentTarget.value)}
              autoComplete="new-password"
              required
            />
          </Field>
        </FormGrid>
        <ErrorLine value={action.error} />
        <FormActions>
          <Button type="submit" busy={action.busy} disabled={!oldPassword || !newPassword || !confirmPassword}>
            更新密码
          </Button>
        </FormActions>
      </Form>
    </section>
  );
}

function TotpSection() {
  const [revision, setRevision] = useState(0);
  const [setup, setSetup] = useState<UserTOTPSetup | null>(null);
  const [setupPassword, setSetupPassword] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [disableOpen, setDisableOpen] = useState(false);
  const [disablePassword, setDisablePassword] = useState("");
  const statusState = useResource(
    () => api("/user/totp/status", userTOTPStatusSchema),
    "standalone-user-totp-status",
    true,
    revision,
  );
  const action = useAction();

  const clearSetup = () => {
    setSetup(null);
    setTotpCode("");
    setSetupPassword("");
    action.clearError();
  };

  const beginSetup = () => {
    void action.run(async () => {
      try {
        const body = setupPassword ? {password: setupPassword} : undefined;
        const result = await api("/user/totp/setup", userTOTPSetupSchema, "POST", body);
        setSetup(result);
        setTotpCode("");
        setSetupPassword("");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  const confirmEnable = () => {
    if (!setup) return;
    void action.run(async () => {
      try {
        await api("/user/totp/enable", userSuccessSchema, "POST", {
          totp_code: totpCode.trim(),
          setup_token: setup.setup_token,
        });
        clearSetup();
        setRevision(v => v + 1);
        window.dispatchEvent(new Event("panel-session-updated"));
        toast("双因素验证已开启", "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  const confirmDisable = () => {
    void action.run(async () => {
      try {
        await api("/user/totp/disable", userSuccessSchema, "POST", {
          password: disablePassword,
        });
        setDisableOpen(false);
        setDisablePassword("");
        setRevision(v => v + 1);
        window.dispatchEvent(new Event("panel-session-updated"));
        toast("双因素验证已解绑", "success");
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  const qrDisplay = setup ? classifyTotpQrUrl(setup.qr_code_url) : null;

  return (
    <section className="fleet-card fleet-card-pad" aria-label="双因素验证">
      <div className="fleet-sec-head">
        <h2>双因素验证（TOTP）</h2>
      </div>
      <Resource state={statusState}>
        {status => {
          if (!status.feature_enabled) {
            return <Feedback tone="neutral">当前站点未开启 TOTP 双因素验证功能。</Feedback>;
          }
          if (status.enabled) {
            return (
              <Stack>
                <div className="fleet-status-line">
                  <Status value="enabled" label="已开启" />
                  {status.enabled_at && (
                    <span className="fleet-sec-hint">绑定时间：{date(status.enabled_at)}</span>
                  )}
                </div>
                <FormActions>
                  <Button
                    variant="danger-outline"
                    onClick={() => {
                      action.clearError();
                      setDisablePassword("");
                      setDisableOpen(true);
                    }}
                  >
                    解绑 TOTP
                  </Button>
                </FormActions>
              </Stack>
            );
          }
          return (
            <Stack>
              <Status value="inactive" label="未开启" />
              <Form busy={action.busy} onSubmit={beginSetup}>
                <Field label="当前密码（如站点要求验证身份时填写）">
                  <PasswordInput
                    value={setupPassword}
                    onChange={e => setSetupPassword(e.currentTarget.value)}
                    autoComplete="current-password"
                  />
                </Field>
                <ErrorLine value={action.error} />
                <FormActions>
                  <Button type="submit" busy={action.busy}>开始绑定 TOTP</Button>
                </FormActions>
              </Form>
            </Stack>
          );
        }}
      </Resource>

      <Overlay
        open={Boolean(setup)}
        onClose={clearSetup}
        title="绑定双因素验证（TOTP）"
        busy={action.busy}
        footer={
          <>
            <Button variant="ghost" onClick={clearSetup} disabled={action.busy}>取消</Button>
            <Button
              type="submit"
              form="totp-enable-form"
              busy={action.busy}
              disabled={totpCode.trim().length !== 6}
            >
              确认绑定
            </Button>
          </>
        }
      >
        {setup && (
          <Form id="totp-enable-form" busy={action.busy} onSubmit={confirmEnable}>
            <Feedback>使用验证器应用扫描二维码，或手动复制密钥后输入 6 位动态验证码。</Feedback>
            {qrDisplay?.kind === "image" ? (
              <div className="weir-qr-box">
                <img src={qrDisplay.src} alt="TOTP 绑定二维码" />
              </div>
            ) : qrDisplay?.kind === "otpauth" ? (
              <QrCode value={qrDisplay.value} alt="TOTP 绑定二维码" />
            ) : (
              <Feedback tone="error">未能解析服务端返回的二维码地址，请手动复制密钥。</Feedback>
            )}
            <CopyValue label="绑定密钥" value={setup.secret} />
            <Field label="6 位动态验证码">
              <OtpInput
                value={totpCode}
                onChange={e => setTotpCode(e.currentTarget.value)}
                required
              />
            </Field>
            <ErrorLine value={action.error} />
          </Form>
        )}
      </Overlay>

      <Overlay
        open={disableOpen}
        onClose={() => {
          setDisableOpen(false);
          setDisablePassword("");
          action.clearError();
        }}
        title="解绑双因素验证"
        busy={action.busy}
        footer={
          <>
            <Button
              variant="ghost"
              disabled={action.busy}
              onClick={() => {
                setDisableOpen(false);
                setDisablePassword("");
                action.clearError();
              }}
            >
              取消
            </Button>
            <Button
              type="submit"
              form="totp-disable-form"
              variant="danger-outline"
              busy={action.busy}
              disabled={!disablePassword}
            >
              确认解绑
            </Button>
          </>
        }
      >
        <Form id="totp-disable-form" busy={action.busy} onSubmit={confirmDisable}>
          <Field label="当前密码">
            <PasswordInput
              value={disablePassword}
              onChange={e => setDisablePassword(e.currentTarget.value)}
              autoComplete="current-password"
              required
            />
          </Field>
          <ErrorLine value={action.error} />
        </Form>
      </Overlay>
    </section>
  );
}

export function StandaloneUserProfilePage() {
  const [revision, setRevision] = useState(0);
  const profileState = useResource(
    () => api("/user/profile", userProfileSchema),
    "standalone-user-profile",
    true,
    revision,
  );

  return (
    <div className="fleet-page">
      <header className="fleet-page-head">
        <div className="fleet-page-titles">
          <h1>个人资料与安全</h1>
          <p className="fleet-page-summary">
            管理用户名、头像、余额提醒、登录密码与 TOTP 双因素验证。
          </p>
        </div>
      </header>

      <section className="fleet-card fleet-card-pad" aria-label="个人资料">
        <div className="fleet-sec-head">
          <h2>基本资料与余额提醒</h2>
        </div>
        <Resource state={profileState}>
          {profile => (
            <ProfileDetailsForm
              key={profile.updated_at}
              profile={profile}
              onSaved={() => setRevision(v => v + 1)}
            />
          )}
        </Resource>
      </section>

      <PasswordSection />
      <TotpSection />
    </div>
  );
}
