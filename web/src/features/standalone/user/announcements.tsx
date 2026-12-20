import {useCallback, useState} from "react";
import {Megaphone} from "lucide-react";
import {api} from "@/lib/http";
import {date} from "@/lib/format";
import {useAction, useResource} from "@/lib/requests";
import {
  userAnnouncementsListSchema,
  userMessageSchema,
  type UserAnnouncement,
} from "@/schemas/user";
import {
  Badge,
  Button,
  EmptyState,
  ErrorLine,
  InlineStack,
  Overlay,
  Resource,
  Stack,
  toast,
} from "@/ui";
import {countUnreadAnnouncements, formatUserError} from "./logic";

export function useUserAnnouncements(enabled = true, revision = 0) {
  const [localRev, setLocalRev] = useState(0);
  const state = useResource(
    () => api("/user/announcements", userAnnouncementsListSchema),
    "standalone-user-announcements",
    enabled,
    revision + localRev,
  );
  const refresh = useCallback(() => setLocalRev(v => v + 1), []);
  const items = state?.value?.items ?? [];
  const unreadCount = countUnreadAnnouncements(items);
  return {state, items, unreadCount, refresh};
}

export function AnnouncementsDrawer({
  open,
  onClose,
  items,
  loading,
  error,
  onRefresh,
}: {
  open: boolean;
  onClose: () => void;
  items: readonly UserAnnouncement[];
  loading: boolean;
  error?: string;
  onRefresh: () => void;
}) {
  const action = useAction();
  const [markingId, setMarkingId] = useState<string | null>(null);

  const markRead = (announcementId: string) => {
    setMarkingId(announcementId);
    void action.run(async () => {
      try {
        await api(
          `/user/announcements/${encodeURIComponent(announcementId)}/read`,
          userMessageSchema,
          "POST",
        );
        toast("已标记为已读", "success");
        onRefresh();
      } catch (err) {
        throw new Error(formatUserError(err));
      } finally {
        setMarkingId(null);
      }
    });
  };

  const unreadCount = countUnreadAnnouncements(items);

  return (
    <Overlay
      open={open}
      drawer
      title={unreadCount > 0 ? `站点公告（${unreadCount} 未读）` : "站点公告"}
      onClose={onClose}
      footer={<Button variant="outline" onClick={onClose}>关闭</Button>}
    >
      <Stack>
        <ErrorLine value={action.error} />
        <Resource state={{value: items, loading, error, stale: false}}>
          {rows => rows.length === 0 ? (
            <EmptyState title="暂无公告" description="当前站点没有发布可查看的公告。" />
          ) : (
            <Stack>
              {rows.map(item => {
                const isUnread = !item.read_at;
                return (
                  <section key={item.id} className="fleet-card fleet-card-pad" aria-label={item.title}>
                    <InlineStack density="compact" wrap>
                      <h3>{item.title}</h3>
                      {isUnread ? (
                        <Badge variant="soft" tone="info">未读</Badge>
                      ) : (
                        <Badge variant="soft" tone="neutral">已读</Badge>
                      )}
                      <span className="fleet-spacer" />
                      <span className="fleet-sec-hint">{date(item.created_at)}</span>
                    </InlineStack>
                    <p className="notice-reader-body">{item.content}</p>
                    {isUnread && (
                      <InlineStack density="compact">
                        <Button
                          variant="outline"
                          size="sm"
                          busy={action.busy && markingId === item.id}
                          disabled={action.busy && markingId !== item.id}
                          onClick={() => markRead(item.id)}
                        >
                          标记已读
                        </Button>
                      </InlineStack>
                    )}
                  </section>
                );
              })}
            </Stack>
          )}
        </Resource>
      </Stack>
    </Overlay>
  );
}

export function AnnouncementsControl({
  unreadCount,
  onOpen,
}: {
  unreadCount: number;
  onOpen: () => void;
}) {
  const label = unreadCount > 0 ? `站点公告，${unreadCount} 条未读` : "站点公告";
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-label={label}
      title={label}
      onClick={onOpen}
    >
      <Megaphone aria-hidden />
      <span>公告</span>
      {unreadCount > 0 && (
        <Badge variant="soft" tone="info">{unreadCount > 99 ? "99+" : unreadCount}</Badge>
      )}
    </Button>
  );
}
