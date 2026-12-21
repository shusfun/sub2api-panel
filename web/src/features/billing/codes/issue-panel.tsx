import {useCallback, useEffect, useId, useRef, useState} from "react";
import {RotateCw, Ticket} from "lucide-react";
import {z} from "zod";
import {ApiError, api} from "@/lib/http";
import {cents, date, entityLabel, enumLabel} from "@/lib/format";
import {MICROS, moneyMicros} from "@/lib/money";
import {useAction} from "@/lib/requests";
import {usePageAccess} from "@/app/page-access";
import {empty, issue as issueSchema} from "@/schemas";
import {
  Badge, Button, CopyButton, CopyValue, EmptyState, ErrorLine, Field, Form,
  Input, MoneyInput, Overlay, Panel, RemoteTable, Select, Status, StepUpDialog,
  Toolbar, toast, useSiteKey, validateMoneyMicros, withSiteKey, type Column,
} from "@/ui";
import {redeemBatchTypeLabels, type RedeemBatchType} from "./code-dialogs";

type IssueRow = z.infer<typeof issueSchema>;

const MAX_BALANCE_MICROS = 1_000_000 * MICROS;
const INFLIGHT_POLL_INTERVAL_MS = 5_000;
const INFLIGHT_POLL_MAX_TICKS = 60;

export function isIssueInFlight(row: Pick<IssueRow, "state" | "kind" | "bonus_micros" | "bonus_status">): boolean {
  if (row.state === "pending" || row.state === "unknown") return true;
  return row.kind === "invitation"
    && (row.bonus_micros ?? 0) > 0
    && (row.bonus_status === "inactive" || row.bonus_status === "pending");
}

const bonusStatusLabels: Record<string, {label: string; tone: "neutral" | "warn" | "ok" | "bad"}> = {
  inactive: {label: "未激活", tone: "neutral"},
  pending: {label: "待到账", tone: "warn"},
  credited: {label: "已到账", tone: "ok"},
  failed: {label: "失败", tone: "bad"},
};

export function IssuerAuditSection({
  revision,
  onChanged,
}: {
  revision: number;
  onChanged: () => void;
}) {
  const siteKey = useSiteKey();
  const access = usePageAccess("codes", siteKey);
  const canIssue = access.can("issue");
  const canAdminWrite = access.can("admin_write");
  const formID = useId();
  const [kind, setKind] = useState<"balance" | "invitation">("balance");
  const [value, setValue] = useState("10.00");
  const [batchType, setBatchType] = useState<RedeemBatchType | "">("");
  const [receivedValue, setReceivedValue] = useState("");
  const [bonusValue, setBonusValue] = useState("0");
  const [secret, setSecret] = useState("");
  const [resolving, setResolving] = useState<IssueRow>();
  const [resolveCode, setResolveCode] = useState("");
  const [resolveStepUpOpen, setResolveStepUpOpen] = useState(false);
  const [refundOpen, setRefundOpen] = useState(false);
  const [retryingBonus, setRetryingBonus] = useState<IssueRow>();
  const [hasInFlight, setHasInFlight] = useState(false);
  const [pollRevision, setPollRevision] = useState(0);
  const pollTicksRef = useRef(0);
  const pending = useRef<{id: string; input: string} | null>(null);
  const op = useAction();
  const reconcile = useAction();
  const refund = useAction();
  const retryBonus = useAction();

  useEffect(() => {
    pollTicksRef.current = 0;
  }, [revision]);

  const handleItemsLoaded = useCallback((rows: IssueRow[]) => {
    const nextInFlight = rows.some(isIssueInFlight);
    setHasInFlight(prev => {
      if (nextInFlight && !prev) pollTicksRef.current = 0;
      return nextInFlight;
    });
  }, []);

  useEffect(() => {
    if (!hasInFlight) return;
    let timer: ReturnType<typeof setInterval> | undefined;

    const clearTimer = () => {
      if (timer !== undefined) {
        clearInterval(timer);
        timer = undefined;
      }
    };

    const tick = () => {
      if (document.visibilityState !== "visible") return;
      if (pollTicksRef.current >= INFLIGHT_POLL_MAX_TICKS) {
        clearTimer();
        return;
      }
      pollTicksRef.current += 1;
      setPollRevision(v => v + 1);
    };

    const startTimer = () => {
      clearTimer();
      if (document.visibilityState !== "visible") return;
      if (pollTicksRef.current >= INFLIGHT_POLL_MAX_TICKS) return;
      timer = setInterval(tick, INFLIGHT_POLL_INTERVAL_MS);
    };

    const onVisibilityChange = () => {
      if (document.visibilityState === "visible") {
        tick();
        startTimer();
      } else {
        clearTimer();
      }
    };

    startTimer();
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      clearTimer();
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [hasInFlight, revision]);

  const isZeroReceivedBatch = batchType === "gift" || batchType === "compensation";

  const cols: Column<IssueRow>[] = [
    {id: "time", title: "时间", width: "time", render: r => <span className="code-mono">{date(r.created_at * 1000)}</span>},
    {
      id: "actor",
      title: "签发人",
      width: "primary",
      render: r => r.actor_id ? <span>{entityLabel(r.actor_name)}</span> : "—",
    },
    {
      id: "kind",
      title: "类型",
      width: "short",
      render: r => (
        <Badge variant="tag">
          {({balance: "余额码", admin_balance: "后台调账", invitation: "邀请码"}[r.kind]) ?? enumLabel(r.kind)}
        </Badge>
      ),
    },
    {
      id: "batch",
      title: "批次来源",
      width: "short",
      render: r => r.batch_type ? (
        <Badge variant="soft" tone="neutral">{redeemBatchTypeLabels[r.batch_type as RedeemBatchType] ?? enumLabel(r.batch_type)}</Badge>
      ) : "—",
    },
    {
      id: "amt",
      title: "面额 / 附带",
      width: "number",
      align: "number",
      render: r => r.kind === "invitation"
        ? (r.bonus_micros > 0 ? moneyMicros(r.bonus_micros) : "—")
        : moneyMicros(r.face_value_micros || r.amount_cents * 10_000),
    },
    {
      id: "received",
      title: "实收",
      width: "number",
      align: "number",
      render: r => r.kind === "balance" ? moneyMicros(r.unit_received_micros) : "—",
    },
    {
      id: "state",
      title: "状态",
      width: "status",
      align: "center",
      render: r => {
        if (r.kind === "invitation" && r.bonus_micros > 0 && r.bonus_status) {
          const meta = bonusStatusLabels[r.bonus_status] ?? {label: enumLabel(r.bonus_status), tone: "neutral" as const};
          return <Badge variant="soft" tone={meta.tone}>{meta.label}</Badge>;
        }
        return <Status value={r.state} />;
      },
    },
    {
      id: "code",
      title: "兑换码",
      width: "short",
      render: r => r.code_mask ? <code className="code-mono">{r.code_mask}</code> : "—",
    },
    {
      id: "act",
      title: "核对",
      width: "action",
      align: "end",
      render: r =>
        canAdminWrite && (r.state === "pending" || r.state === "unknown") ? (
          <Button size="xs" variant="outline" onClick={() => { reconcile.clearError(); setResolveCode(""); setResolving(r); }}>核对结果</Button>
        ) : canAdminWrite && r.kind === "invitation" && r.bonus_status === "failed" ? (
          <Button
            size="xs"
            variant="outline"
            busy={retryBonus.busy && retryingBonus?.operation_id === r.operation_id}
            onClick={() => { retryBonus.clearError(); setRetryingBonus(r); }}
          >
            <RotateCw aria-hidden />重试到账
          </Button>
        ) : r.request_id ? (
          <CopyButton value={r.request_id} label="复制请求编号" size="icon-xs" />
        ) : null,
    },
  ];

  return (
    <>
      {canIssue && (
        <Panel title="签发一张">
          <Form
            busy={op.busy}
            onSubmit={() => void op.run(async () => {
              setSecret("");
              let payload: Record<string, unknown>;
              let fp: string;
              if (kind === "balance") {
                if (!batchType) throw new Error("请选择批次类型");
                const amount = cents(value);
                const faceMicros = amount * 10_000;
                let recMicros = 0;
                if (!isZeroReceivedBatch) {
                  const check = validateMoneyMicros(receivedValue.trim(), {required: true, allowZero: true, minMicros: 0, maxMicros: faceMicros});
                  if (check.error || check.micros === null) {
                    throw new Error(check.error || "单张实收必须在 0 与面值之间");
                  }
                  recMicros = check.micros;
                }
                fp = `balance/${amount}/${batchType}/${recMicros}`;
                payload = {kind: "balance", amount_cents: amount, batch_type: batchType, unit_received_micros: recMicros};
              } else {
                const check = validateMoneyMicros(bonusValue.trim() || "0", {required: true, allowZero: true, minMicros: 0, maxMicros: MAX_BALANCE_MICROS});
                if (check.error || check.micros === null) {
                  throw new Error(check.error || "附带余额须为不小于 0 的金额");
                }
                fp = `invitation/${check.micros}`;
                payload = {kind: "invitation", amount_cents: 0, bonus_micros: check.micros};
              }
              const opID = pending.current?.input === fp ? pending.current.id : crypto.randomUUID();
              pending.current = {id: opID, input: fp};
              try {
                const res = await api(withSiteKey("/issues", siteKey), z.object({code: z.string()}), "POST", {operation_id: opID, ...payload});
                setSecret(res.code);
                pending.current = null;
              } catch (err) {
                if (err instanceof ApiError && ["issue_rejected", "grant_exhausted", "invalid_input", "not_allowed"].includes(err.code)) {
                  pending.current = null;
                }
                throw err;
              } finally {
                onChanged();
              }
            })}
          >
            <Toolbar>
              <Field label="码种">
                <Select value={kind} onChange={e => setKind(e.target.value as "balance" | "invitation")}>
                  <option value="balance">余额兑换码</option>
                  <option value="invitation">注册邀请码</option>
                </Select>
              </Field>
              {kind === "balance" ? (
                <>
                  <Field label="面额 ($)">
                    <MoneyInput name="amount" allowZero={false} minMicros={10_000} maxMicros={MAX_BALANCE_MICROS} value={value} onValueChange={setValue} required />
                  </Field>
                  <Field label="批次类型">
                    <Select
                      value={batchType}
                      required
                      onChange={e => {
                        const next = e.target.value as RedeemBatchType | "";
                        setBatchType(next);
                        if (next === "gift" || next === "compensation") setReceivedValue("0");
                      }}
                    >
                      <option value="">请选择…</option>
                      <option value="shop_sale">小铺售卖</option>
                      <option value="discount">折扣</option>
                      <option value="gift">赠送</option>
                      <option value="compensation">补偿</option>
                    </Select>
                  </Field>
                  <Field label="实收 ($)">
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
                </>
              ) : (
                <Field label="附带余额 ($)">
                  <MoneyInput name="bonus_micros" allowZero minMicros={0} maxMicros={MAX_BALANCE_MICROS} value={bonusValue} onValueChange={setBonusValue} />
                </Field>
              )}
              <Button type="submit" busy={op.busy}><Ticket aria-hidden />签发一张</Button>
            </Toolbar>
            <ErrorLine value={op.error || retryBonus.error} />
          </Form>
          {secret && <CopyValue label="新签发的码" value={secret} />}
        </Panel>
      )}

      <Panel title="发码记录" padded={false}>
        <RemoteTable
          path="/issues"
          schema={issueSchema}
          columns={cols}
          rowID={r => r.operation_id}
          label="发码记录"
          revision={revision + pollRevision}
          onItemsLoaded={handleItemsLoaded}
          empty={<EmptyState title="暂无发码记录" />}
        />
      </Panel>

      <Overlay
        open={!!resolving && !resolveStepUpOpen && !refundOpen}
        title="核对异常发码记录"
        onClose={() => setResolving(undefined)}
        busy={reconcile.busy}
        footer={
          <>
            <Button variant="outline" onClick={() => setResolving(undefined)}>取消</Button>
            <Button type="submit" form={formID} disabled={!resolveCode} busy={reconcile.busy}>确认已生成</Button>
            <Button variant="destructive" disabled={reconcile.busy} onClick={() => { refund.clearError(); setRefundOpen(true); }}>
              确认未生成并退额度
            </Button>
          </>
        }
      >
        {resolving && (
          <Form
            id={formID}
            busy={reconcile.busy}
            onSubmit={() => {
              reconcile.clearError();
              setResolveStepUpOpen(true);
            }}
          >
            {resolving.request_id && <CopyValue label="关联请求编号" value={resolving.request_id} />}
            <Field label="已确认生成的官方码 ID">
              <Input type="number" min="1" value={resolveCode} onChange={e => setResolveCode(e.target.value)} />
            </Field>
            <ErrorLine value={reconcile.error} />
          </Form>
        )}
      </Overlay>

      <StepUpDialog
        open={!!resolving && resolveStepUpOpen}
        title="确认已生成兑换码"
        description="核对确认后将把该发码记录标记为已签发。"
        actionLabel="确认已生成"
        busy={reconcile.busy}
        error={reconcile.error}
        onClose={() => setResolveStepUpOpen(false)}
        onConfirm={({totp}) => {
          if (!resolving) return;
          void reconcile.run(async () => {
            await api(`/admin/issues/${resolving.operation_id}/resolve`, empty, "POST", {
              code_id: Number(resolveCode),
              ...(totp ? {totp} : {}),
            });
            setResolveStepUpOpen(false);
            setResolving(undefined);
            onChanged();
          });
        }}
      />

      <StepUpDialog
        open={!!resolving && refundOpen}
        title="退回预扣发码额度"
        description="确认官方没有生成这张码后，预扣的额度会退回给签发人。"
        actionLabel="确认退回"
        busy={refund.busy}
        error={refund.error}
        onClose={() => setRefundOpen(false)}
        onConfirm={({totp}) => {
          if (!resolving) return;
          void refund.run(async () => {
            await api(`/admin/issues/${resolving.operation_id}/resolve`, empty, "POST", {
              code_id: null,
              ...(totp ? {totp} : {}),
            });
            setRefundOpen(false);
            setResolving(undefined);
            onChanged();
          });
        }}
      />

      <StepUpDialog
        open={!!retryingBonus}
        title="重试邀请附带余额到账"
        description={retryingBonus ? `将重试入账 ${moneyMicros(retryingBonus.bonus_micros)}。` : ""}
        actionLabel="重试到账"
        busy={retryBonus.busy}
        error={retryBonus.error}
        onClose={() => setRetryingBonus(undefined)}
        onConfirm={({totp}) => {
          if (!retryingBonus) return;
          void retryBonus.run(async () => {
            await api(`/admin/issues/${retryingBonus.operation_id}/retry-bonus`, z.object({bonus_status: z.string()}), "POST", totp ? {totp} : {});
            setRetryingBonus(undefined);
            toast("邀请附带余额已到账");
            onChanged();
          });
        }}
      />
    </>
  );
}
