import {useMemo, useState} from "react";
import {Badge, Button, ErrorLine, Feedback, Field, Form, FormActions, InlineStack, Input, InsetGroup, InsetRow, OtpInput, Overlay, toast} from "@/ui";
import {api} from "@/lib/http";
import {useAction} from "@/lib/requests";
import {
  fleetJobExecuteResponseSchema,
  fleetJobPlanResponseSchema,
  type FleetAccount,
  type FleetJobPlanResponse,
} from "@/schemas/fleet-supply";
import type {AccountBatchOperation} from "./accounts-view";
import {formatDiffValue} from "../shared";

const OP_META: Record<AccountBatchOperation, {title: string; description: string; confirmLabel: string}> = {
  account_test: {
    title: "批量测活",
    description: "对所选上游账号生成测活任务计划，逐站预览后提交各站 Gate 执行。",
    confirmLabel: "验证并开始测活",
  },
  account_sync_rate: {
    title: "批量同步倍率",
    description: "将所选账号的本地倍率对齐上游实际探测值，逐站预览差异后提交执行。",
    confirmLabel: "验证并同步倍率",
  },
  account_move_group: {
    title: "批量移到分组",
    description: "将所选账号移入指定分组，先生成逐站变更预览后再执行。",
    confirmLabel: "验证并移动分组",
  },
  account_disable: {
    title: "批量停用调度",
    description: "停用所选账号的调度流量，逐站预览后需二次验证确认。",
    confirmLabel: "验证并停用调度",
  },
};

export function SupplyBatchDialog({
  operation,
  accounts,
  onClose,
  onDone,
}: {
  operation: AccountBatchOperation | null;
  accounts: FleetAccount[];
  onClose: () => void;
  onDone: () => void;
}) {
  const action = useAction();
  const [groupName, setGroupName] = useState("");
  const [plan, setPlan] = useState<FleetJobPlanResponse | null>(null);
  const [totp, setTotp] = useState("");

  const uniqueSites = useMemo(() => {
    const seen = new Set<string>();
    const keys: string[] = [];
    for (const acc of accounts) {
      if (!seen.has(acc.site_key)) {
        seen.add(acc.site_key);
        keys.push(acc.site_key);
      }
    }
    return keys;
  }, [accounts]);

  if (!operation) return null;
  const meta = OP_META[operation];
  const needsGroup = operation === "account_move_group";

  const closeAll = () => {
    setPlan(null);
    setTotp("");
    setGroupName("");
    action.clearError();
    onClose();
  };

  const generatePlan = () => {
    void action.run(async () => {
      const params: Record<string, unknown> = {
        targets: accounts.map(acc => ({site_key: acc.site_key, account_id: acc.account_id})),
      };
      if (needsGroup) {
        const trimmed = groupName.trim();
        if (!trimmed) throw new Error("请填写目标分组名称。");
        params.group_name = trimmed;
      }
      const nextPlan = await api("/fleet/jobs/plan", fleetJobPlanResponseSchema, "POST", {
        operation,
        params,
        sites: uniqueSites,
      });
      setPlan(nextPlan);
    });
  };

  const executePlan = () => {
    if (!plan) return;
    void action.run(async () => {
      const result = await api(
        `/fleet/jobs/${encodeURIComponent(plan.plan_id)}/execute`,
        fleetJobExecuteResponseSchema,
        "POST",
        {totp: totp.trim()},
      );
      toast(`批量任务已创建（${result.job_id}），正在由各站 Gate 分批执行`);
      setPlan(null);
      setTotp("");
      setGroupName("");
      onDone();
      onClose();
    });
  };

  return (
    <Overlay
      open
      title={meta.title}
      busy={action.busy}
      onClose={closeAll}
      footer={
        <FormActions>
          <Button variant="ghost" disabled={action.busy} onClick={closeAll}>取消</Button>
          {!plan ? (
            <Button
              busy={action.busy}
              disabled={needsGroup && !groupName.trim()}
              onClick={generatePlan}
            >
              生成变更预览
            </Button>
          ) : (
            <Button
              busy={action.busy}
              disabled={!/^\d{6}$/.test(totp.trim())}
              onClick={executePlan}
            >
              {meta.confirmLabel}
            </Button>
          )}
        </FormActions>
      }
    >
      <Feedback>{meta.description}</Feedback>
      <InsetGroup title="已选目标">
        <InsetRow label={`共 ${accounts.length} 个账号`}>
          <Badge variant="soft" tone="info">{uniqueSites.length} 个站点</Badge>
        </InsetRow>
      </InsetGroup>

      {!plan ? (
        needsGroup && (
          <Form busy={action.busy} errors={action.fieldErrors} onSubmit={generatePlan}>
            <Field label="目标分组名称" name="group_name" hint="将所选账号移动到该分组，不存在的站点将在预览中跳过。">
              <Input
                name="group_name"
                value={groupName}
                onChange={e => setGroupName(e.currentTarget.value)}
                placeholder="例如：GPT-Default"
                required
              />
            </Field>
          </Form>
        )
      ) : (
        <div className="stack">
          <InsetGroup title="逐站变更预览">
            {plan.items.map(item => (
              <InsetRow
                key={item.site_key}
                label={item.site_name}
                hint={item.skip_reason ? `跳过：${item.skip_reason}` : item.changes.length ? undefined : "无变化"}
                vertical={item.changes.length > 0}
              >
                {item.skip_reason ? (
                  <Badge variant="soft" tone="warn">跳过</Badge>
                ) : item.changes.length > 0 ? (
                  <div className="stack">
                    {item.changes.map((chg, idx) => (
                      <InlineStack key={`${chg.field}-${idx}`} density="compact" wrap>
                        <span className="font-medium">{chg.field}</span>
                        <span className="muted code-mono">{formatDiffValue(chg.from)}</span>
                        <span className="muted">→</span>
                        <span className="code-mono">{formatDiffValue(chg.to)}</span>
                      </InlineStack>
                    ))}
                  </div>
                ) : (
                  <Badge variant="tag">无变化</Badge>
                )}
              </InsetRow>
            ))}
          </InsetGroup>

          <Form busy={action.busy} errors={action.fieldErrors} onSubmit={executePlan}>
            <Field label="验证器 6 位动态码" name="totp">
              <OtpInput
                name="totp"
                autoFocus
                value={totp}
                onChange={e => setTotp(e.currentTarget.value)}
                required
              />
            </Field>
          </Form>
        </div>
      )}

      <ErrorLine value={action.error} />
    </Overlay>
  );
}
