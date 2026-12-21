import {moneyMicros} from "@/lib/money";

export function isUsdCurrency(currency: string | null | undefined): boolean {
  return (currency ?? "").trim().toUpperCase() === "USD";
}

/**
 * Formats an official payment amount (in integer micro-USD) strictly under the single-USD display rule.
 * Official payment dashboard totals and order `pay_amount_micros` are denominated in the
 * order's payment currency with no USD-equivalent field; non-USD values must never
 * be rendered with `$` and therefore display "未知".
 */
export function formatUsdPaymentAmount(amountMicros: number, currency: string | null | undefined): string {
  return isUsdCurrency(currency) ? moneyMicros(amountMicros) : "未知";
}

export function formatUsdPaymentMap(amountsMicros: Record<string, number>): string {
  const entries = Object.entries(amountsMicros);
  if (entries.length === 0) return moneyMicros(0);
  const parts: string[] = [];
  let hasUnknown = false;
  for (const [currency, value] of entries) {
    if (isUsdCurrency(currency)) {
      parts.push(moneyMicros(value));
    } else {
      hasUnknown = true;
    }
  }
  if (hasUnknown) parts.push("未知");
  return parts.join(" · ");
}
