import {useEffect, useId, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {MICROS} from "@/lib/money";
import {useAction} from "@/lib/requests";
import {createdRedeemCode, empty} from "@/schemas";
import {
  Button, DatePicker, ErrorLine, Field, Form, FormGrid, GroupSelect, Input, InsetRow,
  MoneyInput, Overlay, Segmented, Select, Switch, UserSelect, expiryDateTimePresets, useSiteKey, validateMoneyMicros, withSiteKey,
} from "@/ui";

export type CreatedCode = z.infer<typeof createdRedeemCode>;
export type RedeemBatchType = "shop_sale" | "discount" | "gift" | "compensation";

const MAX_BALANCE_MICROS = 1_000_000 * MICROS;

export const redeemBatchTypeLabels: Record<RedeemBatchType, string> = {
  shop_sale: "小铺售卖",
  discount: "折扣",
  gift: "赠送",
  compensation: "补偿",
};

export function EditCodesBatch({ids, onClose, onSaved}: {ids: number[]; onClose: () => void; onSaved: (total: number) => void}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const action = useAction();
  const [expiry, setExpiry] = useState("");
  const [group, setGroup] = useState("");
  const [editGroup, setEditGroup] = useState(false);
  const [editNotes, setEditNotes] = useState(false);
  return (
    <Overlay
      open
      title="批量编辑兑换码"
      onClose={onClose}
      busy={action.busy}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} busy={action.busy}>保存 {ids.length} 张兑换码</Button>
        </>
      }
    >
      <Form
        id={formID}
        onSubmit={event => {
          const values = new FormData(event.currentTarget);
          void action.run(async () => {
            const fields: Record<string, unknown> = {};
            if (values.get("status")) fields.status = values.get("status");
            if (expiry === "clear") fields.expires_at = null;
            if (expiry === "set") {
              const dt = new Date(String(values.get("expires_at") ?? ""));
              if (!Number.isFinite(dt.getTime())) throw new Error("请输入有效的到期时间");
              fields.expires_at = dt.toISOString();
            }
            if (editGroup) fields.group_id = group ? Number(group) : null;
            if (editNotes) fields.notes = String(values.get("notes") ?? "");
            if (!Object.keys(fields).length) throw new Error("请选择要修改的字段");
            const result = await api(withSiteKey("/admin/redeem-codes/batch-update", siteKey), z.object({updated: z.number()}), "POST", {ids, fields});
            onSaved(result.updated);
          });
        }}
      >
        <Field label="状态"><Select name="status"><option value="">保持原值</option><option value="unused">启用</option><option value="disabled">停用</option></Select></Field>
        <Field label="到期时间"><Select value={expiry} onChange={event => setExpiry(event.target.value)}><option value="">保持原值</option><option value="set">设置时间</option><option value="clear">清除</option></Select></Field>
        {expiry === "set" && <Field label="到期于"><DatePicker mode="datetime" name="expires_at" presets={expiryDateTimePresets} required /></Field>}
        <InsetRow label="更改订阅分组"><Switch hideLabel label="更改订阅分组" checked={editGroup} onChange={setEditGroup} /></InsetRow>
        {editGroup && <Field label="订阅分组"><GroupSelect variant="cards" subscriptionOnly value={group} onChange={setGroup} placeholder="清除分组" /></Field>}
        <InsetRow label="更改备注"><Switch hideLabel label="更改备注" checked={editNotes} onChange={setEditNotes} /></InsetRow>
        {editNotes && <Field label="新备注"><Input name="notes" maxLength={255} /></Field>}
        <ErrorLine value={action.error} />
      </Form>
    </Overlay>
  );
}

export function GenerateRedeemDialog({
  open,
  revision,
  onClose,
  onGenerated,
  onDirectRedeemed,
}: {
  open: boolean;
  revision: number;
  onClose: () => void;
  onGenerated: (codes: CreatedCode[]) => void;
  onDirectRedeemed: (userID: number) => void;
}) {
  const siteKey = useSiteKey();
  const formID = useId();
  const [mode, setMode] = useState<"batch" | "direct">("batch");
  const [kind, setKind] = useState<"balance" | "subscription" | "concurrency" | "invitation">("balance");
  const [batchType, setBatchType] = useState<RedeemBatchType | "">("");
  const [faceValue, setFaceValue] = useState("10");
  const [receivedValue, setReceivedValue] = useState("");
  const [bonusValue, setBonusValue] = useState("0");
  const [groupID, setGroupID] = useState("");
  const [targetUser, setTargetUser] = useState("");
  const op = useAction();

  const isZeroReceivedBatch = batchType === "gift" || batchType === "compensation";

  useEffect(() => {
    if (!open) return;
    setMode("batch");
    setKind("balance");
    setBatchType("");
    setFaceValue("10");
    setReceivedValue("");
    setBonusValue("0");
    setGroupID("");
    setTargetUser("");
    op.clearError();
  }, [open]);

  return (
    <Overlay
      open={open}
      title="生成兑换码"
      onClose={onClose}
      busy={op.busy}
      footer={
        <>
          <Button variant="outline" onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} disabled={(mode === "direct" && !targetUser) || (kind === "subscription" && !groupID)} busy={op.busy}>
            {mode === "direct" ? "充值" : "生成"}
          </Button>
        </>
      }
    >
      <Segmented
        label="发卡模式"
        value={mode}
        options={[["batch", "批量生成"], ["direct", "直接充给用户"]] as const}
        onChange={next => {
          setMode(next);
          if (next === "direct" && kind === "invitation") setKind("balance");
        }}
      />
      <Form
        id={formID}
        busy={op.busy}
        onSubmit={e => {
          const fd = new FormData(e.currentTarget);
          void op.run(async () => {
            const rawValue = kind === "balance" ? faceValue.trim() : String(fd.get("value") ?? "").trim();
            const parsedValue = Number(rawValue);
            const valueCheck = kind === "balance"
              ? validateMoneyMicros(rawValue, {required: true, allowZero: false, minMicros: 1, maxMicros: MAX_BALANCE_MICROS})
              : null;
            const parsedValueMicros = valueCheck?.micros ?? null;
            const rawValidity = String(fd.get("validity_days") ?? "").trim();
            const parsedValidity = Number(rawValidity);
            let unitReceivedMicros: number | undefined;
            let bonusMicros: number | undefined;

            if (kind === "balance") {
              if (!valueCheck || valueCheck.error || parsedValueMicros === null) {
                throw new Error(valueCheck?.error || "单张金额必须为大于 0 且不超过 1,000,000 的数字（最多 6 位小数）");
              }
              if (!batchType) {
                throw new Error("请选择批次类型");
              }
              if (isZeroReceivedBatch) {
                unitReceivedMicros = 0;
              } else {
                const recCheck = validateMoneyMicros(receivedValue.trim(), {required: true, allowZero: true, minMicros: 0, maxMicros: parsedValueMicros});
                if (recCheck.error || recCheck.micros === null) {
                  throw new Error(recCheck.error || "单张实收必须在 0 与面值之间（最多 6 位小数）");
                }
                unitReceivedMicros = recCheck.micros;
              }
            } else if (kind === "invitation") {
              const bonusCheck = validateMoneyMicros(bonusValue.trim() || "0", {required: true, allowZero: true, minMicros: 0, maxMicros: MAX_BALANCE_MICROS});
              if (bonusCheck.error || bonusCheck.micros === null) {
                throw new Error(bonusCheck.error || "附带余额须为不小于 0 的金额（最多 6 位小数）");
              }
              bonusMicros = bonusCheck.micros;
            } else if (kind === "concurrency") {
              if (!rawValue || !Number.isInteger(parsedValue) || parsedValue < 1 || parsedValue > 1_000_000) {
                throw new Error("增加并发数必须为正整数");
              }
            } else if (kind === "subscription") {
              if (!groupID || !(Number(groupID) > 0)) {
                throw new Error("请选择关联订阅分组");
              }
              if (!rawValidity || !Number.isInteger(parsedValidity) || parsedValidity < 1 || parsedValidity > 36500) {
                throw new Error("开通有效天数必须为 1–36500 的整数");
              }
            }
            if (mode === "direct") {
              const uid = Number(targetUser);
              if (!Number.isInteger(uid) || uid < 1) {
                throw new Error("请选择目标用户");
              }
              await api(withSiteKey("/admin/redeem-codes/create-and-redeem", siteKey), empty, "POST", {
                user_id: uid,
                type: kind,
                ...(kind === "balance"
                  ? {value_micros: parsedValueMicros, batch_type: batchType, unit_received_micros: unitReceivedMicros}
                  : {quantity: kind === "subscription" ? 1 : parsedValue}),
                ...(kind === "subscription" ? {group_id: Number(groupID), validity_days: parsedValidity} : {}),
                notes: String(fd.get("notes") ?? "").trim(),
                operation_id: crypto.randomUUID(),
              });
              onDirectRedeemed(uid);
              return;
            }
            const rawCount = String(fd.get("count") ?? "").trim();
            const parsedCount = Number(rawCount);
            if (!rawCount || !Number.isInteger(parsedCount) || parsedCount < 1 || parsedCount > 100) {
              throw new Error("生成张数必须为 1–100 的整数");
            }
            const rawExpiry = String(fd.get("expires_in_days") ?? "").trim();
            const parsedExpiry = Number(rawExpiry);
            if (!rawExpiry || !Number.isInteger(parsedExpiry) || parsedExpiry < 1 || parsedExpiry > 3650) {
              throw new Error("兑换码有效天数必须为 1–3650 的整数");
            }
            const res = await api(withSiteKey("/admin/redeem-codes/generate", siteKey), z.object({codes: z.array(createdRedeemCode)}), "POST", {
              count: parsedCount,
              type: kind,
              ...(kind === "balance"
                ? {value_micros: parsedValueMicros, batch_type: batchType, unit_received_micros: unitReceivedMicros}
                : kind === "invitation"
                  ? {bonus_micros: bonusMicros}
                  : {quantity: kind === "subscription" ? 1 : parsedValue}),
              ...(kind === "subscription" ? {group_id: Number(groupID), validity_days: parsedValidity} : {}),
              expires_in_days: parsedExpiry,
              operation_id: crypto.randomUUID(),
            });
            onGenerated(res.codes);
          });
        }}
      >
        {mode === "direct" && (
          <Field label="目标用户"><UserSelect value={targetUser} clearable={false} placeholder="搜索用户邮箱…" onChange={v => setTargetUser(v)} /></Field>
        )}
        <FormGrid key={kind}>
          <Field label="类型">
            <Select value={kind} onChange={e => setKind(e.target.value as "balance" | "subscription" | "concurrency" | "invitation")}>
              <option value="balance">余额充值码</option>
              <option value="subscription">套餐订阅码</option>
              <option value="concurrency">并发扩容码</option>
              {mode === "batch" && <option value="invitation">注册邀请码</option>}
            </Select>
          </Field>
          {mode === "batch" && (
            <Field label="生成张数 (1–100)"><Input name="count" type="number" min="1" max="100" defaultValue="5" required /></Field>
          )}
          {(kind === "balance" || kind === "concurrency") && (
            <Field label={kind === "balance" ? "单张面值 ($)" : "增加并发数"}>
              {kind === "balance" ? (
                <MoneyInput
                  name="value"
                  allowZero={false}
                  minMicros={1}
                  maxMicros={MAX_BALANCE_MICROS}
                  value={faceValue}
                  onValueChange={setFaceValue}
                  required
                />
              ) : (
                <Input
                  name="value"
                  type="number"
                  min="1"
                  step="1"
                  defaultValue="1"
                  required
                />
              )}
            </Field>
          )}
          {mode === "batch" && (
            <Field label="兑换码有效天数"><Input name="expires_in_days" type="number" min="1" max="3650" defaultValue="30" required /></Field>
          )}
        </FormGrid>
        {kind === "balance" && (
          <FormGrid>
            <Field label="批次类型" name="batch_type">
              <Select
                name="batch_type"
                value={batchType}
                required
                onChange={e => {
                  const next = e.target.value as RedeemBatchType | "";
                  setBatchType(next);
                  if (next === "gift" || next === "compensation") {
                    setReceivedValue("0");
                  }
                }}
              >
                <option value="">请选择批次类型…</option>
                <option value="shop_sale">小铺售卖</option>
                <option value="discount">折扣</option>
                <option value="gift">赠送</option>
                <option value="compensation">补偿</option>
              </Select>
            </Field>
            <Field label="单张实收 ($)" name="unit_received_micros">
              <MoneyInput
                name="unit_received_micros"
                allowZero
                minMicros={0}
                maxMicros={MAX_BALANCE_MICROS}
                value={isZeroReceivedBatch ? "0" : receivedValue}
                disabled={isZeroReceivedBatch}
                onValueChange={setReceivedValue}
                required
              />
            </Field>
          </FormGrid>
        )}
        {kind === "invitation" && (
          <Field label="附带余额 ($)" name="bonus_micros">
            <MoneyInput
              name="bonus_micros"
              allowZero
              minMicros={0}
              maxMicros={MAX_BALANCE_MICROS}
              value={bonusValue}
              onValueChange={setBonusValue}
            />
          </Field>
        )}
        {kind === "subscription" && (
          <>
            <Field label="订阅分组"><GroupSelect variant="cards" value={groupID} subscriptionOnly revision={revision} clearable={false} placeholder="选择订阅组…" onChange={setGroupID} /></Field>
            <Field label="开通有效天数"><Input name="validity_days" type="number" min="1" max="3650" defaultValue="30" required /></Field>
          </>
        )}
        {mode === "direct" && <Field label="备注（选填）"><Input name="notes" maxLength={200} /></Field>}
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}
