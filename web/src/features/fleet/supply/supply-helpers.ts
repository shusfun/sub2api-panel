import {useEffect, useState} from "react";
import {MICROS} from "@/lib/money";
import type {FleetHealth} from "@/schemas/fleet-supply";

export type FleetScopeQuery = {
  site: string;
  tag: string;
};

export function readUrlParams(): URLSearchParams {
  if (typeof window === "undefined") return new URLSearchParams();
  return new URLSearchParams(window.location.search);
}

export function useUrlSearchParams(): URLSearchParams {
  const [search, setSearch] = useState(() => (typeof window === "undefined" ? "" : window.location.search));
  useEffect(() => {
    const sync = () => setSearch(window.location.search);
    window.addEventListener("popstate", sync);
    return () => window.removeEventListener("popstate", sync);
  }, []);
  return new URLSearchParams(search);
}

export function buildScopeParams(site?: string, tag?: string): Record<string, string | undefined> {
  if (site) return {site};
  if (tag) return {tag};
  return {};
}

export function hasRateMismatch(rateMicros: number | null, upstreamRateMicros: number | null, official: boolean): boolean {
  return !official && rateMicros !== null && upstreamRateMicros !== null && rateMicros !== upstreamRateMicros;
}

/**
 * Matches backend fleetapi.isOfficialEffectiveRateDeviated (todos.go):
 * reports |effective - local| / local > 20% using exact integer arithmetic.
 */
export function hasOfficialRateDeviation(
  rateMicros: number | null,
  effectiveRateMicros: number | null,
  official: boolean,
): boolean {
  if (!official || rateMicros === null || effectiveRateMicros === null || rateMicros <= 0) {
    return false;
  }
  const local = BigInt(rateMicros);
  const eff = BigInt(effectiveRateMicros);
  const diff = eff > local ? eff - local : local - eff;
  return diff * 5n > local;
}

export function healthLabel(health: FleetHealth): string {
  switch (health) {
    case "ok": return "正常";
    case "warn": return "需关注";
    case "bad": return "故障";
    case "off": return "已停用";
  }
}

export function healthToStatusValue(health: FleetHealth): string {
  switch (health) {
    case "ok": return "ok";
    case "warn": return "warn";
    case "bad": return "error";
    case "off": return "disabled";
  }
}

export function formatPct(value: number | null | undefined, digits = 0): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "未知";
  return `${value.toFixed(digits)}%`;
}

export function formatRunwayDays(days: number | null | undefined): string {
  if (days === null || days === undefined || !Number.isFinite(days)) return "未知";
  if (days <= 0) return "已用完";
  return `约 ${Math.round(days)} 天`;
}

export function formatCount(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "未知";
  return value.toLocaleString("zh-CN");
}

export function parseDecimalToMicros(input: string, allowNegative = false): number | null {
  const trimmed = input.trim();
  if (!trimmed) return null;
  const pattern = allowNegative ? /^-?\d+(\.\d{1,6})?$/ : /^\d+(\.\d{1,6})?$/;
  if (!pattern.test(trimmed)) return null;
  const num = Number(trimmed);
  if (!Number.isFinite(num)) return null;
  const micros = Math.round(num * MICROS);
  return Number.isSafeInteger(micros) ? micros : null;
}

export function microsToEditableString(value: number | null | undefined, maxDigits = 4): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return "";
  return String(Number((value / MICROS).toFixed(maxDigits)));
}
