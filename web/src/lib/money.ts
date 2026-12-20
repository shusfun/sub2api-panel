export const MICROS = 1_000_000;
export function fromMicros(value: number | null | undefined): number | null {
  return value === null || value === undefined ? null : value / MICROS;
}
export function formatMicros(value: number | null | undefined, digits = 2): string {
  const v = fromMicros(value);
  if (v === null) return "未知";
  const sign = v < 0 ? "-" : "";
  return `${sign}$${Math.abs(v).toLocaleString("en-US", {minimumFractionDigits: digits, maximumFractionDigits: digits})}`;
}
export function formatRateMicros(value: number | null | undefined): string {
  const v = fromMicros(value);
  return v === null ? "未知" : `×${Number(v.toFixed(4))}`;
}
