import {useEffect, useId, useState} from "react";
import {z} from "zod";
import {api, describeError} from "@/lib/http";
import {MICROS, moneyMicros} from "@/lib/money";
import {useAction} from "@/lib/requests";
import {empty} from "@/schemas/common";
import {userRow, type AdminUserDetail} from "@/schemas/users";
import {
  fleetKeyPurposeUpdateResponseSchema,
  type FleetKeyPurpose,
  type FleetUserKey,
} from "@/schemas/fleet-users";
import {
  Button,
  ErrorLine,
  Feedback,
  Field,
  Form,
  FormActions,
  FormGrid,
  GroupSelect,
  Input,
  MoneyInput,
  MultiGroupSelect,
  Overlay,
  Select,
  StepUpDialog,
  Switch,
  Textarea,
  toast,
  validateMoneyMicros,
  withSiteKey,
} from "@/ui";

const MAX_BALANCE_MICROS = 1_000_000 * MICROS;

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
  const [amount, setAmount] = useState("");
  const [notes, setNotes] = useState("");

  useEffect(() => {
    if (!open) return;
    setOperation("add");
    setAmount("");
    setNotes("");
    op.clearError();
  }, [open, user.id]);

  if (!open) return null;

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
        const check = validateMoneyMicros(amount, {required: true, allowZero: operation === "set", minMicros: operation === "set" ? 0 : 1, maxMicros: MAX_BALANCE_MICROS});
        if (check.error || check.micros === null) {
          throw new Error(check.error || (operation === "set" ? "请输入 0 到 1,000,000 之间的金额（最多 6 位小数）。" : "请输入大于 0 且不超过 1,000,000 的金额（最多 6 位小数）。"));
        }
        const balanceMicros = check.micros;
        if (operation === "subtract" && user.balance_micros != null && balanceMicros > user.balance_micros) {
          throw new Error(`扣减金额超过当前余额（${moneyMicros(user.balance_micros)}），余额不能扣成负数。`);
        }
        await api(
          withSiteKey(`/admin/users/${user.id}/balance`, siteKey),
          userRow,
          "POST",
          {
            operation,
            balance_micros: balanceMicros,
            ...(notes.trim() ? {notes: notes.trim()} : {}),
            ...(totp.trim() ? {totp: totp.trim()} : {}),
          },
        );
        toast("余额已调整");
        onDone();
        onClose();
      })}
    >
      <FormGrid>
        <Field label="调整方式" name="operation">
          <Select name="operation" value={operation} onChange={e => setOperation(e.target.value as "add" | "subtract" | "set")}>
            <option value="add">增加余额</option>
            <option value="subtract">扣减余额</option>
            <option value="set">设置为指定金额</option>
          </Select>
        </Field>
        <Field label="金额（USD）" name="balance_micros">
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
      </FormGrid>
      <Field label="备注（可选）" name="notes">
        <Input name="notes" maxLength={255} value={notes} onChange={e => setNotes(e.currentTarget.value)} placeholder="调账原因" />
      </Field>
    </StepUpDialog>
  );
}

export function UserEditDialog({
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
  const formID = useId();
  const op = useAction();
  const [username, setUsername] = useState(user.username);
  const [role, setRole] = useState(user.role || "user");
  const [status, setStatus] = useState(user.status || "active");
  const [concurrency, setConcurrency] = useState(String(user.concurrency));
  const [rpmLimit, setRpmLimit] = useState(String(user.rpm_limit));
  const [restrictPublic, setRestrictPublic] = useState(user.restrict_public_groups);
  const [notes, setNotes] = useState(user.notes);
  const [roleStepUpBody, setRoleStepUpBody] = useState<Record<string, unknown> | null>(null);

  useEffect(() => {
    if (!open) return;
    setUsername(user.username);
    setRole(user.role || "user");
    setStatus(user.status || "active");
    setConcurrency(String(user.concurrency));
    setRpmLimit(String(user.rpm_limit));
    setRestrictPublic(user.restrict_public_groups);
    setNotes(user.notes);
    setRoleStepUpBody(null);
    op.clearError();
  }, [open, user]);

  if (!open) return null;

  const submitBody = async (body: Record<string, unknown>) => {
    await api(withSiteKey(`/admin/users/${user.id}`, siteKey), userRow, "PUT", body);
    toast("用户资料已更新");
    setRoleStepUpBody(null);
    onDone();
    onClose();
  };

  const handleFormSubmit = () => {
    const parsedConc = Number(concurrency.trim());
    const parsedRpm = Number(rpmLimit.trim());
    if (!Number.isInteger(parsedConc) || parsedConc < 0 || parsedConc > 10000) {
      void op.run(async () => { throw new Error("并发上限须为 0–10000 的整数。"); });
      return;
    }
    if (!Number.isInteger(parsedRpm) || parsedRpm < 0 || parsedRpm > 100000) {
      void op.run(async () => { throw new Error("RPM 上限须为 0–100000 的整数。"); });
      return;
    }
    const body: Record<string, unknown> = {};
    if (username.trim() !== user.username) body.username = username.trim();
    if (notes !== user.notes) body.notes = notes;
    if (status !== user.status) body.status = status;
    if (restrictPublic !== user.restrict_public_groups) body.restrict_public_groups = restrictPublic;
    if (parsedConc !== user.concurrency) body.concurrency = parsedConc;
    if (parsedRpm !== user.rpm_limit) body.rpm_limit = parsedRpm;
    if (role !== user.role) {
      body.role = role;
      op.clearError();
      setRoleStepUpBody(body);
      return;
    }
    if (Object.keys(body).length === 0) {
      onClose();
      return;
    }
    void op.run(() => submitBody(body));
  };

  if (roleStepUpBody) {
    return (
      <StepUpDialog
        open
        title="确认修改用户角色"
        description={`将 ${user.email} 的角色调整为「${role === "admin" ? "管理员" : "普通用户"}」。`}
        actionLabel="确认保存"
        busy={op.busy}
        error={op.error}
        fieldErrors={op.fieldErrors}
        onClose={() => { setRoleStepUpBody(null); op.clearError(); }}
        onConfirm={({totp}) => void op.run(() => submitBody({
          ...roleStepUpBody,
          ...(totp.trim() ? {totp: totp.trim()} : {}),
        }))}
      />
    );
  }

  return (
    <Overlay
      open
      title="编辑用户资料"
      busy={op.busy}
      onClose={onClose}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={op.busy} onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} busy={op.busy}>保存</Button>
        </FormActions>
      }
    >
      <Form id={formID} busy={op.busy} onSubmit={handleFormSubmit}>
        <FormGrid>
          <Field label="用户名" name="username">
            <Input name="username" value={username} maxLength={120} onChange={e => setUsername(e.currentTarget.value)} />
          </Field>
          <Field label="角色" name="role">
            <Select name="role" value={role} onChange={e => setRole(e.target.value)}>
              <option value="user">普通用户</option>
              <option value="admin">管理员</option>
            </Select>
          </Field>
          <Field label="状态" name="status">
            <Select name="status" value={status} onChange={e => setStatus(e.target.value)}>
              <option value="active">正常</option>
              <option value="disabled">已停用</option>
            </Select>
          </Field>
          <Field label="并发上限" name="concurrency">
            <Input name="concurrency" type="number" min="0" max="10000" value={concurrency} onChange={e => setConcurrency(e.currentTarget.value)} />
          </Field>
          <Field label="RPM 上限" name="rpm_limit">
            <Input name="rpm_limit" type="number" min="0" max="100000" value={rpmLimit} onChange={e => setRpmLimit(e.currentTarget.value)} />
          </Field>
        </FormGrid>
        <Switch checked={restrictPublic} label="限制使用公开分组" onChange={setRestrictPublic} />
        <Field label="备注" name="notes">
          <Textarea name="notes" rows={3} maxLength={1000} value={notes} onChange={e => setNotes(e.currentTarget.value)} />
        </Field>
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}

export function UserGroupsDialog({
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
  const formID = useId();
  const op = useAction();
  const exclusiveInitial = user.allowed_group_items.filter(g => g.is_exclusive).map(g => g.id);
  const [privateIDs, setPrivateIDs] = useState<number[]>(exclusiveInitial);
  const [oldGroupID, setOldGroupID] = useState("");
  const [newGroupID, setNewGroupID] = useState("");

  useEffect(() => {
    if (!open) return;
    setPrivateIDs(user.allowed_group_items.filter(g => g.is_exclusive).map(g => g.id));
    setOldGroupID("");
    setNewGroupID("");
    op.clearError();
  }, [open, user]);

  if (!open) return null;

  const handleSavePrivate = () => void op.run(async () => {
    await api(
      withSiteKey(`/admin/users/${user.id}/private-groups`, siteKey),
      userRow,
      "PUT",
      {group_ids: privateIDs},
    );
    toast("专属分组已更新");
    onDone();
    onClose();
  });

  const handleReplaceGroup = () => void op.run(async () => {
    const oldId = Number(oldGroupID);
    const newId = Number(newGroupID);
    if (!Number.isInteger(oldId) || oldId < 1 || !Number.isInteger(newId) || newId < 1 || oldId === newId) {
      throw new Error("请选择不同的源分组与目标分组。");
    }
    const res = await api(
      withSiteKey(`/admin/users/${user.id}/replace-group`, siteKey),
      z.object({migrated_keys: z.number().int().nonnegative()}),
      "POST",
      {old_group_id: oldId, new_group_id: newId},
    );
    toast(`已迁移 ${res.migrated_keys} 个 API Key 的分组`);
    onDone();
    onClose();
  });

  return (
    <Overlay
      open
      title="管理分组与迁移"
      busy={op.busy}
      onClose={onClose}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={op.busy} onClick={onClose}>取消</Button>
          <Button type="submit" form={formID} busy={op.busy}>保存专属分组</Button>
        </FormActions>
      }
    >
      <Form id={formID} busy={op.busy} onSubmit={handleSavePrivate}>
        <Feedback>保存专属分组时会保留该用户已有的公开分组权限。</Feedback>
        <Field label="专属分组" name="private_groups">
          <MultiGroupSelect
            privateOnly
            siteKey={siteKey}
            endpoint="/admin/users/group-options"
            value={privateIDs}
            onChange={setPrivateIDs}
          />
        </Field>
        <div className="stack">
          <FormGrid>
            <Field label="批量替换 Key 分组：原分组" name="old_group_id">
              <GroupSelect siteKey={siteKey} endpoint="/admin/users/group-options" value={oldGroupID} placeholder="选择原分组" onChange={setOldGroupID} />
            </Field>
            <Field label="目标分组" name="new_group_id">
              <GroupSelect siteKey={siteKey} endpoint="/admin/users/group-options" value={newGroupID} placeholder="选择目标分组" onChange={setNewGroupID} />
            </Field>
          </FormGrid>
          <div>
            <Button
              size="sm"
              variant="outline"
              disabled={op.busy || !oldGroupID || !newGroupID || oldGroupID === newGroupID}
              onClick={handleReplaceGroup}
            >
              迁移 API Key 分组
            </Button>
          </div>
        </div>
        <ErrorLine value={op.error} />
      </Form>
    </Overlay>
  );
}

export function DeleteUserDialog({
  open,
  siteKey,
  user,
  onClose,
  onDeleted,
}: {
  open: boolean;
  siteKey: string;
  user: AdminUserDetail;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const op = useAction();
  if (!open) return null;

  return (
    <StepUpDialog
      open
      critical
      title="删除用户"
      description="删除后将经目标站点 Gate 调用官方接口移除该用户，请谨慎操作。"
      labels={[user.email, user.site_key]}
      actionLabel="删除"
      busy={op.busy}
      error={op.error}
      fieldErrors={op.fieldErrors}
      onClose={onClose}
      onConfirm={({totp}) => void op.run(async () => {
        const suffix = totp.trim() ? `&totp=${encodeURIComponent(totp.trim())}` : "";
        await api(`${withSiteKey(`/admin/users/${user.id}`, siteKey)}${suffix}`, empty, "DELETE");
        toast("用户已删除");
        onDeleted();
        onClose();
      })}
    />
  );
}

export function EditKeyPurposeDialog({
  target,
  onClose,
  onDone,
}: {
  target: FleetUserKey | null;
  onClose: () => void;
  onDone: () => void;
}) {
  const [purpose, setPurpose] = useState<FleetKeyPurpose>("user");
  const [downstreamName, setDownstreamName] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!target) return;
    setPurpose(target.purpose);
    setDownstreamName(target.downstream_name);
    setError("");
  }, [target]);

  if (!target) return null;

  const handleSave = async () => {
    setBusy(true);
    setError("");
    try {
      const payload: {purpose: FleetKeyPurpose; downstream_name?: string} = {purpose};
      if (purpose === "downstream" && downstreamName.trim()) {
        payload.downstream_name = downstreamName.trim();
      }
      await api(
        `/fleet/keys/${encodeURIComponent(target.site_key)}/${encodeURIComponent(target.key_id)}/purpose`,
        fleetKeyPurposeUpdateResponseSchema,
        "PUT",
        payload,
      );
      toast("Key 用途已更新");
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
      title={`设置 Key 用途 · ${target.name}`}
      busy={busy}
      onClose={onClose}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={busy} onClick={onClose}>取消</Button>
          <Button busy={busy} onClick={() => void handleSave()}>保存用途</Button>
        </FormActions>
      }
    >
      <Feedback>普通用户与下游对接计入收入，自用 Key 不计收入但计入账号成本。</Feedback>
      <Form busy={busy} onSubmit={() => void handleSave()}>
        <Field label="Key 用途" name="purpose">
          <Select name="purpose" value={purpose} onChange={e => setPurpose(e.target.value as FleetKeyPurpose)}>
            <option value="user">普通用户</option>
            <option value="downstream">下游对接</option>
            <option value="self">自用</option>
          </Select>
        </Field>
        {purpose === "downstream" && (
          <Field label="下游名称（可选）" name="downstream_name">
            <Input
              name="downstream_name"
              value={downstreamName}
              maxLength={120}
              onChange={e => setDownstreamName(e.currentTarget.value)}
              placeholder="例如：阿木工作室"
            />
          </Field>
        )}
        <ErrorLine value={error} />
      </Form>
    </Overlay>
  );
}
