// Pure user-ranking aggregation helper (zero React/DOM deps so Node tests import directly).

export type UsageRankMetric = "actual_cost_micros" | "total_tokens" | "requests";

export type UsageUserRankRow = {
  user_id: number;
  email: string;
  requests: number;
  total_tokens: number;
  actual_cost_micros: number;
};

export type UsageUserRankTotal = {
  requests: number;
  total_tokens: number;
  actual_cost_micros: number;
};

export type UsageUserSlice = {
  id: string;
  userID: number;
  name: string;
  value: number;
  requests: number;
  color: string;
};

export const OTHER_USERS_LABEL = "其他用户";

/**
 * Computes top-N user ranking slices plus the "其他用户" tail bucket.
 * When rankingTotal is provided (the authoritative aggregate across ALL users before
 * top-N truncation), the tail bucket equals total - sum(top N) so that
 * sum(top N) + other === total holds even when more than ranking.length users exist.
 */
export function buildUserRankingSlices(
  ranking: readonly UsageUserRankRow[],
  metric: UsageRankMetric,
  colors: readonly string[],
  axisColor: string,
  rankingTotal?: UsageUserRankTotal | null,
  topN = 6,
): UsageUserSlice[] {
  const ranked = [...ranking].sort((a, b) => b[metric] - a[metric] || a.user_id - b.user_id);
  const first = ranked.slice(0, topN);
  const colorIndex = new Map(
    [...ranking].sort((a, b) => a.user_id - b.user_id).map((row, index) => [row.user_id, index]),
  );

  const slices: UsageUserSlice[] = first.map(row => ({
    id: String(row.user_id),
    userID: row.user_id,
    name: row.email || "未知",
    value: row[metric],
    requests: row.requests,
    color: colors[(colorIndex.get(row.user_id) ?? 0) % colors.length],
  }));

  const topMetricSum = first.reduce((sum, row) => sum + row[metric], 0);
  const topRequestsSum = first.reduce((sum, row) => sum + row.requests, 0);

  const restValue = rankingTotal
    ? Math.max(0, rankingTotal[metric] - topMetricSum)
    : ranked.slice(topN).reduce((sum, row) => sum + row[metric], 0);
  const restRequests = rankingTotal
    ? Math.max(0, rankingTotal.requests - topRequestsSum)
    : ranked.slice(topN).reduce((sum, row) => sum + row.requests, 0);

  if (restValue > 0 || (rankingTotal && restRequests > 0)) {
    slices.push({
      id: "__other_users__",
      userID: 0,
      name: OTHER_USERS_LABEL,
      value: restValue,
      requests: restRequests,
      color: axisColor,
    });
  }

  return slices;
}
