import {useState} from "react";
import {
  Badge,
  Button,
  ErrorLine,
  Feedback,
  Field,
  FormActions,
  Input,
  InsetGroup,
  InsetRow,
  MoneyInput,
  Overlay,
  StepUpDialog,
  toast,
  validateMoneyMicros,
} from "@/ui";
import {api} from "@/lib/http";
import {parseUsdToMicros} from "@/lib/money";
import {useAction} from "@/lib/requests";
import {
  fleetUserActionResponseSchema,
  type FleetUser,
  type FleetUserActionType,
} from "@/schemas/fleet-users";

const ACTION_META: Record<FleetUserActionType, {title: string; description: string; actionLabel: string}> = {
  adjust_balance: {
    title: "批量调余额",
    description: "通过各目标站点的 Gate 调用官方接口调整用户余额，正数为增加、负数为扣减。",
    actionLabel: "调整余额",
  },
  set_group_rate: {
    title: "设置专属倍率",
    description: "为所选用户统一设置专属分组倍率，由对应站点 Gate 写入。",
    actionLabel: "设置倍率",
  },
  disable: {
    title: "批量停用用户",
    description: "停用所选用户在各自站点的账号，确认后由对应站点 Gate 执行。",
    actionLabel: "停用",
  },
  enable: {
    title: "批量启用用户",
    description: "重新启用所选用户在各自站点的账号。",
    actionLabel: "启用",
  },
  reset_limits: {
    title: "重置限额",
    description: "重置所选用户的速率或用量限额。",
    actionLabel: "重置",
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
        const check = validateMoneyMicros(deltaAmount, {required: true, allowNegative: true, allowZero: false});
        if (check.error || check.micros === null) {
          throw new Error(check.error || "请输入非零的调整金额（最多 6 位小数）。");
        }
        params.delta_micros = check.micros;
        if (reason.trim()) params.reason = reason.trim();
      } else if (actionType === "set_group_rate") {
        const micros = parseUsdToMicros(rateValue, false);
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
      actionLabel={meta.actionLabel}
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
            <MoneyInput
              name="delta_micros"
              allowNegative
              allowZero={false}
              value={deltaAmount}
              onValueChange={raw => setDeltaAmount(raw)}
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
