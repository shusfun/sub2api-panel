/**
 * Compares two dotted numeric version strings (with optional leading "v"/"V").
 * Returns -1 if a < b, 0 if equal, 1 if a > b, or null if either is unparseable.
 */
export function compareVersions(a: string | null | undefined, b: string | null | undefined): -1 | 0 | 1 | null {
  const parse = (raw: string | null | undefined): number[] | null => {
    const trimmed = (raw ?? "").trim().replace(/^[vV]/, "").split("-")[0];
    if (!trimmed) return null;
    const parts = trimmed.split(".");
    if (!parts.length || parts.length > 4) return null;
    const nums: number[] = [];
    for (const part of parts) {
      if (!/^\d+$/.test(part)) return null;
      nums.push(Number(part));
    }
    return nums;
  };
  const left = parse(a);
  const right = parse(b);
  if (!left || !right) return null;
  const len = Math.max(left.length, right.length);
  for (let i = 0; i < len; i++) {
    const l = left[i] ?? 0;
    const r = right[i] ?? 0;
    if (l < r) return -1;
    if (l > r) return 1;
  }
  return 0;
}
