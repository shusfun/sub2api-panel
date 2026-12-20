import {useCallback, useEffect, useState} from "react";
import {ToggleGroup} from "@base-ui/react/toggle-group";
import {Toggle} from "@base-ui/react/toggle";
import {cn} from "cn";

export type ListLayout = "table" | "cards";

const LAYOUT_STORAGE_KEY = "panel-list-layout-v1";
const LAYOUT_EVENT = "panel-list-layout-change";

// 当 localStorage 不可用（隐私模式、沙箱 iframe 或配额已满）时退回内存记录，确保同会话仍可切换且永不抛错。
const memoryFallback = new Map<string, ListLayout>();

function isValidLayout(value: unknown): value is ListLayout {
  return value === "table" || value === "cards";
}

function readStoredMap(): Record<string, ListLayout> {
  try {
    if (typeof window === "undefined" || !window.localStorage) return {};
    const raw = window.localStorage.getItem(LAYOUT_STORAGE_KEY);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return {};
    const clean: Record<string, ListLayout> = {};
    for (const [k, v] of Object.entries(parsed)) {
      if (isValidLayout(v)) clean[k] = v;
    }
    return clean;
  } catch {
    return {};
  }
}

function readListLayout(listKey: string, defaultLayout: ListLayout): ListLayout {
  const stored = readStoredMap();
  if (isValidLayout(stored[listKey])) return stored[listKey];
  return memoryFallback.get(listKey) ?? defaultLayout;
}

function writeListLayout(listKey: string, next: ListLayout) {
  memoryFallback.set(listKey, next);
  try {
    if (typeof window !== "undefined" && window.localStorage) {
      const current = readStoredMap();
      current[listKey] = next;
      window.localStorage.setItem(LAYOUT_STORAGE_KEY, JSON.stringify(current));
    }
  } catch {
    // 不可写时静默降级为内存 Map
  }
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent(LAYOUT_EVENT, {detail: {listKey, next}}));
  }
}

/** 按列表分别记住表格/卡片视图偏好；localStorage 读写失败时自动降级到内存。 */
export function useListLayout(listKey: string, defaultLayout: ListLayout = "table"): readonly [ListLayout, (next: ListLayout) => void] {
  const [layout, setLocal] = useState<ListLayout>(() => readListLayout(listKey, defaultLayout));

  useEffect(() => {
    setLocal(readListLayout(listKey, defaultLayout));
    const onCustom = (event: Event) => {
      const detail = (event as CustomEvent<{listKey?: string; next?: ListLayout}>).detail;
      if (detail?.listKey === listKey && isValidLayout(detail.next)) {
        setLocal(detail.next);
      }
    };
    const onStorage = (event: StorageEvent) => {
      if (event.key === LAYOUT_STORAGE_KEY) {
        setLocal(readListLayout(listKey, defaultLayout));
      }
    };
    window.addEventListener(LAYOUT_EVENT, onCustom);
    window.addEventListener("storage", onStorage);
    return () => {
      window.removeEventListener(LAYOUT_EVENT, onCustom);
      window.removeEventListener("storage", onStorage);
    };
  }, [listKey, defaultLayout]);

  const update = useCallback((next: ListLayout) => {
    if (!isValidLayout(next)) return;
    setLocal(next);
    writeListLayout(listKey, next);
  }, [listKey]);

  return [layout, update] as const;
}

function TableGlyph() {
  return (
    <svg viewBox="0 0 13 13" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" aria-hidden>
      <path d="M1.5 3h10M1.5 6.5h10M1.5 10h10" />
    </svg>
  );
}

function CardsGlyph() {
  return (
    <svg viewBox="0 0 13 13" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden>
      <rect x="1.5" y="1.5" width="4" height="4" rx="1" />
      <rect x="7.5" y="1.5" width="4" height="4" rx="1" />
      <rect x="1.5" y="7.5" width="4" height="4" rx="1" />
      <rect x="7.5" y="7.5" width="4" height="4" rx="1" />
    </svg>
  );
}

/** 表格 / 卡片视图切换胶囊，可搭配 `useListLayout(listKey, defaultLayout)` 使用。 */
export function ViewToggle({
  value,
  onChange,
  label = "列表视图",
  iconOnly = false,
  className,
}: {
  value: ListLayout;
  onChange: (next: ListLayout) => void;
  label?: string;
  iconOnly?: boolean;
  className?: string;
}) {
  return (
    <ToggleGroup
      aria-label={label}
      className={cn("weir-view-toggle", className)}
      value={[value]}
      onValueChange={values => {
        const next = values.find(isValidLayout);
        if (next) onChange(next);
      }}
    >
      <Toggle
        value="table"
        aria-label="表格视图"
        title="表格视图"
        className={cn("weir-key weir-view-toggle-btn", iconOnly && "weir-view-toggle-icon-only")}
        data-selected={value === "table" || undefined}
      >
        <TableGlyph />
        {!iconOnly && <span>表格</span>}
      </Toggle>
      <Toggle
        value="cards"
        aria-label="卡片视图"
        title="卡片视图"
        className={cn("weir-key weir-view-toggle-btn", iconOnly && "weir-view-toggle-icon-only")}
        data-selected={value === "cards" || undefined}
      >
        <CardsGlyph />
        {!iconOnly && <span>卡片</span>}
      </Toggle>
    </ToggleGroup>
  );
}
