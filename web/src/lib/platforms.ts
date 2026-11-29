import {useSyncExternalStore, type CSSProperties} from "react";
import type {PlatformSpec} from "@/schemas";

const FALLBACK_PLATFORMS: readonly PlatformSpec[] = [
  {id: "openai", label: "OpenAI", short: "O", color_light: "#3f9a7d", color_dark: "#5fbf9f", account_types: ["apikey", "oauth", "upstream"], allow_account: true, allow_group: true},
  {id: "anthropic", label: "Anthropic", short: "A", color_light: "#c7754a", color_dark: "#e3946d", account_types: ["apikey", "oauth", "setup-token", "bedrock", "upstream"], allow_account: true, allow_group: true},
  {id: "gemini", label: "Gemini", short: "G", color_light: "#4f7fd6", color_dark: "#7da5ee", account_types: ["apikey", "oauth", "service_account", "upstream"], allow_account: true, allow_group: true},
  {id: "antigravity", label: "Antigravity", short: "A", color_light: "#7c5cc4", color_dark: "#a98ff0", account_types: ["oauth", "apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "deepseek", label: "DeepSeek", short: "D", color_light: "#5e6ad2", color_dark: "#929af3", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "grok", label: "Grok", short: "X", color_light: "#7d828b", color_dark: "#a7acb5", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "kimi", label: "Kimi", short: "K", color_light: "#2f8f9d", color_dark: "#54bcc9", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "zhipu", label: "智谱 GLM", short: "Z", color_light: "#3b76c4", color_dark: "#6ea3e6", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "minimax", label: "MiniMax", short: "M", color_light: "#c4567b", color_dark: "#e381a1", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "opencode_go", label: "OpenCode Go", short: "O", color_light: "#4b8b6f", color_dark: "#72b899", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "command_code", label: "Command Code", short: "C", color_light: "#8a6d3b", color_dark: "#c9a76a", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "cline", label: "Cline", short: "C", color_light: "#6c709e", color_dark: "#9ea3d1", account_types: ["apikey", "upstream"], allow_account: true, allow_group: true},
  {id: "composite", label: "复合路由", short: "C", color_light: "#5e6ad2", color_dark: "#929af3", account_types: [], allow_account: false, allow_group: true},
];

const SAFE_ID = /^[a-z][a-z0-9_]{0,31}$/;
const SAFE_HEX = /^#[0-9a-fA-F]{6}$/;

let currentList: readonly PlatformSpec[] = FALLBACK_PLATFORMS;
let currentMap = new Map<string, PlatformSpec>(FALLBACK_PLATFORMS.map(p => [p.id, p]));
const listeners = new Set<() => void>();

function injectPlatformStyles(list: readonly PlatformSpec[]) {
  if (typeof document === "undefined") return;
  const lightDecls: string[] = [];
  const darkDecls: string[] = [];
  for (const spec of list) {
    if (!SAFE_ID.test(spec.id)) continue;
    if (SAFE_HEX.test(spec.color_light)) lightDecls.push(`--plat-${spec.id}:${spec.color_light};`);
    if (SAFE_HEX.test(spec.color_dark)) darkDecls.push(`--plat-${spec.id}:${spec.color_dark};`);
  }
  let styleEl = document.getElementById("weir-platform-vars") as HTMLStyleElement | null;
  if (!styleEl) {
    styleEl = document.createElement("style");
    styleEl.id = "weir-platform-vars";
    document.head.appendChild(styleEl);
  }
  styleEl.textContent = `:root{${lightDecls.join("")}}.dark{${darkDecls.join("")}}`;
}

// 启动时立刻注入默认平台色变量，防止首屏闪烁。
injectPlatformStyles(FALLBACK_PLATFORMS);

export function syncPlatforms(list?: readonly PlatformSpec[]) {
  if (!list || list.length === 0) return;
  currentList = list;
  currentMap = new Map(list.map(p => [p.id, p]));
  injectPlatformStyles(list);
  for (const fn of listeners) fn();
}

function subscribe(fn: () => void) {
  listeners.add(fn);
  return () => { listeners.delete(fn); };
}

export function usePlatforms(): readonly PlatformSpec[] {
  return useSyncExternalStore(subscribe, () => currentList, () => FALLBACK_PLATFORMS);
}

export function getPlatforms(): readonly PlatformSpec[] {
  return currentList;
}

export function getPlatformSpec(id: string): PlatformSpec | undefined {
  return currentMap.get(id);
}

export function platformName(id: string): string {
  return currentMap.get(id)?.label ?? id;
}

export function platformShort(id: string): string {
  const spec = currentMap.get(id);
  if (spec?.short) return spec.short;
  return (id.trim()[0] || "?").toUpperCase();
}

export function platformIconURL(id: string): string | undefined {
  const url = currentMap.get(id)?.icon_url?.trim();
  return url || undefined;
}

export function platformColorVar(id: string): string {
  return SAFE_ID.test(id) ? `var(--plat-${id}, var(--weir-accent))` : "var(--weir-accent)";
}

export function platformToneStyle(id: string): CSSProperties {
  return {"--plat-color": platformColorVar(id)} as CSSProperties;
}
