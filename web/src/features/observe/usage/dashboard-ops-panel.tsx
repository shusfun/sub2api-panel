import {useId, useState} from "react";
import {api} from "@/lib/http";
import {count, entityLabel} from "@/lib/format";
import {moneyMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {dashboardBackfillResultSchema, dashboardUserBreakdownSchema} from "@/schemas";
import {
  Button,
  DataTable,
  DatePicker,
  EmptyState,
  EntityLink,
  ErrorLine,
  Field,
  Form,
  FormActions,
  FormGrid,
  FormSection,
  Panel,
  RefreshButton,
  Resource,
  Stack,
  StepUpDialog,
  rangeEndPresets,
  rangeStartPresets,
  toast,
  useSiteKey,
  withSiteKey,
  type Column,
} from "@/ui";
import type {z} from "zod";

type BreakdownRow = z.infer<typeof dashboardUserBreakdownSchema>["users"][number];

const breakdownCols: Column<BreakdownRow>[] = [
  {
    id: "user",
    title: "用户",
    width: "primary",
    render: row => <EntityLink kind="user" id={row.user_id} label={entityLabel(row.email)} />,
  },
  {id: "requests", title: "请求数", width: "number", align: "number", render: row => <span className="weir-digits">{count.format(row.requests)}</span>},
  {id: "tokens", title: "总 Token", width: "number", align: "number", render: row => <span className="weir-digits">{count.format(row.total_tokens)}</span>},
  {id: "cache", title: "缓存 Token", width: "number", align: "number", render: row => <span className="weir-digits">{count.format(row.cache_tokens)}</span>},
  {id: "actual_cost", title: "用户实扣", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.actual_cost_micros)}</span>},
  {id: "account_cost", title: "账号成本", width: "number", align: "number", render: row => <span className="weir-digits">{moneyMicros(row.account_cost_micros)}</span>},
];

export function DashboardOpsPanel({start, end}: {start: string; end: string}) {
  const siteKey = useSiteKey();
  const [revision, revise] = useState(0);
  const qs = new URLSearchParams({limit: "100"});
  if (start) qs.set("start_date", start);
  if (end) qs.set("end_date", end);
  const path = withSiteKey(`/admin/dashboard/user-breakdown?${qs.toString()}`, siteKey);
  const state = useResource(() => api(path, dashboardUserBreakdownSchema), path, true, revision);

  const formID = useId();
  const [pendingRange, setPendingRange] = useState<{start: string; end: string}>();
  const backfillOp = useAction();

  return (
    <Stack>
      <Panel
        title="单站用户用量拆解（官方实时聚合）"
        actions={<RefreshButton size="xs" variant="ghost" label="刷新明细" onClick={() => revise(v => v + 1)} />}
      >
        <Resource state={state}>
          {data => (
            <DataTable
              label="用户用量拆解"
              rows={data.users}
              rowID={r => r.user_id}
              columns={breakdownCols}
              empty={<EmptyState title="当前区间暂无用户用量记录" />}
            />
          )}
        </Resource>
      </Panel>

      <FormSection title="触发官方经营汇总异步回填">
        <Form
          id={formID}
          busy={backfillOp.busy}
          onSubmit={e => {
            const fd = new FormData(e.currentTarget);
            const sDay = String(fd.get("start_date") ?? "").trim();
            const eDay = String(fd.get("end_date") ?? "").trim();
            if (!sDay || !eDay || eDay < sDay) {
              toast("请选择合法的回填日期区间", "error");
              return;
            }
            backfillOp.clearError();
            setPendingRange({
              start: `${sDay}T00:00:00Z`,
              end: `${eDay}T23:59:59Z`,
            });
          }}
        >
          <FormGrid cols={2}>
            <Field label="开始日期 (UTC)"><DatePicker name="start_date" presets={rangeStartPresets} required /></Field>
            <Field label="结束日期 (UTC)"><DatePicker name="end_date" presets={rangeEndPresets} required /></Field>
          </FormGrid>
          <ErrorLine value={backfillOp.error} />
          <FormActions>
            <Button type="submit" size="sm" variant="outline" busy={backfillOp.busy}>触发汇总回填</Button>
          </FormActions>
        </Form>
      </FormSection>

      {pendingRange && (
        <StepUpDialog
          title="触发官方汇总回填"
          labels={[`开始：${pendingRange.start}`, `结束：${pendingRange.end}`]}
          actionLabel="触发回填"
          busy={backfillOp.busy}
          error={backfillOp.error}
          fieldErrors={backfillOp.fieldErrors}
          onClose={() => { backfillOp.clearError(); setPendingRange(undefined); }}
          onConfirm={({totp}) => void backfillOp.run(async () => {
            await api(
              withSiteKey("/admin/dashboard/aggregation/backfill", siteKey),
              dashboardBackfillResultSchema,
              "POST",
              {...pendingRange, ...(totp ? {totp} : {})},
            );
            setPendingRange(undefined);
            toast("已提交异步汇总回填任务");
          })}
        />
      )}
    </Stack>
  );
}
