import {useEffect, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {date, enumLabel, money} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {balanceHistoryRow, empty, userRow} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Badge, Button, ConfirmDialog, DetailHeader, DetailSkeleton, EmptyState, ErrorLine, GroupDialog,
  IdentityBadge, InlineStack, InsetGroup, InsetRow, MenuItem, MenuSeparator, MetricStrip, MoreActions,
  RemoteTable, Resource, Stack, Status, Tabs, WorkspaceContent, toast, useGroups, type TabItem,
} from "@/ui";
import {AffiliateUserPane} from "../affiliates";
import {AssignSubscriptionDialog} from "./user-dialogs";
import {UserAttributes} from "./user-attributes";
import {UserQuotas} from "./user-quotas";
import {UserRpmAndIdentityPanel} from "./user-rpm-identity";
import {GrantEditor, ReplaceUserGroup, UserChangeDialog, UserKeysPane, UserSubscriptionsPane} from "./user-panes";

type UserTabID = "subs" | "keys" | "balance" | "extras" | "affiliate";

const USER_TABS: readonly TabItem<UserTabID>[] = [
  {value: "subs", label: "订阅与专属分组"},
  {value: "keys", label: "API Key 代管"},
  {value: "balance", label: "余额与流水"},
  {value: "extras", label: "属性与发码授权"},
  {value: "affiliate", label: "推广返利"},
];

const balanceTypeLabels: Record<string, string> = {
  admin_balance: "后台调账",
  balance: "余额兑换",
  redeem: "兑换码充值",
  recharge: "在线充值",
  subscription: "订阅开通",
  refund: "退款",
  affiliate: "推广返利",
};

function resolveUserTab(tab: string | undefined, affiliateEnabled: boolean): UserTabID {
  if (tab === "keys" || tab === "balance" || tab === "extras") return tab;
  if (tab === "grant") return "extras";
  if (tab === "affiliate" && affiliateEnabled) return "affiliate";
  return "subs";
}

export function UserDetailWorkspace({
  userID,
  initialTab,
  affiliateEnabled = false,
  onBack,
}: {
  userID: number;
  initialTab?: string;
  affiliateEnabled?: boolean;
  onBack: () => void;
}) {
  const tabs = affiliateEnabled ? USER_TABS : USER_TABS.filter(tab => tab.value !== "affiliate");
  const [activeTab, setActiveTab] = useState<UserTabID>(() => resolveUserTab(initialTab, affiliateEnabled));
  const [revision, revise] = useState(0);
  const [task, setTask] = useState<"balance" | "limits" | "quotas" | "groups" | "replace-group" | "assign" | "profile" | "delete">();
  const detail = useResource(() => api(`/admin/users/${userID}`, userRow), `usr-standalone-${userID}`, true, revision);
  const groups = useGroups({revision});
  const op = useAction();

  useEffect(() => {
    setActiveTab(resolveUserTab(initialTab, affiliateEnabled));
  }, [initialTab, affiliateEnabled]);

  const switchTab = (next: UserTabID) => {
    setActiveTab(next);
    navigateTo("users", {inspect: userID, tab: next}, true);
  };

  const finish = (message: string) => {
    toast(message);
    setTask(undefined);
    revise(n => n + 1);
  };

  return (
    <WorkspaceContent>
      <Resource
        state={detail}
        fallback={<DetailSkeleton />}
        notFound={
          <EmptyState
            title="未找到该用户"
            action={<Button size="sm" variant="outline" onClick={onBack}>返回用户列表</Button>}
          />
        }
      >
        {usr => {
          const privateGroups = (groups?.value ?? []).filter(g => g.is_exclusive && usr.allowed_groups.includes(g.id));
          return (
            <Stack>
              <DetailHeader
                backLabel="返回用户列表"
                onBack={onBack}
                title={
                  <IdentityBadge
                    name={usr.email}
                    meta={[usr.username, `#${usr.id}`, usr.notes].filter(Boolean).join(" · ")}
                    tone={usr.role === "admin" ? "accent" : usr.status === "active" ? "ok" : "bad"}
                  />
                }
                badges={
                  <>
                    <Status value={usr.status} />
                    {usr.role === "admin" && <Badge variant="soft" tone="info">管理员</Badge>}
                    {usr.restrict_public_groups && <Badge variant="tag">仅限专属分组</Badge>}
                  </>
                }
                actions={
                  <InlineStack>
                    <Button size="sm" variant="outline" onClick={() => setTask("balance")}>调整余额</Button>
                    <Button size="sm" variant="outline" onClick={() => setTask("profile")}>编辑账号</Button>
                    <Button size="sm" onClick={() => setTask("assign")}>分配订阅</Button>
                    <MoreActions label="更多用户操作">
                      <MenuItem onSelect={() => setTask("limits")}>修改限流</MenuItem>
                      <MenuItem onSelect={() => setTask("quotas")}>平台配额</MenuItem>
                      <MenuItem onSelect={() => navigateTo("usage", {user: usr.id})}>查看用量</MenuItem>
                      {usr.role !== "admin" && (
                        <>
                          <MenuSeparator />
                          <MenuItem tone="bad" onSelect={() => { op.clearError(); setTask("delete"); }}>删除用户</MenuItem>
                        </>
                      )}
                    </MoreActions>
                  </InlineStack>
                }
              />

              <MetricStrip
                items={[
                  {
                    id: "balance",
                    label: "可用余额",
                    value: money(usr.balance),
                    onClick: () => setTask("balance"),
                  },
                  {
                    id: "concurrency",
                    label: "并发占用",
                    value: `${usr.current_concurrency} / ${usr.concurrency || "∞"}`,
                    onClick: () => setTask("limits"),
                  },
                  {
                    id: "rpm",
                    label: "RPM 上限",
                    value: usr.rpm_limit ? String(usr.rpm_limit) : "不限",
                    onClick: () => setTask("limits"),
                  },
                  {
                    id: "groups",
                    label: "私有分组",
                    value: privateGroups.length ? `${privateGroups.length} 个` : "未授权",
                    onClick: () => { op.clearError(); setTask("groups"); },
                  },
                ]}
              />

              <ErrorLine value={op.error} />

              <Tabs label="用户详情分页" value={activeTab} onChange={switchTab} items={tabs} />

              {activeTab === "subs" && (
                <Stack>
                  <InsetGroup title="专属分组授权">
                    <InsetRow label="已授权私有分组" onClick={() => { op.clearError(); setTask("groups"); }}>
                      {privateGroups.length
                        ? `${privateGroups.length} 个（${privateGroups.slice(0, 3).map(g => `${g.name} ×${g.rate_multiplier}`).join("、")}${privateGroups.length > 3 ? "…" : ""}）`
                        : "未授权"}
                    </InsetRow>
                    <InsetRow label="替换专属分组" onClick={() => setTask("replace-group")} />
                  </InsetGroup>
                  <UserSubscriptionsPane userID={usr.id} revision={revision} onChanged={finish} />
                </Stack>
              )}

              {activeTab === "keys" && (
                <UserKeysPane userID={usr.id} revision={revision} onChanged={finish} />
              )}

              {activeTab === "balance" && (
                <InsetGroup
                  title="余额流水"
                  actions={<Button size="xs" variant="outline" onClick={() => setTask("balance")}>调整余额</Button>}
                >
                  <RemoteTable
                    path={`/admin/users/${usr.id}/balance-history`}
                    schema={balanceHistoryRow}
                    revision={revision}
                    label="余额流水"
                    rowID={r => r.id}
                    empty={<EmptyState title="暂无余额流水记录" />}
                    columns={[
                      {id: "type", title: "类型", width: "status", render: r => <Badge variant="soft" tone="neutral">{balanceTypeLabels[r.type] ?? enumLabel(r.type)}</Badge>},
                      {id: "value", title: "金额", width: "number", align: "number", render: r => <strong className="weir-digits">{money(r.value)}</strong>},
                      {id: "status", title: "状态", width: "status", align: "center", render: r => <Status value={r.status} />},
                      {id: "notes", title: "备注", width: "primary", render: r => r.notes || "—"},
                      {id: "time", title: "时间", width: "time", render: r => <span className="code-mono text-fine">{date(r.used_at || r.created_at)}</span>},
                    ]}
                  />
                </InsetGroup>
              )}

              {activeTab === "extras" && (
                <Stack>
                  <UserRpmAndIdentityPanel userID={usr.id} revision={revision} />
                  <UserAttributes userID={usr.id} inline />
                  {usr.role !== "admin" && <GrantEditor user={usr.id} />}
                </Stack>
              )}

              {activeTab === "affiliate" && affiliateEnabled && (
                <AffiliateUserPane userId={usr.id} />
              )}

              {task === "groups" && (
                <GroupDialog
                  title="授权私有分组"
                  source={{privateOnly: true, revision}}
                  value={usr.allowed_groups}
                  multiple
                  allowEmpty
                  activeOnly
                  busy={op.busy}
                  error={op.error}
                  onClose={() => { op.clearError(); setTask(undefined); }}
                  onApply={ids => void op.run(async () => {
                    await api(`/admin/users/${usr.id}/private-groups`, userRow, "PUT", {group_ids: ids});
                    finish("私有分组已更新");
                  })}
                />
              )}
              {task === "replace-group" && (
                <ReplaceUserGroup user={usr} groups={groups?.value ?? []} onClose={() => { op.clearError(); setTask(undefined); }} onSaved={finish} />
              )}
              {task === "quotas" && <UserQuotas userID={usr.id} onClose={() => { op.clearError(); setTask(undefined); }} />}
              {task === "assign" && <AssignSubscriptionDialog open revision={revision} fixedUserID={usr.id} onClose={() => { op.clearError(); setTask(undefined); }} onSaved={() => finish("已开通订阅")} />}
              {(task === "balance" || task === "limits" || task === "profile") && (
                <UserChangeDialog task={task} usr={usr} onClose={() => { op.clearError(); setTask(undefined); }} onSaved={finish} />
              )}
              <ConfirmDialog
                open={task === "delete"}
                title="删除用户"
                description={`确定删除用户「${usr.email}」吗？`}
                confirm="删除用户"
                busy={op.busy}
                error={op.error}
                onClose={() => { op.clearError(); setTask(undefined); }}
                onConfirm={() => void op.run(async () => {
                  await api(`/admin/users/${usr.id}`, empty, "DELETE");
                  toast("用户已删除");
                  onBack();
                })}
              />
            </Stack>
          );
        }}
      </Resource>
    </WorkspaceContent>
  );
}
