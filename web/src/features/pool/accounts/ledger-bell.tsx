import {useCallback, useEffect, useState} from "react";
import {z} from "zod";
import {api, describeError} from "@/lib/http";
import {account, empty, opsAlertEventSchema} from "@/schemas";
import {ledgerAlertList, ledgerUnreadCount, type LedgerAlert} from "@/schemas/ledger";
import {navigateTo} from "@/app/route";
import {NotificationBell, type NotificationItem} from "@/ui";
import {date} from "@/lib/format";

type OpsAlert = z.infer<typeof opsAlertEventSchema>;

const unreadRefreshMs = 61000;
const rawAccountFallbackRe = /^账号\s*#\d+$/;

function resolveSiteName(alert: LedgerAlert, names: Record<number, string>): string {
  const raw = (alert.account_name ?? "").trim();
  if (raw && !rawAccountFallbackRe.test(raw)) return raw;
  if (alert.account_id != null && names[alert.account_id]) return names[alert.account_id];
  return "";
}

function ledgerToItem(alert: LedgerAlert, names: Record<number, string>): NotificationItem {
  const siteName = resolveSiteName(alert, names);
  const title = siteName && !alert.title.includes(siteName) ? `${siteName} · ${alert.title}` : alert.title;
  const meta = ["账本", date(alert.opened_at), alert.status === "resolved" ? "已恢复" : ""].filter(Boolean).join(" · ");
  const tone = alert.kind === "multiplier_change"
    ? (alert.severity === "warn" ? "warn" : "neutral")
    : alert.severity === "bad" ? "bad" : alert.severity === "warn" ? "warn" : "neutral";
  return {
    id: `ledger:${alert.id}`,
    title,
    meta,
    tone,
    read: alert.read,
  };
}

function opsToItem(alert: OpsAlert): NotificationItem {
  const meta = ["运维监控", date(alert.fired_at), "触发中"].join(" · ");
  return {
    id: `ops:${alert.id}`,
    title: alert.title || "运维监控告警",
    meta,
    tone: alert.severity === "critical" ? "bad" : "warn",
    read: false,
  };
}

// 统一告警铃：汇总「运维触发中告警 + 上游账本告警」，未读数定时刷新，打开时拉列表。
export function LedgerAlertBell() {
  const [ledgerUnread, setLedgerUnread] = useState(0);
  const [opsFiring, setOpsFiring] = useState<OpsAlert[]>([]);
  const [alerts, setAlerts] = useState<LedgerAlert[]>([]);
  const [accountNames, setAccountNames] = useState<Record<number, string>>({});
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();

  const loadUnread = useCallback(async () => {
    const [ledgerRes, opsRes] = await Promise.allSettled([
      api("/admin/ledger/alerts/unread-count", ledgerUnreadCount),
      api("/admin/ops/alert-events?status=firing", z.array(opsAlertEventSchema)),
    ]);
    if (ledgerRes.status === "fulfilled") setLedgerUnread(ledgerRes.value.unread);
    if (opsRes.status === "fulfilled") setOpsFiring(opsRes.value);
  }, []);

  const loadList = useCallback(async () => {
    setLoading(true);
    try {
      const [ledgerRes, opsRes] = await Promise.allSettled([
        api("/admin/ledger/alerts", ledgerAlertList),
        api("/admin/ops/alert-events?status=firing", z.array(opsAlertEventSchema)),
      ]);
      if (ledgerRes.status === "fulfilled") {
        const list = ledgerRes.value.items ?? [];
        setAlerts(list);
        const missingIDs = [...new Set(
          list
            .filter(item => item.account_id != null && (!item.account_name?.trim() || rawAccountFallbackRe.test(item.account_name.trim())))
            .map(item => item.account_id as number),
        )];
        if (missingIDs.length > 0) {
          void Promise.allSettled(
            missingIDs.slice(0, 12).map(async id => ({id, name: (await api(`/admin/accounts/${id}`, account)).name})),
          ).then(results => {
            const next: Record<number, string> = {};
            for (const res of results) {
              if (res.status === "fulfilled" && res.value.name) next[res.value.id] = res.value.name;
            }
            if (Object.keys(next).length > 0) setAccountNames(prev => ({...prev, ...next}));
          });
        }
      }
      if (opsRes.status === "fulfilled") setOpsFiring(opsRes.value);
      if (ledgerRes.status === "rejected" && opsRes.status === "rejected") {
        setError(describeError(ledgerRes.reason));
      } else {
        setError(undefined);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadUnread();
    const timer = window.setInterval(() => { if (!document.hidden) void loadUnread(); }, unreadRefreshMs);
    return () => window.clearInterval(timer);
  }, [loadUnread]);

  useEffect(() => {
    if (open) void loadList();
  }, [open, loadList]);

  async function mutate(path: string) {
    try {
      await api(path, empty, "POST", {});
      setError(undefined);
    } catch (failure) {
      setError(describeError(failure));
    }
    await Promise.all([loadUnread(), loadList()]);
  }

  const combinedItems: NotificationItem[] = [
    ...opsFiring.map(opsToItem),
    ...alerts.map(item => ledgerToItem(item, accountNames)),
  ];

  return (
    <NotificationBell
      unread={ledgerUnread + opsFiring.length}
      items={combinedItems}
      loading={loading}
      error={error}
      onOpenChange={setOpen}
      onSelect={id => {
        if (id.startsWith("ops:")) {
          navigateTo("ops", {tab: "alerts"});
          return;
        }
        const rawID = id.replace(/^ledger:/, "");
        const target = alerts.find(item => String(item.id) === rawID);
        if (!target) return;
        if (!target.read) void mutate(`/admin/ledger/alerts/${target.id}/read`);
        if (target.account_id != null) navigateTo("accounts", {detail: target.account_id, tab: "ledger"});
      }}
      onRead={id => {
        if (id.startsWith("ledger:")) void mutate(`/admin/ledger/alerts/${id.replace(/^ledger:/, "")}/read`);
      }}
      onDismiss={id => {
        if (id.startsWith("ledger:")) void mutate(`/admin/ledger/alerts/${id.replace(/^ledger:/, "")}/dismiss`);
        else navigateTo("ops", {tab: "alerts"});
      }}
      onReadAll={() => void mutate("/admin/ledger/alerts/read-all")}
    />
  );
}
