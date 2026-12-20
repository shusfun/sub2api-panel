export const MICROS = 1_000_000;

const standardUsdFormatter = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

const subCentUsdFormatter = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 6,
});

export function fromMicros(value: number | null | undefined): number | null {
  return value == null || !Number.isFinite(value) ? null : value / MICROS;
}

/**
 * Single USD "$" currency formatter across the entire panel.
 * - 0 -> "$0.00"
 * - |v| >= 0.01 -> 2 decimal places (en-US thousands separator, "$" prefix, "-" before "$")
 * - 0 < |v| < 0.01 -> 2..6 decimal places with trailing zeros trimmed
 * - null / undefined / non-finite -> "未知"
 */
export function money(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return "未知";
  if (value === 0) return "$0.00";
  const abs = Math.abs(value);
  if (abs >= 0.01) return standardUsdFormatter.format(value);
  const formatted = subCentUsdFormatter.format(abs);
  if (formatted === "$0.00") return "$0.00";
  return value < 0 ? `-${formatted}` : formatted;
}

export function moneyMicros(value: number | null | undefined): string {
  return money(fromMicros(value));
}

export function formatRateMicros(value: number | null | undefined): string {
  const v = fromMicros(value);
  return v === null ? "未知" : `×${Number(v.toFixed(4))}`;
}
