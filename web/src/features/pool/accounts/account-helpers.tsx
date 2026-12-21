import {useEffect, useState} from "react";
import {type z} from "zod";
import {api} from "@/lib/http";
import {accountBalance, accountModelDriftSchema, accountQuota, accountQuotaBatch, type AccountModelDrift} from "@/schemas";
import {relativeUntil} from "@/lib/format";
import {type AccountRow} from "@/features/pool/shared";
import {useSiteKey, withSiteKey} from "@/ui";

export type AccountSort = "priority" | "today_cost" | "five_hours" | "week" | "last_used" | "activity";
export type QuotaInfo = z.infer<typeof accountQuota>;
export type BalanceInfo = z.infer<typeof accountBalance>;

export const sortOptions = [
  {value: "priority", label: "按优先级"},
  {value: "today_cost", label: "今日消耗高到低"},
  {value: "five_hours", label: "5h 水位高到低"},
  {value: "week", label: "7d 水位高到低"},
  {value: "last_used", label: "最近使用"},
  {value: "activity", label: "按活动排序"},
] as const;

export const balancePlatforms = new Set(["deepseek", "kimi"]);

export function sortAccounts(rows: AccountRow[], sort: AccountSort) {
  const list = [...rows];
  switch (sort) {
    case "activity":
      return list;
    case "today_cost":
      return list.sort((a, b) => (b.today_cost_micros ?? -1) - (a.today_cost_micros ?? -1) || a.id - b.id);
    case "five_hours":
      return list.sort((a, b) => (b.five_hours_used ?? -1) - (a.five_hours_used ?? -1));
    case "week":
      return list.sort((a, b) => (b.week_used ?? -1) - (a.week_used ?? -1));
    case "last_used":
      return list.sort((a, b) => (Date.parse(b.last_used_at ?? "") || 0) - (Date.parse(a.last_used_at ?? "") || 0));
    default:
      return list.sort((a, b) => a.priority - b.priority || a.id - b.id);
  }
}

export function concurrencyLabel(row: AccountRow) {
  return row.activity_known === false ? "活动未知" : String(row.current_concurrency) + "/" + (row.concurrency || "∞");
}

// 账号当前不能正常调度的原因与恢复时间；正常时返回 undefined。
export function accountProblem(row: AccountRow) {
  if (row.expires_at != null && row.expires_at * 1000 <= Date.now()) return {label: "已到期", tone: "bad", action: "edit"} as const;
  if (row.type === "apikey" && row.credentials_status.has_api_key === false) return {label: "缺少上游密钥", tone: "bad", action: "edit"} as const;
  if (row.proxy_fallback_origin_id) return {label: "代理已回退", tone: "warn", action: "revert-proxy-fallback"} as const;
  if (row.status === "error") return {label: "运行异常", tone: "bad", action: "recover"} as const;
  if (row.rate_limit_reset_at) return {label: "限流 " + relativeUntil(row.rate_limit_reset_at), tone: "warn", action: "clear-rate-limit"} as const;
  if (row.overload_until) return {label: "过载 " + relativeUntil(row.overload_until), tone: "warn", action: "recover"} as const;
  if (row.temp_unschedulable_until) return {label: "冷却 " + relativeUntil(row.temp_unschedulable_until), tone: "warn", action: "temp-unschedulable"} as const;
}

export function recoveryLabel(row: AccountRow) {
  const problem = accountProblem(row);
  return problem?.action === "edit" ? "查看详情" : problem?.action === "recover" ? "恢复" : "解除异常";
}

export function isQuotaCapable(row: AccountRow, quota?: QuotaInfo) {
  return (
    row.type === "oauth" ||
    row.type === "setup-token" ||
    row.five_hours_used !== null ||
    row.week_used !== null ||
    Boolean(quota?.five_hours || quota?.week || quota?.gemini_daily || quota?.sonnet_week)
  );
}

export function canRefreshBalance(row: AccountRow) {
  return row.type === "apikey" && balancePlatforms.has(row.platform);
}

export function hasModelDriftScope(row: AccountRow) {
  return Object.keys(row.model_mapping ?? {}).length > 0 || (row.extra?.model_allowlist?.length ?? 0) > 0;
}

function parseHttpUrl(raw?: string | null): URL | null {
  const text = (raw ?? "").trim();
  if (!text) return null;
  const candidate = text.split(/\s+/)[0];
  if (!/^https?:\/\//i.test(candidate)) return null;
  try {
    const parsed = new URL(candidate);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") return null;
    return parsed;
  } catch {
    return null;
  }
}

export function resolveAccountJumpURL(row: Pick<AccountRow, "name" | "base_url" | "console_url">): string | null {
  const custom = (row.console_url ?? "").trim();
  const baseParsed = parseHttpUrl(row.base_url);
  const nameParsed = parseHttpUrl(row.name);
  const origin = baseParsed?.origin ?? nameParsed?.origin ?? null;

  if (custom) {
    if (custom.startsWith("/")) {
      return origin ? `${origin}${custom}` : null;
    }
    const parsedCustom = parseHttpUrl(custom);
    return parsedCustom ? parsedCustom.toString() : null;
  }
  if (baseParsed) return `${baseParsed.origin}/`;
  if (nameParsed) return nameParsed.toString();
  return null;
}

export function useAccountTelemetry({rows, revision}: {rows: AccountRow[]; revision: number}) {
  const siteKey = useSiteKey();
  const [quotaMap, setQuotaMap] = useState<Record<number, QuotaInfo>>({});
  const [balanceMap, setBalanceMap] = useState<Record<number, BalanceInfo>>({});
  const [driftMap, setDriftMap] = useState<Record<number, AccountModelDrift>>({});

  // 当页含 OAuth 账号时批量预拉配额窗口，避免逐行 N+1 请求。
  useEffect(() => {
    const oauthIDs = rows.filter(r => r.type === "oauth" || r.type === "setup-token").map(r => r.id);
    if (oauthIDs.length === 0) return;
    let cancelled = false;
    void api(withSiteKey("/admin/accounts/quota/batch", siteKey), accountQuotaBatch, "POST", {account_ids: oauthIDs, force: false})
      .then(res => {
        if (cancelled) return;
        setQuotaMap(prev => {
          const next = {...prev};
          for (const [k, v] of Object.entries(res.quotas)) next[Number(k)] = v;
          return next;
        });
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [rows, revision]);

  // 仅对配置了模型映射或单号模型白名单的账号拉取漂移摘要。
  useEffect(() => {
    const targets = rows.filter(hasModelDriftScope).map(r => r.id);
    if (targets.length === 0) return;
    let cancelled = false;
    void Promise.allSettled(
      targets.map(async id => ({id, drift: await api(withSiteKey(`/admin/accounts/${id}/models/drift`, siteKey), accountModelDriftSchema)})),
    ).then(results => {
      if (cancelled) return;
      setDriftMap(prev => {
        const next = {...prev};
        for (const res of results) {
          if (res.status === "fulfilled") next[res.value.id] = res.value.drift;
        }
        return next;
      });
    });
    return () => {
      cancelled = true;
    };
  }, [rows, revision]);

  async function refreshRowTelemetry(row: AccountRow) {
    if (canRefreshBalance(row)) {
      const bal = await api(withSiteKey(`/admin/accounts/${row.id}/balance`, siteKey), accountBalance, "POST", {});
      setBalanceMap(prev => ({...prev, [row.id]: bal}));
    } else if (isQuotaCapable(row, quotaMap[row.id])) {
      const q = await api(withSiteKey(`/admin/accounts/${row.id}/quota?source=active`, siteKey), accountQuota);
      setQuotaMap(prev => ({...prev, [row.id]: q}));
    }
    if (hasModelDriftScope(row)) {
      const drift = await api(withSiteKey(`/admin/accounts/${row.id}/models/drift`, siteKey), accountModelDriftSchema);
      setDriftMap(prev => ({...prev, [row.id]: drift}));
    }
  }

  return {quotaMap, balanceMap, driftMap, refreshRowTelemetry};
}
