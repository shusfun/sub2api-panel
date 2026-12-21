import type {StandaloneConfig, StandaloneSessionInfo} from "@/schemas";
import type {UserAnnouncement} from "@/schemas/user";
import {navigatePath, STANDALONE_USER_PATHS, type StandaloneRouteMatch} from "@/app/route";
import {Button, EmptyState, WorkspaceContent} from "@/ui";
import {ModelPlazaContent} from "@/features/standalone/public";
import {StandaloneUserAvailableChannelsPage} from "./available-channels-page";
import {StandaloneUserDashboardPage} from "./dashboard-page";
import {StandaloneUserKeysPage} from "./keys-page";
import {StandaloneUserMCPPage} from "./mcp-page";
import {checkUserRouteAccess} from "./logic";
import {StandaloneUserProfilePage} from "./profile-page";
import {StandaloneUserRedeemPage} from "./redeem-page";
import {StandaloneUserSubscriptionsPage} from "./subscriptions-page";
import {StandaloneUserUsagePage} from "./usage-page";

export {AnnouncementsControl, AnnouncementsDrawer, useUserAnnouncements} from "./announcements";
export {buildImplementedStandaloneUserNav} from "./logic";

export function StandaloneUserRouter({
  config,
  session,
  route,
  announcements,
  onOpenAnnouncements,
}: {
  config: StandaloneConfig;
  session: StandaloneSessionInfo;
  route: StandaloneRouteMatch;
  announcements: readonly UserAnnouncement[];
  onOpenAnnouncements: () => void;
}) {
  const access = checkUserRouteAccess(route.page, config);
  if (access !== "render") {
    return (
      <WorkspaceContent>
        <EmptyState
          title="当前站点暂未开放此功能"
          description="请从左侧导航选择其他已开放功能。"
          action={
            <Button onClick={() => navigatePath(STANDALONE_USER_PATHS.dashboard, true)}>
              返回仪表盘
            </Button>
          }
        />
      </WorkspaceContent>
    );
  }

  switch (route.page) {
    case "dashboard":
      return (
        <StandaloneUserDashboardPage
          config={config}
          session={session}
          announcements={announcements}
          onOpenAnnouncements={onOpenAnnouncements}
        />
      );
    case "keys":
      return <StandaloneUserKeysPage />;
    case "usage":
      return <StandaloneUserUsagePage />;
    case "redeem":
      return <StandaloneUserRedeemPage />;
    case "subscriptions":
      return <StandaloneUserSubscriptionsPage />;
    case "profile":
      return <StandaloneUserProfilePage />;
    case "available-channels":
      return <StandaloneUserAvailableChannelsPage />;
    case "mcp-settings":
      return <StandaloneUserMCPPage />;
    case "model-plaza":
      return <ModelPlazaContent config={config} session={session} embedded />;
    default:
      return (
        <WorkspaceContent>
          <EmptyState
            title="当前站点暂未开放此功能"
            description="请从左侧导航选择其他已开放功能。"
            action={
              <Button onClick={() => navigatePath(STANDALONE_USER_PATHS.dashboard, true)}>
                返回仪表盘
              </Button>
            }
          />
        </WorkspaceContent>
      );
  }
}
