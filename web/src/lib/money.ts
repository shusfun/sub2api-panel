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

/**
 * Parse a decimal USD string (up to 6 fractional digits) into an exact safe integer
 * micro-unit count (1e-6) using BigInt arithmetic without floating-point rounding.
 * Rejects scientific notation, non-numeric input, >6 decimals, and unsafe integers.
 */
export function parseUsdToMicros(input: string, allowNegative = false): number | null {
  const trimmed = input.trim();
  if (!trimmed) return null;
  const pattern = allowNegative ? /^(-?)(\d+)(?:\.(\d{1,6}))?$/ : /^()(\d+)(?:\.(\d{1,6}))?$/;
  const match = pattern.exec(trimmed);
  if (!match) return null;
  const [, sign, wholeStr, fracStr = ""] = match;
  const scale = BigInt(MICROS);
  const whole = BigInt(wholeStr);
  const frac = BigInt(fracStr.padEnd(6, "0"));
  let micros = whole * scale + frac;
  if (sign === "-") {
    micros = -micros;
  }
  const maxSafe = BigInt(Number.MAX_SAFE_INTEGER);
  if (micros > maxSafe || micros < -maxSafe) return null;
  return Number(micros) === 0 ? 0 : Number(micros);
}

export function moneyPerMillion(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return "未知";
  return `${money(value * MICROS)} / 百万 Token`;
}

export function formatModelPricing(
  pricing: {
    input_price?: number | null;
    output_price?: number | null;
    per_request_price?: number | null;
  } | null | undefined,
): string {
  if (!pricing) return "按分组费率计费";
  if (pricing.per_request_price != null && Number.isFinite(pricing.per_request_price)) {
    return `${money(pricing.per_request_price)} / 次`;
  }
  const hasInput = pricing.input_price != null && Number.isFinite(pricing.input_price);
  const hasOutput = pricing.output_price != null && Number.isFinite(pricing.output_price);
  if (!hasInput && !hasOutput) return "按分组费率计费";
  return `输入 ${moneyPerMillion(pricing.input_price)} · 输出 ${moneyPerMillion(pricing.output_price)}`;
}

export function formatRateMicros(value: number | null | undefined): string {
  const v = fromMicros(value);
  return v === null ? "未知" : `×${Number(v.toFixed(4))}`;
}
