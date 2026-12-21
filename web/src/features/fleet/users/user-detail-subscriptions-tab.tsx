import {useState} from "react";
import {Plus} from "lucide-react";
import {z} from "zod";
import {date, entityLabel, relativeUntil} from "@/lib/format";
import {api} from "@/lib/http";
import {moneyMicros} from "@/lib/money";
import {useAction, useResource} from "@/lib/requests";
import {empty} from "@/schemas/common";
import {adminSubscriptionRow, subscriptionProgressSchema} from "@/schemas/users";
import {AssignSubscriptionDialog, ExtendSubscription} from "@/features/users/subscriptions/subscription-dialogs";
import {
  Button,
  EmptyState,
  ErrorLine,
  InsetGroup,
  InsetRow,
  MenuItem,
  MeterBar,
  MoreActions,
  Overlay,
  PlanIdentity,
  RefreshButton,
  RemoteTable,
  Resource,
  RowActions,
  Stack,
  Status,
  StepUpDialog,
  Toolbar,
  toast,
  withSiteKey,
  type Column,
} from "@/ui";

type SubRow = z.infer<typeof adminSubscriptionRow>;

export function UserSubscriptionsTab({
  userId,
  siteKey,
  canWrite,
  revision,
  onChanged,
}: {
  userId: string;
  siteKey: string;
  canWrite: boolean;
  revision: number;
  onChanged: () => void;
}) {
  const action = useAction();
  const [assignOpen, setAssignOpen] = useState(false);
  const [renewing, setRenewing] = useState<SubRow>();
  const [progressTarget, setProgressTarget] = useState<SubRow>();
  const [deleting, setDeleting] = useState<SubRow>();
  const numericUserId = Number(userId);

  const rowAction = (path: string, message: string) => () => void action.run(async () => {
    await api(withSiteKey(path, siteKey), empty, "POST", {});
    toast(message);
    onChanged();
  });

  const columns: Column<SubRow>[] = [
    {id: "group", title: "订阅分组", width: "primary", grow: true, render: row => <PlanIdentity item={{id: row.group_id, name: entityLabel(row.group), platform: row.platform}} />},
    {
      id: "usage",
      title: "日 / 周 / 月消耗",
      width: "number",
      align: "number",
      render: row => `${moneyMicros(row.daily_usage_micros)} / ${moneyMicros(row.weekly_usage_micros)} / ${moneyMicros(row.monthly_usage_micros)}`,
    },
    {
      id: "exp",
      title: "到期时间",
      width: "time",
      render: row => {
        const rel = relativeUntil(row.expires_at);
        const full = date(row.expires_at);
        return <span className="code-mono text-fine" title={rel ? `${full} · ${rel}` : full}>{full}</span>;
      },
    },
    {id: "status", title: "状态", width: "status", align: "center", render: row => <Status value={row.status} />},
    {
      id: "actions",
      title: "操作",
      width: "action",
      align: "end",
      render: row => (
        <RowActions>
          <Button size="xs" variant="ghost" onClick={() => setProgressTarget(row)}>进度</Button>
          {canWrite && (
            <>
              {row.status === "active" ? (
                <Button size="xs" variant="outline" onClick={() => setRenewing(row)}>续期</Button>
              ) : (
                <Button size="xs" variant="outline" busy={action.busy} onClick={rowAction(`/admin/subscriptions/${row.id}/restore`, "已恢复该订阅")}>恢复</Button>
              )}
              <MoreActions label={`订阅更多操作（${entityLabel(row.group)}）`} busy={action.busy}>
                {row.status === "active" && (
                  <>
                    <MenuItem disabled={action.busy} onSelect={rowAction(`/admin/subscriptions/${row.id}/reset-quota`, "已清零订阅周期用量")}>清零周期用量</MenuItem>
                    <MenuItem tone="bad" disabled={action.busy} onSelect={rowAction(`/admin/subscriptions/${row.id}/revoke`, "已撤销该订阅")}>撤销订阅</MenuItem>
                  </>
                )}
                <MenuItem tone="bad" disabled={action.busy} onSelect={() => { action.clearError(); setDeleting(row); }}>删除订阅</MenuItem>
              </MoreActions>
            </>
          )}
        </RowActions>
      ),
    },
  ];

  const listPath = withSiteKey(`/admin/users/${userId}/subscriptions`, siteKey);

  return (
    <Stack>
      <Toolbar>
        <RefreshButton iconOnly size="default" variant="ghost" label="刷新订阅" onClick={onChanged} />
        {canWrite && <Button onClick={() => setAssignOpen(true)}><Plus aria-hidden />分配订阅</Button>}
      </Toolbar>
      <ErrorLine value={action.error} />
      <RemoteTable
        key={`${listPath}:${revision}`}
        path={listPath}
        schema={adminSubscriptionRow}
        columns={columns}
        rowID={row => row.id}
        label="用户订阅列表"
        revision={revision}
        empty={<EmptyState title="暂无订阅记录" action={canWrite ? <Button size="sm" variant="outline" onClick={() => setAssignOpen(true)}><Plus aria-hidden />分配订阅</Button> : undefined} />}
      />

      {canWrite && (
        <AssignSubscriptionDialog
          open={assignOpen}
          revision={revision}
          fixedUserID={Number.isSafeInteger(numericUserId) && numericUserId > 0 ? numericUserId : undefined}
          onClose={() => setAssignOpen(false)}
          onSaved={() => { setAssignOpen(false); toast("订阅已分配"); onChanged(); }}
        />
      )}
      {canWrite && renewing && (
        <ExtendSubscription
          id={renewing.id}
          onClose={() => setRenewing(undefined)}
          onSaved={() => { setRenewing(undefined); toast("订阅已续期"); onChanged(); }}
        />
      )}
      {progressTarget && (
        <UserSubscriptionProgressOverlay
          sub={progressTarget}
          siteKey={siteKey}
          onClose={() => setProgressTarget(undefined)}
        />
      )}
      {canWrite && deleting && (
        <StepUpDialog
          title="删除订阅"
          critical
          labels={[entityLabel(deleting.group)]}
          actionLabel="删除"
          busy={action.busy}
          error={action.error}
          fieldErrors={action.fieldErrors}
          onClose={() => { action.clearError(); setDeleting(undefined); }}
          onConfirm={({totp}) => void action.run(async () => {
            await api(withSiteKey(`/admin/subscriptions/${deleting.id}`, siteKey), empty, "DELETE", totp ? {totp} : undefined);
            setDeleting(undefined);
            toast("已删除该订阅");
            onChanged();
          })}
        />
      )}
    </Stack>
  );
}

function UserSubscriptionProgressOverlay({
  sub,
  siteKey,
  onClose,
}: {
  sub: SubRow;
  siteKey: string;
  onClose: () => void;
}) {
  const path = withSiteKey(`/admin/subscriptions/${sub.id}/progress`, siteKey);
  const state = useResource(() => api(path, subscriptionProgressSchema), path, true, 0);
  const windows = [
    ["daily", "日配额窗口"],
    ["weekly", "周配额窗口"],
    ["monthly", "月配额窗口"],
  ] as const;
  return (
    <Overlay open title={`订阅进度 · ${entityLabel(sub.group)}`} onClose={onClose}>
      <Resource state={state}>
        {prog => (
          <Stack>
            <InsetGroup title="订阅信息">
              <InsetRow label="订阅分组" hint={prog.group_name} />
              <InsetRow label="到期时间" hint={`${date(prog.expires_at)}（剩余 ${prog.expires_in_days} 天）`} />
            </InsetGroup>
            {windows.map(([key, label]) => {
              const win = prog[key];
              if (!win) return null;
              const pct = Math.max(0, Math.min(100, win.percentage));
              return (
                <InsetGroup key={key} title={label}>
                  <InsetRow
                    label={`${moneyMicros(win.used_micros)} / ${moneyMicros(win.limit_micros)}`}
                    hint={`剩余 ${moneyMicros(win.remaining_micros)} · 重置于 ${date(win.resets_at)}`}
                  >
                    <span className="code-mono text-fine weir-digits">{pct.toFixed(1)}%</span>
                  </InsetRow>
                  <div className="px-3 pb-3">
                    <MeterBar value={pct} label={`${label}使用率`} />
                  </div>
                </InsetGroup>
              );
            })}
          </Stack>
        )}
      </Resource>
    </Overlay>
  );
}
