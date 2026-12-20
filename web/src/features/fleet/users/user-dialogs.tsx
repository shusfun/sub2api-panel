import {useEffect, useState} from "react";
import {
  Badge,
  Button,
  EmptyState,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormActions,
  FormSkeleton,
  Input,
  InsetGroup,
  InsetRow,
  MaskedSecret,
  Overlay,
  Resource,
  Select,
  StepUpDialog,
  toast,
} from "@/ui";
import {date} from "@/lib/format";
import {api, describeError} from "@/lib/http";
import {invalidateResourceCache, useAction, useResource} from "@/lib/requests";
import {
  fleetKeyPurposeUpdateResponseSchema,
  fleetUserActionResponseSchema,
  fleetUserKeysResponseSchema,
  type FleetKeyPurpose,
  type FleetUser,
  type FleetUserActionType,
} from "@/schemas/fleet-users";
import {parseDecimalToMicros} from "../supply/supply-helpers";

export type FleetUserKeyTarget = {
  site_key: string;
  user_id: string;
};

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

export function collectUserTargets(users: readonly FleetUser[]): Array<{site_key: string; user_id: string}> {
  const seen = new Set<string>();
  const out: Array<{site_key: string; user_id: string}> = [];
  for (const user of users) {
    if (user.site_key !== null && user.user_id !== null) {
      const key = `${user.site_key}:${user.user_id}`;
      if (!seen.has(key)) {
        seen.add(key);
        out.push({site_key: user.site_key, user_id: user.user_id});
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

  if (!actionType) return null;
  const meta = ACTION_META[actionType];
  const targets = collectUserTargets(users);
  const siteCount = new Set(targets.map(t => t.site_key)).size;

  const closeAll = () => {
    setDeltaAmount("");
    setRateValue("");
    setReason("");
    action.clearError();
    onClose();
  };

  const handleSubmit = (totp: string) => {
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
      onDone();
      onClose();
    });
  };

  if (targets.length === 0) {
    return (
      <Overlay
        open
        title={meta.title}
        busy={action.busy}
        onClose={closeAll}
        footer={
          <FormActions>
            <Button variant="ghost" disabled={action.busy} onClick={closeAll}>取消</Button>
          </FormActions>
        }
      >
        <Feedback>{meta.description}</Feedback>
        <InsetGroup title="目标范围">
          <InsetRow label={`共 ${targets.length} 个站点账号`}>
            <Badge variant="soft" tone="info">{siteCount} 个站点</Badge>
          </InsetRow>
        </InsetGroup>
        <Feedback tone="error">当前列表未提供合并行对应的站点账号目标，请关闭「同邮箱合并为一人」后重新勾选。</Feedback>
        <ErrorLine value={action.error} />
      </Overlay>
    );
  }

  return (
    <StepUpDialog
      open
      title={meta.title}
      description={meta.description}
      confirmLabel={meta.confirmLabel}
      busy={action.busy}
      error={action.error}
      fieldErrors={action.fieldErrors}
      onClose={closeAll}
      onConfirm={({totp}) => handleSubmit(totp)}
    >
      <InsetGroup title="目标范围">
        <InsetRow label={`共 ${targets.length} 个站点账号`}>
          <Badge variant="soft" tone="info">{siteCount} 个站点</Badge>
        </InsetRow>
      </InsetGroup>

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
    </StepUpDialog>
  );
}

export function KeyPurposeDialog({
  open,
  title,
  target,
  defaultPurpose = "downstream",
  onClose,
  onDone,
}: {
  open: boolean;
  title: string;
  target: FleetUserKeyTarget | null;
  defaultPurpose?: FleetKeyPurpose;
  onClose: () => void;
  onDone: () => void;
}) {
  const [purpose, setPurpose] = useState<FleetKeyPurpose>(defaultPurpose);
  const [downstreamName, setDownstreamName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [keysRevision, setKeysRevision] = useState(0);

  const keysPath = target
    ? `/fleet/users/${encodeURIComponent(target.site_key)}/${encodeURIComponent(target.user_id)}/keys`
    : "";
  const keysState = useResource(
    () => api(keysPath, fleetUserKeysResponseSchema),
    keysPath,
    open && target !== null,
    keysRevision,
  );
  const keys = keysState?.value?.items ?? [];

  useEffect(() => {
    if (!open) return;
    setPurpose(defaultPurpose);
    setDownstreamName("");
    setError("");
  }, [open, target?.site_key, target?.user_id, defaultPurpose]);

  if (!open) return null;

  const canSave = target !== null && !keysState?.loading && !keysState?.error && keys.length > 0;

  const handleClose = () => {
    setError("");
    onClose();
  };

  const handleSave = async () => {
    if (!target || keys.length === 0) {
      setError("暂无可更新的 API Key。");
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
          `/fleet/keys/${encodeURIComponent(key.site_key)}/${encodeURIComponent(key.key_id)}/purpose`,
          fleetKeyPurposeUpdateResponseSchema,
          "PUT",
          payload,
        );
      }
      invalidateResourceCache(keysPath);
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
      onClose={handleClose}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={busy} onClick={handleClose}>取消</Button>
          <Button busy={busy} disabled={!canSave} onClick={() => void handleSave()}>
            保存用途
          </Button>
        </FormActions>
      }
    >
      <Feedback>
        Key 用途决定收入与利润归属：普通用户与下游对接计入收入，自用 Key 不计收入但计入账号成本。
      </Feedback>

      {target === null ? (
        <Feedback tone="error">
          合并视图不支持按用户设置 Key 用途，请关闭「同邮箱合并为一人」后针对单个站点用户操作。
        </Feedback>
      ) : (
        <Resource state={keysState} fallback={<FormSkeleton />}>
          {data => {
            if (data.items.length === 0) {
              return (
                <EmptyState
                  title="该用户暂无 API Key"
                  description="站点 Gate 同步到该用户的 Key 后，可在此调整用途归属。"
                />
              );
            }
            return (
              <div className="stack">
                <InsetGroup title={`涉及 ${data.items.length} 个 Key`}>
                  {data.items.slice(0, 8).map(key => {
                    const metaParts: string[] = [];
                    if (key.name) metaParts.push(key.name);
                    if (key.updated_at) metaParts.push(`更新于 ${date(key.updated_at)}`);
                    return (
                      <InsetRow
                        key={`${key.site_key}:${key.key_id}`}
                        label={<MaskedSecret masked={key.mask || key.prefix || "已隐藏"} />}
                        hint={metaParts.length > 0 ? metaParts.join(" · ") : undefined}
                      >
                        <Badge variant="tag">
                          {key.purpose === "downstream"
                            ? (key.downstream_name ? `下游 · ${key.downstream_name}` : "下游")
                            : key.purpose === "self" ? "自用" : "普通用户"}
                        </Badge>
                      </InsetRow>
                    );
                  })}
                  {data.items.length > 8 && <InsetRow label={`其余 ${data.items.length - 8} 个 Key 将一并更新`} />}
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
            );
          }}
        </Resource>
      )}

      {target !== null && keysState?.error && (
        <Button size="sm" variant="outline" onClick={() => setKeysRevision(v => v + 1)}>
          重试加载 Key 明细
        </Button>
      )}

      <ErrorLine value={error} />
    </Overlay>
  );
}
