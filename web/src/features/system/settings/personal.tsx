import {useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {empty, operatorProfileSchema, sessionDevicesSchema, type OperatorProfile, type SessionDevice} from "@/schemas";
import {themeNames, useTheme} from "@/app/appearance";
import {date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {roleDisplayName} from "@/features/fleet/shared";
import {
  Badge, Button, ConfirmDialog, ErrorLine, Field, Form, FormSection, InlineStack, Input, InsetGroup, InsetRow,
  Overlay, PasswordInput, RefreshButton, Resource, SaveBar, Segmented, toast,
} from "@/ui";
import {TotpRow} from "./totp";

const revokeOthersSchema = z.object({revoked: z.number()});

export const personalSections = [
  {id: "account", title: "账号", hint: "邮箱、角色和显示名称"},
  {id: "password", title: "密码与验证", hint: "登录密码与两步验证"},
  {id: "sessions", title: "登录设备", hint: "活跃会话与单端下线"},
  {id: "appearance", title: "外观", hint: "主题"},
] as const;

function useProfile(revision: number) {
  return useResource(() => api("/settings/profile", operatorProfileSchema), "settings-profile", true, revision);
}

export function PersonalSection({id}: {id: string}) {
  const [revision, revise] = useState(0);
  const profile = useProfile(revision);
  const refresh = () => revise(n => n + 1);
  if (id === "appearance") return <Appearance />;
  if (id === "sessions") return <ActiveSessions />;
  if (id === "password") return <><PasswordGroup /><InsetGroup title="两步验证"><TotpRow /></InsetGroup></>;
  return <Resource state={profile}>{value => <Account key={value.display_name} profile={value} onChanged={refresh} />}</Resource>;
}

function ActiveSessions() {
  const [revision, revise] = useState(0);
  const devices = useResource(() => api("/session/devices", sessionDevicesSchema), "session-devices", true, revision);
  const [confirmTarget, setConfirmTarget] = useState<{kind: "one"; item: SessionDevice} | {kind: "others"}>();
  const action = useAction();

  return (
    <>
      <InsetGroup
        title="活跃登录设备"
        actions={<RefreshButton size="sm" variant="ghost" busy={devices?.loading} label="刷新设备" onClick={() => revise(n => n + 1)} />}
        footer="会话默认 7 天滑动续期（勾选保持登录为 14 天），最长保持 30 天。服务重启或刷新不会退出登录。"
      >
        <Resource state={devices}>
          {value => {
            const othersCount = value.items.filter(item => !item.current).length;
            return (
              <>
                {value.items.length === 0 && <InsetRow label="暂无活跃登录设备" />}
                {value.items.map(item => (
                  <InsetRow
                    key={item.id}
                    label={
                      <InlineStack density="compact">
                        <span>{item.device_label || "Browser"}</span>
                        {item.current && <Badge tone="ok">当前设备</Badge>}
                        {item.remember && <Badge tone="info">14 天保持</Badge>}
                      </InlineStack>
                    }
                    hint={`${item.ip ? `IP ${item.ip} · ` : ""}最近活跃 ${date(item.last_seen_at)} · 到期 ${date(item.expires_at)}`}
                  >
                    {!item.current && (
                      <Button
                        size="sm"
                        variant="destructive"
                        disabled={action.busy}
                        onClick={() => { action.clearError(); setConfirmTarget({kind: "one", item}); }}
                      >
                        下线
                      </Button>
                    )}
                  </InsetRow>
                ))}
                {othersCount > 0 && (
                  <InsetRow label="批量管理" hint={`还有 ${othersCount} 台其他活跃设备`}>
                    <Button
                      size="sm"
                      variant="danger-outline"
                      disabled={action.busy}
                      onClick={() => { action.clearError(); setConfirmTarget({kind: "others"}); }}
                    >
                      下线其他全部设备
                    </Button>
                  </InsetRow>
                )}
              </>
            );
          }}
        </Resource>
      </InsetGroup>
      <ErrorLine value={action.error} />
      <ConfirmDialog
        open={Boolean(confirmTarget)}
        title={confirmTarget?.kind === "others" ? "下线其他全部设备" : `下线「${confirmTarget?.item.device_label ?? "该设备"}」`}
        description={
          confirmTarget?.kind === "others"
            ? "当前设备将保持登录，其他所有已登录设备会立即失效并需要重新验证。"
            : "该设备的登录会话将立即失效，需要重新登录才能继续访问。"
        }
        confirm="确认下线"
        critical={confirmTarget?.kind === "others"}
        busy={action.busy}
        error={action.error}
        onClose={() => setConfirmTarget(undefined)}
        onConfirm={() => {
          if (!confirmTarget) return;
          void action.run(async () => {
            if (confirmTarget.kind === "others") {
              const res = await api("/session/devices", revokeOthersSchema, "DELETE");
              toast(`已下线 ${res.revoked} 台其他设备`);
            } else {
              await api(`/session/devices/${confirmTarget.item.id}`, empty, "DELETE");
              toast("该设备已下线");
            }
            setConfirmTarget(undefined);
            revise(n => n + 1);
          });
        }}
      />
    </>
  );
}

function Account({profile, onChanged}: {profile: OperatorProfile; onChanged: () => void}) {
  const [name, setName] = useState(profile.display_name);
  const save = useAction();
  const dirty = name.trim() !== profile.display_name;
  return <>
    <InsetGroup>
      <InsetRow label="邮箱">{profile.email}</InsetRow>
      <InsetRow label="角色">{roleDisplayName(profile.role_code)}</InsetRow>
      {profile.last_login_at && <InsetRow label="最近登录">{date(profile.last_login_at)}</InsetRow>}
    </InsetGroup>
    <Form busy={save.busy} errors={save.fieldErrors} onSubmit={() => void save.run(async () => {
      await api("/settings/profile", operatorProfileSchema, "PUT", {display_name: name.trim()});
      window.dispatchEvent(new Event("panel-session-updated"));
      toast("个人资料已保存");
      onChanged();
    })}>
      <Field label="显示名称" name="display_name">
        <Input aria-label="显示名称" maxLength={100} value={name} onChange={event => setName(event.target.value)} />
      </Field>
      <SaveBar dirty={dirty} busy={save.busy} error={save.error} onReset={() => { setName(profile.display_name); save.clearError(); }} />
    </Form>
  </>;
}

function PasswordGroup() {
  const formID = useId();
  const [open, setOpen] = useState(false);
  const save = useAction();
  return <>
    <InsetGroup title="密码"><InsetRow label="登录密码" hint="修改后所有设备都要重新登录" onClick={() => { save.clearError(); setOpen(true); }} /></InsetGroup>
    <Overlay open={open} title="修改密码" onClose={() => setOpen(false)} busy={save.busy} footer={
      <><Button variant="ghost" onClick={() => setOpen(false)}>取消</Button><Button type="submit" form={formID} busy={save.busy}>修改密码</Button></>
    }>
      <Form id={formID} busy={save.busy} errors={save.fieldErrors} onSubmit={event => {
        const data = new FormData(event.currentTarget);
        void save.run(async () => {
          if (data.get("new_password") !== data.get("repeat")) throw new Error("两次输入的新密码不一致");
          await api("/settings/password", empty, "PUT", {old_password: data.get("old_password"), new_password: data.get("new_password")});
          location.reload();
        });
      }}>
        <Field label="当前密码"><PasswordInput name="old_password" autoComplete="current-password" required /></Field>
        <Field label="新密码"><PasswordInput name="new_password" autoComplete="new-password" minLength={12} maxLength={256} required /></Field>
        <Field label="再输入一次新密码"><PasswordInput name="repeat" autoComplete="new-password" minLength={12} maxLength={256} required /></Field>
        <ErrorLine value={save.error} />
      </Form>
    </Overlay>
  </>;
}

function Appearance() {
  const [theme, setTheme] = useTheme();
  return <FormSection>
    <Field label="主题">
      <Segmented label="主题" value={theme} onChange={setTheme}
        options={[["light", themeNames.light], ["dark", themeNames.dark], ["system", themeNames.system]] as const} />
    </Field>
    <InsetRow label="当前"><Badge variant="tag">{themeNames[theme]}</Badge></InsetRow>
  </FormSection>;
}
