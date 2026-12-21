import {useEffect, useState} from "react";
import {api} from "@/lib/http";
import {fromMicros} from "@/lib/money";
import {dateTimeInputValue} from "@/lib/format";
import {useAction} from "@/lib/requests";
import {
  userKeyCreatedSchema,
  userKeySchema,
  type UserGroup,
  type UserKey,
  type UserKeyCreated,
} from "@/schemas/user";
import {
  Button,
  Checkbox,
  DatePicker,
  ErrorLine,
  Field,
  Form,
  FormGrid,
  FormSection,
  Input,
  Overlay,
  Select,
  TagInput,
  expiryDateTimePresets,
} from "@/ui";
import {
  buildCreateKeyPayload,
  buildUpdateKeyPayload,
  formatUserError,
} from "./logic";

function validateIpOrCidr(item: string): string | undefined {
  if (!/^[0-9a-fA-F.:/]+$/.test(item)) {
    return "请输入合法的 IP 或 CIDR 地址。";
  }
  return undefined;
}

export function CreateKeyDialog({
  open,
  groups,
  onClose,
  onCreated,
}: {
  open: boolean;
  groups: readonly UserGroup[];
  onClose: () => void;
  onCreated: (created: UserKeyCreated) => void;
}) {
  const [name, setName] = useState("");
  const [groupId, setGroupId] = useState("");
  const [customKey, setCustomKey] = useState("");
  const [quota, setQuota] = useState("");
  const [expiresInDays, setExpiresInDays] = useState("");
  const [ipWhitelist, setIpWhitelist] = useState<string[]>([]);
  const [ipBlacklist, setIpBlacklist] = useState<string[]>([]);
  const [rateLimit5h, setRateLimit5h] = useState("");
  const [rateLimit1d, setRateLimit1d] = useState("");
  const [rateLimit7d, setRateLimit7d] = useState("");
  const action = useAction();

  useEffect(() => {
    if (!open) {
      setName("");
      setGroupId("");
      setCustomKey("");
      setQuota("");
      setExpiresInDays("");
      setIpWhitelist([]);
      setIpBlacklist([]);
      setRateLimit5h("");
      setRateLimit1d("");
      setRateLimit7d("");
      action.clearError();
    }
  }, [open]);

  const submit = () => {
    void action.run(async () => {
      try {
        const payload = buildCreateKeyPayload({
          name,
          groupId,
          customKey,
          quota,
          expiresInDays,
          ipWhitelist,
          ipBlacklist,
          rateLimit5h,
          rateLimit1d,
          rateLimit7d,
        });
        const created = await api("/user/keys", userKeyCreatedSchema, "POST", payload);
        onCreated(created);
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <Overlay
      open={open}
      onClose={onClose}
      title="创建密钥"
      busy={action.busy}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={action.busy}>取消</Button>
          <Button type="submit" form="create-user-key-form" busy={action.busy}>创建</Button>
        </>
      }
    >
      <Form id="create-user-key-form" busy={action.busy} onSubmit={submit}>
        <FormSection title="基本信息">
          <FormGrid cols={2}>
            <Field label="密钥名称">
              <Input
                value={name}
                onChange={e => setName(e.currentTarget.value)}
                placeholder="例如：生产环境应用"
                maxLength={80}
                required
              />
            </Field>
            <Field label="绑定分组">
              <Select value={groupId} onChange={e => setGroupId(e.currentTarget.value)}>
                <option value="">默认分组</option>
                {groups.map(group => (
                  <option key={group.id} value={group.id}>
                    {group.name}（{group.rate_multiplier}x）
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="额度上限（USD，留空或 0 不限）">
              <Input
                value={quota}
                onChange={e => setQuota(e.currentTarget.value)}
                inputMode="decimal"
                placeholder="0"
                prefix="$"
              />
            </Field>
            <Field label="有效天数（留空永久）">
              <Input
                value={expiresInDays}
                onChange={e => setExpiresInDays(e.currentTarget.value)}
                inputMode="numeric"
                placeholder="30"
              />
            </Field>
          </FormGrid>
          <Field label="自定义密钥（可选）">
            <Input
              value={customKey}
              onChange={e => setCustomKey(e.currentTarget.value)}
              placeholder="留空由系统自动生成"
              autoComplete="off"
            />
          </Field>
        </FormSection>

        <FormSection title="限速（USD，0 表示不限）">
          <FormGrid cols={3}>
            <Field label="5 小时限速">
              <Input
                value={rateLimit5h}
                onChange={e => setRateLimit5h(e.currentTarget.value)}
                inputMode="decimal"
                placeholder="0"
                prefix="$"
              />
            </Field>
            <Field label="1 天限速">
              <Input
                value={rateLimit1d}
                onChange={e => setRateLimit1d(e.currentTarget.value)}
                inputMode="decimal"
                placeholder="0"
                prefix="$"
              />
            </Field>
            <Field label="7 天限速">
              <Input
                value={rateLimit7d}
                onChange={e => setRateLimit7d(e.currentTarget.value)}
                inputMode="decimal"
                placeholder="0"
                prefix="$"
              />
            </Field>
          </FormGrid>
        </FormSection>

        <FormSection title="IP 访问控制">
          <Field label="IP 白名单">
            <TagInput
              value={ipWhitelist}
              onChange={setIpWhitelist}
              placeholder="输入 IP 或 CIDR 后回车"
              validate={validateIpOrCidr}
            />
          </Field>
          <Field label="IP 黑名单">
            <TagInput
              value={ipBlacklist}
              onChange={setIpBlacklist}
              placeholder="输入 IP 或 CIDR 后回车"
              validate={validateIpOrCidr}
            />
          </Field>
        </FormSection>

        <ErrorLine value={action.error} />
      </Form>
    </Overlay>
  );
}

export function EditKeyDialog({
  item,
  groups,
  onClose,
  onUpdated,
}: {
  item: UserKey | null;
  groups: readonly UserGroup[];
  onClose: () => void;
  onUpdated: () => void;
}) {
  const [name, setName] = useState("");
  const [groupId, setGroupId] = useState("");
  const [status, setStatus] = useState("active");
  const [quota, setQuota] = useState("");
  const [resetQuota, setResetQuota] = useState(false);
  const [expiresAt, setExpiresAt] = useState("");
  const [ipWhitelist, setIpWhitelist] = useState<string[]>([]);
  const [ipBlacklist, setIpBlacklist] = useState<string[]>([]);
  const [rateLimit5h, setRateLimit5h] = useState("");
  const [rateLimit1d, setRateLimit1d] = useState("");
  const [rateLimit7d, setRateLimit7d] = useState("");
  const [resetRateLimitUsage, setResetRateLimitUsage] = useState(false);
  const action = useAction();

  useEffect(() => {
    if (!item) {
      action.clearError();
      return;
    }
    setName(item.name);
    setGroupId(item.group_id ?? "");
    setStatus(item.status === "inactive" ? "inactive" : "active");
    setQuota(String(fromMicros(item.quota_micros) ?? 0));
    setResetQuota(false);
    setExpiresAt(dateTimeInputValue(item.expires_at));
    setIpWhitelist([...item.ip_whitelist]);
    setIpBlacklist([...item.ip_blacklist]);
    setRateLimit5h(String(fromMicros(item.rate_limit_5h_micros) ?? 0));
    setRateLimit1d(String(fromMicros(item.rate_limit_1d_micros) ?? 0));
    setRateLimit7d(String(fromMicros(item.rate_limit_7d_micros) ?? 0));
    setResetRateLimitUsage(false);
    action.clearError();
  }, [item]);

  const submit = () => {
    if (!item) return;
    void action.run(async () => {
      try {
        const payload = buildUpdateKeyPayload({
          name,
          groupId,
          status,
          quota,
          resetQuota,
          expiresAt,
          ipWhitelist,
          ipBlacklist,
          rateLimit5h,
          rateLimit1d,
          rateLimit7d,
          resetRateLimitUsage,
        });
        await api(`/user/keys/${encodeURIComponent(item.id)}`, userKeySchema, "PUT", payload);
        onUpdated();
      } catch (err) {
        throw new Error(formatUserError(err));
      }
    });
  };

  return (
    <Overlay
      open={Boolean(item)}
      onClose={onClose}
      title={item ? `编辑密钥 · ${item.name}` : "编辑密钥"}
      busy={action.busy}
      footer={
        <>
          <Button variant="ghost" onClick={onClose} disabled={action.busy}>取消</Button>
          <Button type="submit" form="edit-user-key-form" busy={action.busy}>保存</Button>
        </>
      }
    >
      <Form id="edit-user-key-form" busy={action.busy} onSubmit={submit}>
        <FormSection title="基本信息">
          <FormGrid cols={2}>
            <Field label="密钥名称">
              <Input
                value={name}
                onChange={e => setName(e.currentTarget.value)}
                maxLength={80}
                required
              />
            </Field>
            <Field label="绑定分组">
              <Select value={groupId} onChange={e => setGroupId(e.currentTarget.value)}>
                <option value="">默认分组</option>
                {groups.map(group => (
                  <option key={group.id} value={group.id}>
                    {group.name}（{group.rate_multiplier}x）
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="状态">
              <Select value={status} onChange={e => setStatus(e.currentTarget.value)}>
                <option value="active">正常</option>
                <option value="inactive">已停用</option>
              </Select>
            </Field>
            <Field label="过期时间">
              <DatePicker
                mode="datetime"
                clearable
                presets={expiryDateTimePresets}
                value={expiresAt}
                onChange={setExpiresAt}
              />
            </Field>
          </FormGrid>
        </FormSection>

        <FormSection title="额度与限速（USD，0 表示不限）">
          <FormGrid cols={2}>
            <Field label="额度上限">
              <Input
                value={quota}
                onChange={e => setQuota(e.currentTarget.value)}
                inputMode="decimal"
                prefix="$"
              />
            </Field>
            <Field label="5 小时限速">
              <Input
                value={rateLimit5h}
                onChange={e => setRateLimit5h(e.currentTarget.value)}
                inputMode="decimal"
                prefix="$"
              />
            </Field>
            <Field label="1 天限速">
              <Input
                value={rateLimit1d}
                onChange={e => setRateLimit1d(e.currentTarget.value)}
                inputMode="decimal"
                prefix="$"
              />
            </Field>
            <Field label="7 天限速">
              <Input
                value={rateLimit7d}
                onChange={e => setRateLimit7d(e.currentTarget.value)}
                inputMode="decimal"
                prefix="$"
              />
            </Field>
          </FormGrid>
          <Checkbox checked={resetQuota} onChange={setResetQuota} label="同时重置已用额度" />
          <Checkbox
            checked={resetRateLimitUsage}
            onChange={setResetRateLimitUsage}
            label="同时重置限速窗口已用量"
          />
        </FormSection>

        <FormSection title="IP 访问控制">
          <Field label="IP 白名单">
            <TagInput
              value={ipWhitelist}
              onChange={setIpWhitelist}
              placeholder="输入 IP 或 CIDR 后回车"
              validate={validateIpOrCidr}
            />
          </Field>
          <Field label="IP 黑名单">
            <TagInput
              value={ipBlacklist}
              onChange={setIpBlacklist}
              placeholder="输入 IP 或 CIDR 后回车"
              validate={validateIpOrCidr}
            />
          </Field>
        </FormSection>

        <ErrorLine value={action.error} />
      </Form>
    </Overlay>
  );
}
