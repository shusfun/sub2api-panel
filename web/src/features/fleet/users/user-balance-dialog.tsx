import {useEffect, useState} from "react";
import {api} from "@/lib/http";
import {MICROS, moneyMicros} from "@/lib/money";
import {useAction} from "@/lib/requests";
import {userRow, type AdminUserDetail} from "@/schemas/users";
import {
  Field,
  FormGrid,
  Input,
  MoneyInput,
  Select,
  StepUpDialog,
  toast,
  validateMoneyMicros,
  withSiteKey,
} from "@/ui";

const MAX_BALANCE_MICROS = 1_000_000 * MICROS;

type BalanceAdjustSource =
  | "offline_payment"
  | "gift"
  | "compensation"
  | "offline_refund"
  | "correction_clawback";

export function UserBalanceDialog({
  open,
  siteKey,
  user,
  onClose,
  onDone,
}: {
  open: boolean;
  siteKey: string;
  user: AdminUserDetail;
  onClose: () => void;
  onDone: () => void;
}) {
  const op = useAction();
  const [operation, setOperation] = useState<"add" | "subtract" | "set">("add");
  const [source, setSource] = useState<BalanceAdjustSource | "">("");
  const [amount, setAmount] = useState("");
  const [received, setReceived] = useState("");
  const [notes, setNotes] = useState("");

  useEffect(() => {
    if (!open) return;
    setOperation("add");
    setSource("");
    setAmount("");
    setReceived("");
    setNotes("");
    op.clearError();
  }, [open, user.id]);

  if (!open) return null;

  const isZeroReceivedSource = source === "gift" || source === "compensation" || source === "correction_clawback";
  const showReceivedField = source === "offline_payment" || source === "offline_refund";
  const isAddMode = operation === "add";
  const isSubMode = operation === "subtract";

  return (
    <StepUpDialog
      open
      title="调整用户余额"
      description={`当前余额：${moneyMicros(user.balance_micros)}。确认后将经目标站点 Gate 调用官方接口调整。`}
      labels={[user.email, user.site_key]}
      actionLabel="调账"
      busy={op.busy}
      error={op.error}
      fieldErrors={op.fieldErrors}
      onClose={onClose}
      onConfirm={({totp}) => void op.run(async () => {
        if (!source) {
          throw new Error("请选择余额来源");
        }
        const check = validateMoneyMicros(amount, {required: true, allowZero: operation === "set", minMicros: operation === "set" ? 0 : 1, maxMicros: MAX_BALANCE_MICROS});
        if (check.error || check.micros === null) {
          throw new Error(check.error || (operation === "set" ? "请输入 0 到 1,000,000 之间的金额（最多 6 位小数）。" : "请输入大于 0 且不超过 1,000,000 的金额（最多 6 位小数）。"));
        }
        const balanceMicros = check.micros;
        if (operation === "subtract" && user.balance_micros != null && balanceMicros > user.balance_micros) {
          throw new Error(`扣减金额超过当前余额（${moneyMicros(user.balance_micros)}），余额不能扣成负数。`);
        }
        const payload: Record<string, unknown> = {
          operation,
          balance_micros: balanceMicros,
          source,
          ...(notes.trim() ? {notes: notes.trim()} : {}),
          ...(totp.trim() ? {totp: totp.trim()} : {}),
        };
        if (source === "offline_payment") {
          const maxRec = operation === "set" && user.balance_micros != null
            ? Math.max(0, balanceMicros - user.balance_micros)
            : balanceMicros;
          const recCheck = validateMoneyMicros(received.trim(), {required: true, allowZero: true, minMicros: 0, maxMicros: maxRec});
          if (recCheck.error || recCheck.micros === null) {
            throw new Error(recCheck.error || "请填写 0 到调账金额之间的实收金额");
          }
          payload.received_micros = recCheck.micros;
        } else if (source === "offline_refund" && received.trim() !== "") {
          const maxRef = operation === "set" && user.balance_micros != null
            ? Math.max(0, user.balance_micros - balanceMicros)
            : balanceMicros;
          const recCheck = validateMoneyMicros(received.trim(), {required: false, allowZero: true, minMicros: 0, maxMicros: maxRef});
          if (recCheck.error || recCheck.micros === null) {
            throw new Error(recCheck.error || "请填写 0 到扣减金额之间的退款金额");
          }
          payload.received_micros = recCheck.micros;
        } else if (isZeroReceivedSource) {
          payload.received_micros = 0;
        }
        await api(
          withSiteKey(`/admin/users/${user.id}/balance`, siteKey),
          userRow,
          "POST",
          payload,
        );
        toast("余额已调整");
        onDone();
        onClose();
      })}
    >
      <FormGrid>
        <Field label="调整方式" name="operation">
          <Select
            name="operation"
            value={operation}
            onChange={e => {
              const next = e.target.value as "add" | "subtract" | "set";
              setOperation(next);
              if (next === "add" && (source === "offline_refund" || source === "correction_clawback")) {
                setSource("");
                setReceived("");
              } else if (next === "subtract" && (source === "offline_payment" || source === "gift" || source === "compensation")) {
                setSource("");
                setReceived("");
              }
            }}
          >
            <option value="add">增加余额</option>
            <option value="subtract">扣减余额</option>
            <option value="set">设置为指定金额</option>
          </Select>
        </Field>
        <Field label="金额 ($)" name="balance_micros">
          <MoneyInput
            name="balance_micros"
            allowZero={operation === "set"}
            minMicros={operation === "set" ? 0 : 1}
            maxMicros={MAX_BALANCE_MICROS}
            value={amount}
            onValueChange={raw => setAmount(raw)}
            placeholder="例如 10.00"
            required
          />
        </Field>
        <Field label="来源" name="source">
          <Select
            name="source"
            value={source}
            required
            onChange={e => {
              const next = e.target.value as BalanceAdjustSource | "";
              setSource(next);
              if (next === "gift" || next === "compensation" || next === "correction_clawback") {
                setReceived("0");
              } else {
                setReceived("");
              }
            }}
          >
            <option value="">请选择来源…</option>
            {(isAddMode || operation === "set") && (
              <>
                <option value="offline_payment">线下收款（加余额）</option>
                <option value="gift">赠送（加余额）</option>
                <option value="compensation">补偿（加余额）</option>
              </>
            )}
            {(isSubMode || operation === "set") && (
              <>
                <option value="offline_refund">线下退款（冲减收入）</option>
                <option value="correction_clawback">纠错扣回（冲减让利）</option>
              </>
            )}
          </Select>
        </Field>
        {showReceivedField && (
          <Field label={source === "offline_payment" ? "实收金额 ($)" : "退款金额（留空同扣额）($)"} name="received_micros">
            <MoneyInput
              name="received_micros"
              allowZero
              minMicros={0}
              maxMicros={MAX_BALANCE_MICROS}
              value={received}
              onValueChange={setReceived}
              required={source === "offline_payment"}
            />
          </Field>
        )}
      </FormGrid>
      <Field label="备注（可选）" name="notes">
        <Input name="notes" maxLength={255} value={notes} onChange={e => setNotes(e.currentTarget.value)} placeholder="调账原因" />
      </Field>
    </StepUpDialog>
  );
}
