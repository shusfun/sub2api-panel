import {useEffect, useState} from "react";
import {z} from "zod";
import {api} from "@/lib/http";
import {date, money} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {balanceHistoryRow, empty, userRow} from "@/schemas";
import {navigateTo} from "@/app/route";
import {
  Badge, Button, ConfirmDialog, DetailHeader, DetailSkeleton, EmptyState, ErrorLine, GroupDialog,
  IdentityBadge, InlineStack, InsetGroup, InsetRow, RemoteTable, Resource, scrollElementIntoView, Status, toast, useGroups,
} from "@/ui";
import {AffiliateUserPane} from "../affiliates";
import {AssignSubscriptionDialog} from "./user-dialogs";
import {UserAttributes} from "./user-attributes";
import {UserQuotas} from "./user-quotas";
import {GrantEditor, ReplaceUserGroup, UserChangeDialog, UserKeysPane, UserSubscriptionsPane} from "./user-panes";

const USER_SECTIONS = [
  {id: "sec-user-subs", key: "subs", label: "订阅与专属分组"},
  {id: "sec-user-keys", key: "keys", label: "API Key 代管"},
  {id: "sec-user-balance", key: "balance", label: "余额与流水"},
  {id: "sec-user-extras", key: "extras", label: "属性与发码授权"},
  {id: "sec-user-affiliate", key: "affiliate", label: "推广返利"},
] as const;

type UserSectionID = (typeof USER_SECTIONS)[number]["id"];

function initialUserSection(tab?: string): UserSectionID {
  if (tab === "keys") return "sec-user-keys";
  if (tab === "balance") return "sec-user-balance";
  if (tab === "extras" || tab === "grant") return "sec-user-extras";
  if (tab === "affiliate") return "sec-user-affiliate";
  return "sec-user-subs";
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
  const sections = affiliateEnabled ? USER_SECTIONS : USER_SECTIONS.filter(sec => sec.id !== "sec-user-affiliate");
  const [activeSec, setActiveSec] = useState<UserSectionID>(() => {
    const target = initialUserSection(initialTab);
    return !affiliateEnabled && target === "sec-user-affiliate" ? "sec-user-subs" : target;
  });
  const [revision, revise] = useState(0);
  const [task, setTask] = useState<"balance" | "limits" | "quotas" | "groups" | "replace-group" | "assign" | "profile" | "delete">();
  const detail = useResource(() => api(`/admin/users/${userID}`, userRow), `usr-standalone-${userID}`, true, revision);
  const groups = useGroups({revision});
  const op = useAction();

  useEffect(() => {
    if (!initialTab || !detail?.value) return;
    const targetID = initialUserSection(initialTab);
    if (targetID === "sec-user-subs") return;
    setActiveSec(targetID);
    let raf2 = 0;
    const raf1 = requestAnimationFrame(() => {
      raf2 = requestAnimationFrame(() => {
        scrollElementIntoView(document.getElementById(targetID));
      });
    });
    return () => {
      cancelAnimationFrame(raf1);
      cancelAnimationFrame(raf2);
    };
  }, [initialTab, detail?.value?.id]);

  function jumpToSection(secID: UserSectionID) {
    setActiveSec(secID);
    scrollElementIntoView(document.getElementById(secID));
  }

  const finish = (message: string) => {
    toast(message);
    setTask(undefined);
    revise(n => n + 1);
  };

  return (
    <div className="workspace-section acct-detail-page">
      <Resource state={detail} fallback={<DetailSkeleton />}>
        {usr => {
          const privateGroups = (groups?.value ?? []).filter(g => g.is_exclusive && usr.allowed_groups.includes(g.id));
          return (
            <>
              <DetailHeader
                backLabel="返回用户列表"
                onBack={onBack}
                title={
                  <IdentityBadge
                    name={usr.email}
                    meta={usr.username ? `${usr.username} · #${usr.id}` : `用户 #${usr.id}`}
                    tone={usr.role === "admin" ? "accent" : usr.status === "active" ? "ok" : "bad"}
                  />
                }
                badges={
                  <>
                    <Status value={usr.status} />
                    {usr.role === "admin" && <Badge variant="soft" tone="info">管理员</Badge>}
                  </>
                }
                actions={
                  <InlineStack>
                    <Button size="sm" variant="outline" onClick={() => setTask("balance")}>调整余额</Button>
                    <Button size="sm" variant="outline" onClick={() => setTask("profile")}>编辑账号</Button>
                    <Button size="sm" onClick={() => setTask("assign")}>分配订阅</Button>
                  </InlineStack>
                }
              />

              <div className="acct-detail-shell">
                <nav className="acct-detail-nav" aria-label="用户详情目录">
                  {sections.map(sec => (
                    <Button
                      key={sec.id}
                      size="sm"
                      variant={activeSec === sec.id ? "secondary" : "ghost"}
                      className="acct-detail-nav-item"
                      onClick={() => jumpToSection(sec.id)}
                    >
                      {sec.label}
                    </Button>
                  ))}
                </nav>

                <div className="acct-detail-main">
                  <section id="sec-user-subs" className="acct-detail-section acct-detail-card">
                    <h3 className="acct-detail-sec-title">订阅与专属分组</h3>
                    <InsetGroup title="专属分组授权">
                      <InsetRow label="已授权私有分组" onClick={() => setTask("groups")}>
                        {privateGroups.length
                          ? `${privateGroups.length} 个（${privateGroups.slice(0, 3).map(g => `${g.name} ×${g.rate_multiplier}`).join("、")}${privateGroups.length > 3 ? "…" : ""}）`
                          : "未授权"}
                      </InsetRow>
                      <InsetRow label="替换专属分组" onClick={() => setTask("replace-group")} />
                    </InsetGroup>
                    <UserSubscriptionsPane userID={usr.id} revision={revision} onChanged={finish} />
                  </section>

                  <section id="sec-user-keys" className="acct-detail-section acct-detail-card">
                    <h3 className="acct-detail-sec-title">API Key 代管</h3>
                    <UserKeysPane userID={usr.id} revision={revision} onChanged={finish} />
                  </section>

                  <section id="sec-user-balance" className="acct-detail-section acct-detail-card">
                    <div className="form-section-head">
                      <h3 className="acct-detail-sec-title">余额与流水</h3>
                      <InlineStack>
                        <strong className="weir-digits">当前余额：{money(usr.balance)}</strong>
                        <Button size="xs" variant="outline" onClick={() => setTask("balance")}>调整余额</Button>
                      </InlineStack>
                    </div>
                    <RemoteTable
                      path={`/admin/users/${usr.id}/balance-history`}
                      schema={balanceHistoryRow}
                      revision={revision}
                      label="余额流水"
                      rowID={r => r.id}
                      empty={<EmptyState title="暂无余额流水记录" />}
                      columns={[
                        {id: "type", title: "类型", render: r => <Badge variant="soft" tone="neutral">{r.type}</Badge>},
                        {id: "value", title: "金额", align: "number", render: r => <strong className="weir-digits">{money(r.value)}</strong>},
                        {id: "status", title: "状态", align: "center", render: r => <Status value={r.status} />},
                        {id: "notes", title: "备注", render: r => r.notes || "—"},
                        {id: "time", title: "时间", render: r => <span className="code-mono text-fine">{date(r.used_at || r.created_at)}</span>},
                      ]}
                    />
                  </section>

                  <section id="sec-user-extras" className="acct-detail-section acct-detail-card">
                    <h3 className="acct-detail-sec-title">扩展属性与发码授权</h3>
                    <UserAttributes userID={usr.id} inline />
                    {usr.role !== "admin" && <GrantEditor user={usr.id} />}
                  </section>

                  {affiliateEnabled && (
                    <section id="sec-user-affiliate" className="acct-detail-section acct-detail-card">
                      <h3 className="acct-detail-sec-title">推广返利</h3>
                      <AffiliateUserPane userId={usr.id} />
                    </section>
                  )}
                </div>

                <aside className="acct-detail-aside" aria-label="用户概览与快捷操作">
                  <InsetGroup title="账号概览与限额">
                    <InsetRow label="登录邮箱">{usr.email}</InsetRow>
                    <InsetRow label="显示昵称">{usr.username || "—"}</InsetRow>
                    <InsetRow label="角色">{usr.role === "admin" ? "管理员" : "普通用户"}</InsetRow>
                    <InsetRow label="公开分组">{usr.restrict_public_groups ? "受限（仅专属）" : "允许访问"}</InsetRow>
                    <InsetRow label="可用余额" onClick={() => setTask("balance")}>
                      <strong className="weir-digits">{money(usr.balance)}</strong>
                    </InsetRow>
                    <InsetRow label="并发 / RPM" onClick={() => setTask("limits")}>
                      <span className="weir-digits">{usr.current_concurrency}/{usr.concurrency || "∞"} · {usr.rpm_limit || "不限"} RPM</span>
                    </InsetRow>
                    <InsetRow label="平台配额" onClick={() => setTask("quotas")} />
                    {usr.notes && <InsetRow label="备注">{usr.notes}</InsetRow>}
                  </InsetGroup>

                  <InsetGroup title="快捷维护">
                    <InsetRow label="配置与限额" vertical>
                      <InlineStack wrap>
                        <Button size="xs" variant="outline" onClick={() => setTask("limits")}>修改限流</Button>
                        <Button size="xs" variant="outline" onClick={() => setTask("quotas")}>平台配额</Button>
                        <Button size="xs" variant="outline" onClick={() => setTask("groups")}>私有分组</Button>
                      </InlineStack>
                    </InsetRow>
                    <InsetRow label="跨工作台">
                      <InlineStack>
                        <Button size="xs" variant="ghost" onClick={() => navigateTo("usage", {user: usr.id})}>查用量</Button>
                        <Button size="xs" variant="ghost" onClick={() => navigateTo("ops", {tab: "errors", user_id: usr.id})}>查报错</Button>
                      </InlineStack>
                    </InsetRow>
                  </InsetGroup>

                  {usr.role !== "admin" && (
                    <InsetGroup>
                      <InsetRow label="删除用户" tone="bad" onClick={() => setTask("delete")} />
                    </InsetGroup>
                  )}

                  <ErrorLine value={op.error} />
                </aside>
              </div>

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
                  onClose={() => setTask(undefined)}
                  onApply={ids => void op.run(async () => {
                    await api(`/admin/users/${usr.id}/private-groups`, userRow, "PUT", {group_ids: ids});
                    finish("私有分组已更新");
                  })}
                />
              )}
              {task === "replace-group" && (
                <ReplaceUserGroup user={usr} groups={groups?.value ?? []} onClose={() => setTask(undefined)} onSaved={finish} />
              )}
              {task === "quotas" && <UserQuotas userID={usr.id} onClose={() => setTask(undefined)} />}
              {task === "assign" && <AssignSubscriptionDialog open revision={revision} fixedUserID={usr.id} onClose={() => setTask(undefined)} onSaved={() => finish("已开通订阅")} />}
              {(task === "balance" || task === "limits" || task === "profile") && (
                <UserChangeDialog task={task} usr={usr} onClose={() => setTask(undefined)} onSaved={finish} />
              )}
              <ConfirmDialog
                open={task === "delete"}
                title="删除用户"
                description={`确定删除用户「${usr.email}」吗？`}
                confirm="删除用户"
                busy={op.busy}
                error={op.error}
                onClose={() => setTask(undefined)}
                onConfirm={() => void op.run(async () => {
                  await api(`/admin/users/${usr.id}`, empty, "DELETE");
                  toast("用户已删除");
                  onBack();
                })}
              />
            </>
          );
        }}
      </Resource>
    </div>
  );
}
