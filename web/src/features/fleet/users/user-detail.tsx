import {useState} from "react";
import {z} from "zod";
import {usePageAccess} from "@/app/page-access";
import {canActionAt} from "@/app/page-permissions";
import {AffiliateUserPane} from "@/features/users/affiliates/affiliate-user-pane";
import {api} from "@/lib/http";
import {useAction, useResource} from "@/lib/requests";
import type {SessionInfo} from "@/schemas/auth";
import {adminUserDetailSchema, type AdminUserDetail} from "@/schemas/users";
import {
  Badge,
  Button,
  DetailSkeleton,
  EmptyState,
  ErrorLine,
  InlineStack,
  RefreshButton,
  Resource,
  StageHeader,
  Status,
  Tabs,
  WorkspaceStage,
  toast,
  withSiteKey,
  type TabItem,
} from "@/ui";
import {
  DeleteUserDialog,
  UserBalanceDialog,
  UserEditDialog,
  UserGroupsDialog,
} from "./user-detail-dialogs";
import {UserKeysTab, UserOverviewTab, UserUsageTab} from "./user-detail-tabs";
import {UserSubscriptionsTab} from "./user-detail-subscriptions-tab";

export type UserDetailTab = "overview" | "keys" | "usage" | "subscriptions" | "affiliate";

const VALID_TABS = new Set<UserDetailTab>(["overview", "keys", "usage", "subscriptions", "affiliate"]);

function parseTab(raw?: string | null): UserDetailTab {
  if (raw && VALID_TABS.has(raw as UserDetailTab)) return raw as UserDetailTab;
  return "overview";
}

function userStatusView(status: string): {value: string; label: string} {
  if (status === "active" || status === "ok" || status === "enabled") return {value: "ok", label: "正常"};
  if (status === "disabled" || status === "inactive" || status === "off") return {value: "disabled", label: "已停用"};
  if (status === "banned" || status === "error") return {value: "error", label: "已封禁"};
  return {value: status || "unknown", label: status || "未知"};
}

export function UserDetailPage({
  session,
  siteKey,
  userId,
  tab,
  onBack,
  onTabChange,
}: {
  session?: SessionInfo | null;
  siteKey: string;
  userId: string;
  tab?: string;
  onBack: () => void;
  onTabChange: (next: UserDetailTab) => void;
}) {
  const access = usePageAccess("users", siteKey);
  const canWrite = access.can("write");
  const canEditPurpose = canActionAt(session, "pool.write", siteKey);
  const activeTab = parseTab(tab);
  const [revision, setRevision] = useState(0);
  const [balanceOpen, setBalanceOpen] = useState(false);
  const [editOpen, setEditOpen] = useState(false);
  const [groupsOpen, setGroupsOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const quickOp = useAction();

  const ready = Boolean(siteKey && userId);
  const detailPath = withSiteKey(`/admin/users/${encodeURIComponent(userId)}`, siteKey);
  const detailState = useResource(
    () => api(detailPath, adminUserDetailSchema),
    detailPath,
    ready,
    revision,
  );

  if (!ready) {
    return (
      <WorkspaceStage>
        <EmptyState title="未指定用户" description="请从用户列表点击具体用户进入详情页。" />
      </WorkspaceStage>
    );
  }

  const refresh = () => setRevision(v => v + 1);

  const toggleStatus = (detail: AdminUserDetail) => void quickOp.run(async () => {
    const nextStatus = detail.status === "active" ? "disabled" : "active";
    await api(
      withSiteKey(`/admin/users/${detail.id}`, siteKey),
      z.object({}).passthrough(),
      "PUT",
      {status: nextStatus},
    );
    toast(nextStatus === "active" ? "用户已启用" : "用户已停用");
    refresh();
  });

  const tabItems: TabItem<UserDetailTab>[] = [
    {value: "overview", label: "概览"},
    {value: "keys", label: "API Key"},
    {value: "usage", label: "近期用量"},
    {value: "subscriptions", label: "订阅"},
    {value: "affiliate", label: "返利关系"},
  ];

  const numericUserId = Number(userId);

  return (
    <Resource state={detailState} fallback={<DetailSkeleton />}>
      {detail => {
        const st = userStatusView(detail.status);
        return (
          <div className="flex flex-col flex-1 min-h-0">
            <StageHeader
              title={detail.email}
              leading={
                <InlineStack density="compact">
                  <Button size="xs" variant="ghost" onClick={onBack}>用户</Button>
                  <span className="muted">/</span>
                </InlineStack>
              }
              meta={
                <InlineStack density="compact">
                  <Badge variant="secondary">{detail.site_key}</Badge>
                  {detail.role === "admin" && <Badge variant="soft" tone="info">管理员</Badge>}
                  <Status value={st.value} label={st.label} />
                </InlineStack>
              }
              actions={
                <>
                  <RefreshButton busy={Boolean(detailState?.loading) || quickOp.busy} onClick={refresh} />
                  {canWrite && (
                    <>
                      <Button size="sm" variant="outline" disabled={quickOp.busy} onClick={() => setBalanceOpen(true)}>
                        调余额
                      </Button>
                      <Button size="sm" variant="outline" busy={quickOp.busy} onClick={() => toggleStatus(detail)}>
                        {detail.status === "active" ? "停用" : "启用"}
                      </Button>
                      <Button size="sm" variant="outline" disabled={quickOp.busy} onClick={() => setEditOpen(true)}>
                        编辑资料
                      </Button>
                      <Button size="sm" variant="outline" disabled={quickOp.busy} onClick={() => setGroupsOpen(true)}>
                        管理分组
                      </Button>
                      <Button size="sm" variant="destructive" disabled={quickOp.busy} onClick={() => setDeleteOpen(true)}>
                        删除
                      </Button>
                    </>
                  )}
                </>
              }
            />

            <WorkspaceStage>
              <ErrorLine value={quickOp.error} />
              <Tabs
                label="用户详情标签页"
                value={activeTab}
                items={tabItems}
                onChange={onTabChange}
              />

              <div hidden={activeTab !== "overview"}>
                <UserOverviewTab
                  detail={detail}
                  siteKey={siteKey}
                  revision={revision}
                  canWrite={canWrite}
                  onOpenGroups={() => setGroupsOpen(true)}
                />
              </div>

              {activeTab === "keys" && (
                <UserKeysTab
                  userId={userId}
                  siteKey={siteKey}
                  canWrite={canWrite}
                  canEditPurpose={canEditPurpose}
                  revision={revision}
                  onChanged={refresh}
                />
              )}

              {activeTab === "usage" && (
                <UserUsageTab
                  userId={userId}
                  siteKey={siteKey}
                  revision={revision}
                />
              )}

              {activeTab === "subscriptions" && (
                <UserSubscriptionsTab
                  userId={userId}
                  siteKey={siteKey}
                  canWrite={canWrite}
                  revision={revision}
                  onChanged={refresh}
                />
              )}

              {activeTab === "affiliate" && Number.isSafeInteger(numericUserId) && numericUserId > 0 && (
                <AffiliateUserPane userId={numericUserId} canWrite={canWrite} />
              )}
            </WorkspaceStage>

            {canWrite && (
              <>
                <UserBalanceDialog
                  open={balanceOpen}
                  siteKey={siteKey}
                  user={detail}
                  onClose={() => setBalanceOpen(false)}
                  onDone={refresh}
                />
                <UserEditDialog
                  open={editOpen}
                  siteKey={siteKey}
                  user={detail}
                  onClose={() => setEditOpen(false)}
                  onDone={refresh}
                />
                <UserGroupsDialog
                  open={groupsOpen}
                  siteKey={siteKey}
                  user={detail}
                  onClose={() => setGroupsOpen(false)}
                  onDone={refresh}
                />
                <DeleteUserDialog
                  open={deleteOpen}
                  siteKey={siteKey}
                  user={detail}
                  onClose={() => setDeleteOpen(false)}
                  onDeleted={onBack}
                />
              </>
            )}
          </div>
        );
      }}
    </Resource>
  );
}
