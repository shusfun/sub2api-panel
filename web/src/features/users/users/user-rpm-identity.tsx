import {useId, useState} from "react";
import {api} from "@/lib/http";
import {boundAuthIdentitySchema, userRpmStatusSchema} from "@/schemas";
import {useAction, useResource} from "@/lib/requests";
import {
  Badge,
  Button,
  DataTable,
  EmptyState,
  ErrorLine,
  Field,
  Form,
  FormActions,
  FormGrid,
  FormSection,
  InsetGroup,
  InsetRow,
  Input,
  RefreshButton,
  Resource,
  Select,
  Stack,
  StepUpDialog,
  toast,
  useSiteKey,
  withSiteKey,
} from "@/ui";

export function UserRpmAndIdentityPanel({userID, revision}: {userID: number; revision: number}) {
  const siteKey = useSiteKey();
  const [rpmRev, setRpmRev] = useState(0);
  const rpmPath = withSiteKey(`/admin/users/${userID}/rpm-status`, siteKey);
  const rpmState = useResource(() => api(rpmPath, userRpmStatusSchema), rpmPath, true, revision + rpmRev);

  const formID = useId();
  const [providerType, setProviderType] = useState("oidc");
  const [providerKey, setProviderKey] = useState("");
  const [providerSubject, setProviderSubject] = useState("");
  const [issuer, setIssuer] = useState("");
  const [pendingBind, setPendingBind] = useState<{
    provider_type: string;
    provider_key: string;
    provider_subject: string;
    issuer?: string;
  }>();
  const bindOp = useAction();

  return (
    <Stack>
      <InsetGroup
        title="实时 RPM 状态"
        actions={<RefreshButton size="xs" variant="ghost" label="刷新 RPM" onClick={() => setRpmRev(v => v + 1)} />}
      >
        <Resource state={rpmState}>
          {status => (
            <Stack>
              <InsetRow
                label="用户级 RPM 使用"
                hint={`已用 ${status.user_rpm_used} / 上限 ${status.user_rpm_limit > 0 ? status.user_rpm_limit : "不限"}`}
              >
                <Badge variant="soft" tone={status.user_rpm_limit > 0 && status.user_rpm_used >= status.user_rpm_limit ? "bad" : "ok"}>
                  {status.user_rpm_used}
                </Badge>
              </InsetRow>
              <DataTable
                label="分组 RPM 明细"
                rows={status.per_group}
                rowID={r => r.group_id}
                empty={<EmptyState title="暂无分组 RPM 数据" />}
                columns={[
                  {id: "group", title: "分组", width: "primary", render: r => r.group_name || `#${r.group_id}`},
                  {id: "used", title: "已用", width: "number", align: "number", render: r => r.used},
                  {id: "limit", title: "上限", width: "number", align: "number", render: r => (r.limit > 0 ? r.limit : "不限")},
                  {id: "source", title: "来源", width: "short", render: r => r.source || "默认"},
                ]}
              />
            </Stack>
          )}
        </Resource>
      </InsetGroup>

      <FormSection title="绑定认证身份">
        <Form
          id={formID}
          busy={bindOp.busy}
          onSubmit={() => {
            const key = providerKey.trim();
            const sub = providerSubject.trim();
            if (!key || !sub) {
              toast("请填写提供方标识与用户主体标识", "error");
              return;
            }
            bindOp.clearError();
            setPendingBind({
              provider_type: providerType,
              provider_key: key,
              provider_subject: sub,
              ...(issuer.trim() ? {issuer: issuer.trim()} : {}),
            });
          }}
        >
          <FormGrid cols={2}>
            <Field label="身份提供方类型">
              <Select value={providerType} onChange={e => setProviderType(e.target.value)}>
                <option value="oidc">OIDC</option>
                <option value="email">Email</option>
                <option value="linuxdo">LinuxDo</option>
                <option value="wechat">微信</option>
                <option value="dingtalk">钉钉</option>
              </Select>
            </Field>
            <Field label="提供方标识 (provider_key)">
              <Input value={providerKey} onChange={e => setProviderKey(e.target.value)} maxLength={128} required />
            </Field>
            <Field label="用户主体标识 (provider_subject)">
              <Input value={providerSubject} onChange={e => setProviderSubject(e.target.value)} maxLength={255} required />
            </Field>
            <Field label="签发方 Issuer（可选）">
              <Input value={issuer} onChange={e => setIssuer(e.target.value)} maxLength={255} />
            </Field>
          </FormGrid>
          <ErrorLine value={bindOp.error} />
          <FormActions>
            <Button type="submit" size="sm" busy={bindOp.busy}>绑定认证身份</Button>
          </FormActions>
        </Form>
      </FormSection>

      {pendingBind && (
        <StepUpDialog
          title="绑定认证身份"
          labels={[`用户 #${userID}`, `${pendingBind.provider_type} / ${pendingBind.provider_key}`]}
          actionLabel="绑定"
          busy={bindOp.busy}
          error={bindOp.error}
          fieldErrors={bindOp.fieldErrors}
          onClose={() => { bindOp.clearError(); setPendingBind(undefined); }}
          onConfirm={({totp}) => void bindOp.run(async () => {
            await api(
              withSiteKey(`/admin/users/${userID}/auth-identities`, siteKey),
              boundAuthIdentitySchema,
              "POST",
              {...pendingBind, ...(totp ? {totp} : {})},
            );
            setPendingBind(undefined);
            setProviderKey("");
            setProviderSubject("");
            setIssuer("");
            toast("已绑定认证身份");
          })}
        />
      )}
    </Stack>
  );
}
