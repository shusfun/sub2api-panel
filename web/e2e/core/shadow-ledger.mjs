const HOUR_SECONDS = 3600;

/**
 * Mirror Go ledgerEffectiveMultiplier: latest non-null multiplier at or before bucketEnd,
 * falling back to the latest non-null multiplier in samples.
 * @param {Array<{ last_seen?: number, lastSeen?: number, multiplier?: number | null }>} [samples]
 * @param {number} [bucketEnd]
 * @returns {number | null}
 */
export function computeEffectiveMultiplier(samples = [], bucketEnd = Number.POSITIVE_INFINITY) {
  if (!Array.isArray(samples) || samples.length === 0) return null;
  for (let i = samples.length - 1; i >= 0; i -= 1) {
    const sample = samples[i];
    const lastSeen = sample?.last_seen ?? sample?.lastSeen ?? 0;
    if (lastSeen <= bucketEnd && sample?.multiplier != null) {
      return Number(sample.multiplier);
    }
  }
  for (let i = samples.length - 1; i >= 0; i -= 1) {
    if (samples[i]?.multiplier != null) {
      return Number(samples[i].multiplier);
    }
  }
  return null;
}

/**
 * Compute expected upstream cost USD with exact multiplier precedence:
 * sampleMultiplier (or samples at bucketEnd) -> localMultiplier -> 1.0.
 * @param {{
 *   rawCost: number,
 *   sampleMultiplier?: number | null,
 *   localMultiplier?: number | null,
 *   samples?: Array<{ last_seen?: number, lastSeen?: number, multiplier?: number | null }>,
 *   bucketEnd?: number,
 * }} params
 * @returns {number}
 */
export function computeExpectedCostUSD({
  rawCost,
  sampleMultiplier = null,
  localMultiplier = null,
  samples,
  bucketEnd = Number.POSITIVE_INFINITY,
}) {
  if (typeof rawCost !== "number" || !Number.isFinite(rawCost)) {
    throw new Error(`computeExpectedCostUSD: invalid rawCost ${rawCost}`);
  }
  let multiplier = sampleMultiplier != null ? Number(sampleMultiplier) : null;
  if (multiplier == null && Array.isArray(samples)) {
    multiplier = computeEffectiveMultiplier(samples, bucketEnd);
  }
  if (multiplier == null && localMultiplier != null) {
    multiplier = Number(localMultiplier);
  }
  if (multiplier == null) {
    multiplier = 1;
  }
  if (!Number.isFinite(multiplier)) {
    throw new Error(`computeExpectedCostUSD: invalid multiplier ${multiplier}`);
  }
  return rawCost * multiplier;
}

/**
 * Compute remaining balance runway hours; returns null when balance <= 0 or hourly spend rate <= 0.
 * @param {{ balanceUsd: number | null | undefined, actualHourlyUsd?: number | null, expectedHourlyUsd?: number | null }} params
 * @returns {number | null}
 */
export function computeRunwayHours({balanceUsd, actualHourlyUsd = null, expectedHourlyUsd = null}) {
  if (balanceUsd == null || !Number.isFinite(balanceUsd) || balanceUsd <= 0) {
    return null;
  }
  const rate = actualHourlyUsd != null ? Number(actualHourlyUsd) : Number(expectedHourlyUsd ?? 0);
  if (!Number.isFinite(rate) || rate <= 0) {
    return null;
  }
  return balanceUsd / rate;
}

/**
 * Independent mathematical oracle for /admin/billing/profit summary & breakdowns.
 * Mirrors internal/server/billing/ledger_profit.go.
 * @param {{
 *   usageRows: Array<{
 *     account_id?: number, accountId?: number,
 *     user_id?: number | null, userId?: number | null,
 *     actual_cost?: number, actualCost?: number,
 *     total_cost?: number, totalCost?: number,
 *     account_stats_cost?: number | null, accountStatsCost?: number | null,
 *     account_rate_multiplier?: number | null, accountRateMultiplier?: number | null,
 *     created_at?: string | number | Date, createdAt?: string | number | Date,
 *     bucket?: number,
 *   }>,
 *   ledgerHours?: Array<{ account_id?: number, accountId?: number, bucket: number | string, actual_cost_usd?: number | null, actualCostUsd?: number | null }> | Map<string, number | null>,
 *   excludedSelfUserIds?: number[],
 *   excludeSelf?: boolean,
 *   samplesByAccount?: Record<number, Array<{ last_seen?: number, lastSeen?: number, multiplier?: number | null }>>,
 * }} params
 */
export function computeNetProfitSummary({
  usageRows = [],
  ledgerHours = [],
  excludedSelfUserIds = [],
  excludeSelf = true,
  samplesByAccount = {},
}) {
  const excludedSet = new Set(excludedSelfUserIds.map(Number));
  const actualByBucket = normalizeLedgerHours(ledgerHours);

  const buckets = new Map();
  const latestLocalByAccount = new Map();

  for (const row of usageRows) {
    const accountId = Number(row.account_id ?? row.accountId ?? 0);
    const userId = Number(row.user_id ?? row.userId ?? 0);
    const bucket = resolveHourBucket(row);
    const revenue = Number(row.actual_cost ?? row.actualCost ?? 0);
    const statsCost = row.account_stats_cost ?? row.accountStatsCost;
    const stdCost = Number(statsCost != null ? statsCost : (row.total_cost ?? row.totalCost ?? 0));
    const localMult = row.account_rate_multiplier ?? row.accountRateMultiplier ?? null;

    if (localMult != null) {
      latestLocalByAccount.set(accountId, Number(localMult));
    }

    const key = `${accountId}:${bucket}`;
    let entry = buckets.get(key);
    if (!entry) {
      entry = {
        accountId,
        bucket,
        requests: 0,
        revenue: 0,
        stdCost: 0,
        localMultiplier: null,
        users: new Map(),
      };
      buckets.set(key, entry);
    }

    entry.requests += 1;
    entry.revenue += revenue;
    entry.stdCost += stdCost;
    if (localMult != null) {
      entry.localMultiplier = Number(localMult);
    }

    let userEntry = entry.users.get(userId);
    if (!userEntry) {
      userEntry = {requests: 0, revenue: 0, stdCost: 0};
      entry.users.set(userId, userEntry);
    }
    userEntry.requests += 1;
    userEntry.revenue += revenue;
    userEntry.stdCost += stdCost;
  }

  const byAccountMap = new Map();
  const byUserMap = new Map();
  let actualUsed = false;
  let estimatedUsed = false;

  for (const [key, bucket] of buckets.entries()) {
    let accountTotals = byAccountMap.get(bucket.accountId);
    if (!accountTotals) {
      accountTotals = {
        account_id: bucket.accountId,
        requests: 0,
        std_cost_usd: 0,
        external_revenue_usd: 0,
        upstream_cost_usd: 0,
        net_profit_usd: 0,
      };
      byAccountMap.set(bucket.accountId, accountTotals);
    }

    const actualUpstream = actualByBucket.get(key);
    let bucketUpstreamCost;
    if (actualUpstream != null) {
      bucketUpstreamCost = Number(actualUpstream);
      actualUsed = true;
    } else {
      const accountSamples = samplesByAccount[bucket.accountId] ?? [];
      const fallbackMult = bucket.localMultiplier ?? latestLocalByAccount.get(bucket.accountId) ?? null;
      bucketUpstreamCost = computeExpectedCostUSD({
        rawCost: bucket.stdCost,
        samples: accountSamples,
        bucketEnd: bucket.bucket + HOUR_SECONDS - 1,
        localMultiplier: fallbackMult,
      });
      estimatedUsed = true;
    }

    for (const [userId, u] of bucket.users.entries()) {
      let share = 0;
      if (bucket.stdCost > 0) {
        share = u.stdCost / bucket.stdCost;
      } else if (bucket.requests > 0) {
        share = u.requests / bucket.requests;
      }
      const allocatedUpstream = bucketUpstreamCost * share;

      let userTotals = byUserMap.get(userId);
      if (!userTotals) {
        userTotals = {
          user_id: userId,
          is_self: excludedSet.has(userId),
          requests: 0,
          revenue_usd: 0,
          std_cost_usd: 0,
          upstream_cost_usd: 0,
          net_profit_usd: 0,
        };
        byUserMap.set(userId, userTotals);
      }
      userTotals.requests += u.requests;
      userTotals.revenue_usd += u.revenue;
      userTotals.std_cost_usd += u.stdCost;
      userTotals.upstream_cost_usd += allocatedUpstream;

      if (!excludeSelf || !excludedSet.has(userId)) {
        accountTotals.requests += u.requests;
        accountTotals.std_cost_usd += u.stdCost;
        accountTotals.external_revenue_usd += u.revenue;
        accountTotals.upstream_cost_usd += allocatedUpstream;
      }
    }
  }

  let externalRevenueUsd = 0;
  let externalStdCostUsd = 0;
  let upstreamCostUsd = 0;
  let selfRevenueUsd = 0;
  let selfUpstreamCostUsd = 0;

  for (const userTotals of byUserMap.values()) {
    userTotals.net_profit_usd = userTotals.revenue_usd - userTotals.upstream_cost_usd;
    const isSelf = excludedSet.has(userTotals.user_id);
    if (isSelf) {
      selfRevenueUsd += userTotals.revenue_usd;
      selfUpstreamCostUsd += userTotals.upstream_cost_usd;
    }
    if (!excludeSelf || !isSelf) {
      externalRevenueUsd += userTotals.revenue_usd;
      externalStdCostUsd += userTotals.std_cost_usd;
      upstreamCostUsd += userTotals.upstream_cost_usd;
    }
  }

  for (const acct of byAccountMap.values()) {
    acct.net_profit_usd = acct.external_revenue_usd - acct.upstream_cost_usd;
  }

  const netProfitUsd = externalRevenueUsd - upstreamCostUsd;
  const profitMarginPct = externalRevenueUsd > 0 ? (netProfitUsd / externalRevenueUsd) * 100 : null;
  const upstreamCostSource = actualUsed && estimatedUsed ? "mixed" : actualUsed ? "actual" : "estimated";

  return {
    exclude_self: excludeSelf,
    excluded_user_ids: [...excludedSet],
    external_revenue_usd: externalRevenueUsd,
    external_std_cost_usd: externalStdCostUsd,
    upstream_cost_usd: upstreamCostUsd,
    upstream_cost_source: upstreamCostSource,
    net_profit_usd: netProfitUsd,
    profit_margin_pct: profitMarginPct,
    self_revenue_usd: selfRevenueUsd,
    self_upstream_cost_usd: selfUpstreamCostUsd,
    by_account: [...byAccountMap.values()].sort((a, b) => a.account_id - b.account_id),
    by_user: [...byUserMap.values()].sort((a, b) => a.user_id - b.user_id),
  };
}

/**
 * Shadow state tracker for delegated grant reservation, revocation, epoch fencing, and cross-role redemption.
 */
export class ShadowGrantTracker {
  constructor() {
    /** @type {Map<number, { invites: number, budgetCents: number, amountsCents: number[], epoch: number }>} */
    this.grants = new Map();
    /** @type {Map<string, any>} */
    this.issues = new Map();
    /** @type {Map<string, any>} */
    this.codes = new Map();
    /** @type {Map<number, { balanceCents: number, redeemedCodes: string[] }>} */
    this.userLedgers = new Map();
  }

  setGrant(userId, {invites = 0, budgetCents = 0, amountsCents = []} = {}) {
    const id = Number(userId);
    const existing = this.grants.get(id);
    const next = {
      invites: Number(invites),
      budgetCents: Number(budgetCents),
      amountsCents: [...amountsCents.map(Number)],
      epoch: existing ? existing.epoch : 1,
    };
    this.grants.set(id, next);
    return structuredClone(next);
  }

  revokeGrant(userId) {
    const id = Number(userId);
    const existing = this.grants.get(id);
    const next = {
      invites: 0,
      budgetCents: 0,
      amountsCents: [],
      epoch: existing ? existing.epoch + 1 : 2,
    };
    this.grants.set(id, next);
    return structuredClone(next);
  }

  reserveIssue({operation, actorId, actorRole = "subadmin", kind, amountCents = 0}) {
    if (!operation) {
      throw new Error("ShadowGrantTracker.reserveIssue: operation is required");
    }
    if (this.issues.has(operation)) {
      throw new Error(`ShadowGrantTracker: duplicate operation "${operation}"`);
    }
    const actor = Number(actorId);
    const amount = Number(amountCents);
    let epoch = 0;

    if (actorRole !== "admin") {
      const grant = this.grants.get(actor);
      if (!grant) {
        throw new Error(`ShadowGrantTracker: grant_exhausted for user ${actor} (no grant)`);
      }
      epoch = grant.epoch;
      if (kind === "balance") {
        if (grant.budgetCents < amount || !grant.amountsCents.includes(amount)) {
          throw new Error(
            `ShadowGrantTracker: grant_exhausted for user ${actor} (budget=${grant.budgetCents}, requested=${amount}, allowed=${JSON.stringify(grant.amountsCents)})`,
          );
        }
        grant.budgetCents -= amount;
      } else if (kind === "invitation") {
        if (grant.invites < 1) {
          throw new Error(`ShadowGrantTracker: grant_exhausted for user ${actor} (invites=${grant.invites})`);
        }
        grant.invites -= 1;
      } else {
        throw new Error(`ShadowGrantTracker: invalid kind "${kind}"`);
      }
    }

    const issue = {
      operation,
      actorId: actor,
      actorRole,
      kind,
      amountCents: amount,
      grantEpoch: epoch,
      state: "pending",
      refunded: false,
      code: null,
      codeId: null,
    };
    this.issues.set(operation, issue);
    return structuredClone(issue);
  }

  finishIssue({operation, state, code = null, codeId = null}) {
    const issue = this.issues.get(operation);
    if (!issue) {
      throw new Error(`ShadowGrantTracker.finishIssue: unknown operation "${operation}"`);
    }
    if (issue.state !== "pending" && issue.state !== "unknown") {
      throw new Error(`ShadowGrantTracker.finishIssue: operation "${operation}" already in state "${issue.state}"`);
    }

    if (state === "failed" && issue.grantEpoch !== 0 && !issue.refunded) {
      const grant = this.grants.get(issue.actorId);
      if (grant && grant.epoch === issue.grantEpoch) {
        if (issue.kind === "invitation") {
          grant.invites += 1;
        } else {
          grant.budgetCents += issue.amountCents;
        }
        issue.refunded = true;
      }
    }

    issue.state = state;
    issue.code = code;
    issue.codeId = codeId;

    if (state === "issued" && code) {
      this.codes.set(code, {
        code,
        codeId,
        operation,
        issuerId: issue.actorId,
        kind: issue.kind,
        amountCents: issue.amountCents,
        state: "active",
        redeemedBy: null,
        redeemedAt: null,
      });
    }

    return structuredClone(issue);
  }

  redeemCode({code, redeemerId}) {
    const entry = this.codes.get(code);
    if (!entry) {
      throw new Error(`ShadowGrantTracker.redeemCode: unknown code "${code}"`);
    }
    if (entry.state !== "active" || entry.redeemedBy != null) {
      throw new Error(`ShadowGrantTracker.redeemCode: code "${code}" already redeemed by ${entry.redeemedBy}`);
    }

    const userId = Number(redeemerId);
    entry.state = "redeemed";
    entry.redeemedBy = userId;
    entry.redeemedAt = new Date().toISOString();

    let ledger = this.userLedgers.get(userId);
    if (!ledger) {
      ledger = {balanceCents: 0, redeemedCodes: []};
      this.userLedgers.set(userId, ledger);
    }
    if (entry.kind === "balance") {
      ledger.balanceCents += entry.amountCents;
    }
    ledger.redeemedCodes.push(code);

    return {
      code: entry.code,
      kind: entry.kind,
      amountCents: entry.amountCents,
      issuerId: entry.issuerId,
      redeemerId: userId,
      crossRole: entry.issuerId !== userId,
      userBalanceCents: ledger.balanceCents,
    };
  }

  getGrant(userId) {
    const grant = this.grants.get(Number(userId));
    return grant ? structuredClone(grant) : {invites: 0, budgetCents: 0, amountsCents: [], epoch: 0};
  }

  getIssue(operation) {
    const issue = this.issues.get(operation);
    return issue ? structuredClone(issue) : null;
  }

  getCode(code) {
    const entry = this.codes.get(code);
    return entry ? structuredClone(entry) : null;
  }

  listCodes() {
    return [...this.codes.values()].map(c => structuredClone(c));
  }

  getUserLedger(userId) {
    const ledger = this.userLedgers.get(Number(userId));
    return ledger ? structuredClone(ledger) : {balanceCents: 0, redeemedCodes: []};
  }

  assertGrantMatches(userId, actualGrant) {
    const expected = this.getGrant(userId);
    const actualInvites = Number(actualGrant?.invites ?? 0);
    const actualBudget = Number(actualGrant?.budget_cents ?? actualGrant?.budgetCents ?? 0);
    const actualAmounts = (actualGrant?.amounts_cents ?? actualGrant?.amountsCents ?? []).map(Number);

    if (actualInvites !== expected.invites || actualBudget !== expected.budgetCents) {
      throw new Error(
        `ShadowGrantTracker mismatch for user ${userId}: expected {invites=${expected.invites}, budgetCents=${expected.budgetCents}}, got {invites=${actualInvites}, budgetCents=${actualBudget}}`,
      );
    }
    const sameAmounts =
      actualAmounts.length === expected.amountsCents.length &&
      actualAmounts.every((v, idx) => v === expected.amountsCents[idx]);
    if (!sameAmounts) {
      throw new Error(
        `ShadowGrantTracker amounts mismatch for user ${userId}: expected ${JSON.stringify(expected.amountsCents)}, got ${JSON.stringify(actualAmounts)}`,
      );
    }
  }

  snapshot() {
    return {
      grants: Object.fromEntries([...this.grants.entries()].map(([k, v]) => [k, structuredClone(v)])),
      issues: Object.fromEntries([...this.issues.entries()].map(([k, v]) => [k, structuredClone(v)])),
      codes: Object.fromEntries([...this.codes.entries()].map(([k, v]) => [k, structuredClone(v)])),
      userLedgers: Object.fromEntries([...this.userLedgers.entries()].map(([k, v]) => [k, structuredClone(v)])),
    };
  }
}

function normalizeLedgerHours(ledgerHours) {
  const map = new Map();
  if (ledgerHours instanceof Map) {
    for (const [k, v] of ledgerHours.entries()) {
      map.set(String(k), v == null ? null : Number(v));
    }
    return map;
  }
  for (const row of ledgerHours ?? []) {
    const accountId = Number(row.account_id ?? row.accountId ?? 0);
    const bucket = toHourUnix(row.bucket);
    const actual = row.actual_cost_usd ?? row.actualCostUsd ?? null;
    map.set(`${accountId}:${bucket}`, actual == null ? null : Number(actual));
  }
  return map;
}

function resolveHourBucket(row) {
  if (row.bucket != null) return toHourUnix(row.bucket);
  const rawTime = row.created_at ?? row.createdAt ?? 0;
  return toHourUnix(rawTime);
}

function toHourUnix(value) {
  if (typeof value === "number" && Number.isFinite(value)) {
    const sec = value > 1e12 ? Math.floor(value / 1000) : Math.floor(value);
    return Math.floor(sec / HOUR_SECONDS) * HOUR_SECONDS;
  }
  if (value instanceof Date) {
    return Math.floor(Math.floor(value.getTime() / 1000) / HOUR_SECONDS) * HOUR_SECONDS;
  }
  const parsed = Date.parse(String(value));
  if (Number.isFinite(parsed)) {
    return Math.floor(Math.floor(parsed / 1000) / HOUR_SECONDS) * HOUR_SECONDS;
  }
  return 0;
}
