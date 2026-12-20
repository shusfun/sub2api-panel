import {useState} from "react";
import {
  Badge,
  Button,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormActions,
  Input,
  InsetGroup,
  InsetRow,
  MaskedSecret,
  OtpInput,
  Overlay,
  Select,
  toast,
} from "@/ui";
import {api, describeError} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {
  fleetKeyPurposeUpdateResponseSchema,
  fleetUserActionResponseSchema,
  type FleetKeyPurpose,
  type FleetUser,
  type FleetUserActionType,
  type FleetUserKey,
} from "@/schemas/fleet-users";
import type {FleetId} from "@/schemas/fleet-supply";
import {parseDecimalToMicros} from "../supply/supply-helpers";

const ACTION_META: Record<FleetUserActionType, {title: string; description: string; confirmLabel: string}> = {
  adjust_balance: {
    title: "批量调余额",
    description: "通过各目标站点的 Gate 调用官方接口调整用户余额，正数为增加、负数为扣减。",
    confirmLabel: "验证并调整余额",
  },
  set_group_rate: {
    title: "设置专属倍率",
    description: "为所选用户统一设置专属分组倍率，由对应站点 Gate 写入。",
    confirmLabel: "验证并设置倍率",
  },
  disable: {
    title: "批量停用用户",
    description: "停用所选用户在各自站点的账号，需二次验证确认。",
    confirmLabel: "验证并停用",
  },
  enable: {
    title: "批量启用用户",
    description: "重新启用所选用户在各自站点的账号。",
    confirmLabel: "验证并启用",
  },
  reset_limits: {
    title: "重置限额",
    description: "重置所选用户的速率或用量限额。",
    confirmLabel: "验证并重置",
  },
};

export function collectUserTargets(users: readonly FleetUser[]): Array<{site_id: FleetId; user_id: FleetId}> {
  const seen = new Set<string>();
  const out: Array<{site_id: FleetId; user_id: FleetId}> = [];
  for (const user of users) {
    if (user.targets && user.targets.length > 0) {
      for (const target of user.targets) {
        const key = `${target.site_id}:${target.user_id}`;
        if (!seen.has(key)) {
          seen.add(key);
          out.push({site_id: target.site_id, user_id: target.user_id});
        }
      }
      continue;
    }
    if (user.site_id !== null && user.user_id !== null) {
      const key = `${user.site_id}:${user.user_id}`;
      if (!seen.has(key)) {
        seen.add(key);
        out.push({site_id: user.site_id, user_id: user.user_id});
      }
    }
  }
  return out;
}

export function UserBatchDialog({
  actionType,
  users,
  onClose,
  onDone,
}: {
  actionType: FleetUserActionType | null;
  users: FleetUser[];
  onClose: () => void;
  onDone: () => void;
}) {
  const action = useAction();
  const [deltaAmount, setDeltaAmount] = useState("");
  const [rateValue, setRateValue] = useState("");
  const [reason, setReason] = useState("");
  const [totp, setTotp] = useState("");

  if (!actionType) return null;
  const meta = ACTION_META[actionType];
  const targets = collectUserTargets(users);
  const siteCount = new Set(targets.map(t => String(t.site_id))).size;

  const closeAll = () => {
    setDeltaAmount("");
    setRateValue("");
    setReason("");
    setTotp("");
    action.clearError();
    onClose();
  };

  const handleSubmit = () => {
    void action.run(async () => {
      if (targets.length === 0) {
        throw new Error("所选用户缺少具体站点账号信息，请关闭「同邮箱合并」后重试。");
      }
      const params: Record<string, unknown> = {};
      if (actionType === "adjust_balance") {
        const micros = parseDecimalToMicros(deltaAmount, true);
        if (micros === null || micros === 0) {
          throw new Error("请输入非零的调整金额（最多 6 位小数）。");
        }
        params.delta_micros = micros;
        if (reason.trim()) params.reason = reason.trim();
      } else if (actionType === "set_group_rate") {
        const micros = parseDecimalToMicros(rateValue, false);
        if (micros === null || micros <= 0) {
          throw new Error("请输入大于 0 的倍率数值（最多 6 位小数）。");
        }
        params.rate_micros = micros;
      }

      const result = await api("/fleet/users/actions", fleetUserActionResponseSchema, "POST", {
        targets,
        action: actionType,
        params,
        totp: totp.trim(),
      });
      toast(`已提交批量任务（${result.job_id}），将由各站 Gate 执行`);
      setDeltaAmount("");
      setRateValue("");
      setReason("");
      setTotp("");
      onDone();
      onClose();
    });
  };

  const needsParamValid = actionType === "adjust_balance"
    ? deltaAmount.trim().length > 0
    : actionType === "set_group_rate"
      ? rateValue.trim().length > 0
      : true;

  return (
    <Overlay
      open
      title={meta.title}
      busy={action.busy}
      onClose={closeAll}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={action.busy} onClick={closeAll}>取消</Button>
          <Button
            busy={action.busy}
            disabled={targets.length === 0 || !needsParamValid || !/^\d{6}$/.test(totp.trim())}
            onClick={handleSubmit}
          >
            {meta.confirmLabel}
          </Button>
        </FormActions>
      }
    >
      <Feedback>{meta.description}</Feedback>
      <InsetGroup title="目标范围">
        <InsetRow label={`共 ${targets.length} 个站点账号`}>
          <Badge variant="soft" tone="info">{siteCount} 个站点</Badge>
        </InsetRow>
      </InsetGroup>

      {targets.length === 0 ? (
        <Feedback tone="error">当前列表未提供合并行对应的站点账号目标，请关闭「同邮箱合并为一人」后重新勾选。</Feedback>
      ) : (
        <Form busy={action.busy} errors={action.fieldErrors} onSubmit={handleSubmit}>
          {actionType === "adjust_balance" && (
            <>
              <Field label="调整金额" name="delta_micros" hint="正数加款，负数扣款，单位美元 ($)。">
                <Input
                  name="delta_micros"
                  prefix="$"
                  value={deltaAmount}
                  onChange={e => setDeltaAmount(e.currentTarget.value)}
                  placeholder="例如 20 或 -5"
                  required
                />
              </Field>
              <Field label="备注（可选）" name="reason">
                <Input
                  name="reason"
                  value={reason}
                  onChange={e => setReason(e.currentTarget.value)}
                  placeholder="调账原因"
                />
              </Field>
            </>
          )}

          {actionType === "set_group_rate" && (
            <Field label="专属分组倍率" name="rate_micros" hint="×1 表示标准价。">
              <Input
                name="rate_micros"
                prefix="×"
                value={rateValue}
                onChange={e => setRateValue(e.currentTarget.value)}
                placeholder="例如 0.85"
                required
              />
            </Field>
          )}

          <Field label="验证器 6 位动态码" name="totp">
            <OtpInput
              name="totp"
              value={totp}
              onChange={e => setTotp(e.currentTarget.value)}
              required
            />
          </Field>
        </Form>
      )}
      <ErrorLine value={action.error} />
    </Overlay>
  );
}

export function KeyPurposeDialog({
  open,
  title,
  keys,
  defaultPurpose = "downstream",
  onClose,
  onDone,
}: {
  open: boolean;
  title: string;
  keys: FleetUserKey[];
  defaultPurpose?: FleetKeyPurpose;
  onClose: () => void;
  onDone: () => void;
}) {
  const [purpose, setPurpose] = useState<FleetKeyPurpose>(defaultPurpose);
  const [downstreamName, setDownstreamName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  if (!open) return null;

  const handleSave = async () => {
    if (keys.length === 0) {
      setError("当前列表接口未返回目标用户的 Key 明细，无法调用用途设置接口。");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const payload: {purpose: FleetKeyPurpose; downstream_name?: string} = {purpose};
      if (purpose === "downstream" && downstreamName.trim()) {
        payload.downstream_name = downstreamName.trim();
      }
      for (const key of keys) {
        await api(
          `/fleet/keys/${encodeURIComponent(String(key.site_id))}/${encodeURIComponent(String(key.key_id))}/purpose`,
          fleetKeyPurposeUpdateResponseSchema,
          "PUT",
          payload,
        );
      }
      toast(`已更新 ${keys.length} 个 Key 的用途`);
      setDownstreamName("");
      onDone();
      onClose();
    } catch (err) {
      setError(describeError(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Overlay
      open
      title={title}
      busy={busy}
      onClose={() => {
        setError("");
        onClose();
      }}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={busy} onClick={onClose}>取消</Button>
          <Button busy={busy} disabled={keys.length === 0} onClick={() => void handleSave()}>
            保存用途
          </Button>
        </FormActions>
      }
    >
      <Feedback>
        Key 用途决定收入与利润归属：普通用户与下游对接计入收入，自用 Key 不计收入但计入账号成本。
      </Feedback>

      {keys.length === 0 ? (
        <Feedback tone="error">
          当前 /api/fleet/users 响应未携带该用户的 Key 明细（key_id），待后端补充明细字段或提供专用入口后即可直接设置。
        </Feedback>
      ) : (
        <div className="stack">
          <InsetGroup title={`涉及 ${keys.length} 个 Key`}>
            {keys.slice(0, 8).map(key => (
              <InsetRow
                key={`${key.site_id}:${key.key_id}`}
                label={<MaskedSecret masked={key.mask || key.prefix || "已隐藏"} />}
                hint={key.name || undefined}
              >
                <Badge variant="tag">
                  {key.purpose === "downstream" ? "下游" : key.purpose === "self" ? "自用" : "普通用户"}
                </Badge>
              </InsetRow>
            ))}
            {keys.length > 8 && <InsetRow label={`其余 ${keys.length - 8} 个 Key 将一并更新`} />}
          </InsetGroup>

          <Form busy={busy} onSubmit={() => void handleSave()}>
            <Field label="Key 用途" name="purpose">
              <Select
                name="purpose"
                value={purpose}
                onChange={e => setPurpose(e.target.value as FleetKeyPurpose)}
              >
                <option value="user">普通用户</option>
                <option value="downstream">下游对接</option>
                <option value="self">自用</option>
              </Select>
            </Field>

            {purpose === "downstream" && (
              <Field label="下游名称（可选）" name="downstream_name" hint="用于在总览大客户/下游排行中展示。">
                <Input
                  name="downstream_name"
                  value={downstreamName}
                  onChange={e => setDownstreamName(e.currentTarget.value)}
                  placeholder="例如：阿木工作室"
                />
              </Field>
            )}
          </Form>
        </div>
      )}

      <ErrorLine value={error} />
    </Overlay>
  );
}
