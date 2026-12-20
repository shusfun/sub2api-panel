import {money} from "@/lib/money";

export function isUsdCurrency(currency: string | null | undefined): boolean {
  return (currency ?? "").trim().toUpperCase() === "USD";
}

/**
 * Formats an official payment amount strictly under the single-USD display rule.
 * Official payment dashboard totals and order `pay_amount` are denominated in the
 * order's payment currency with no USD-equivalent field; non-USD values must never
 * be rendered with `$` and therefore display "未知".
 */
export function formatUsdPaymentAmount(amount: number, currency: string | null | undefined): string {
  return isUsdCurrency(currency) ? money(amount) : "未知";
}

export function formatUsdPaymentMap(amounts: Record<string, number>): string {
  const entries = Object.entries(amounts);
  if (entries.length === 0) return money(0);
  const parts: string[] = [];
  let hasUnknown = false;
  for (const [currency, value] of entries) {
    if (isUsdCurrency(currency)) {
      parts.push(money(value));
    } else {
      hasUnknown = true;
    }
  }
  if (hasUnknown) parts.push("未知");
  return parts.join(" · ");
}
