import {useSyncExternalStore, type ReactNode} from "react";
import {Button} from "../primitives/button";

export type DirtySnapshot = {
  dirty: boolean;
  count: number;
};

/**
 * 轻量外部脏状态跟踪器（参考方向 A 原型 syncSaveBar）：
 * 输入框通过 `set(key, nextValue, origValue)` 上报变化时，仅通知订阅了此 tracker 的 SaveBar 重渲染，
 * 父表单与同屏其他输入框不会因为状态更新而重渲染或丢失输入法焦点。
 */
export type DirtyTracker = {
  set: (key: string, value: string, original: string) => void;
  mark: (key: string, isDirty: boolean) => void;
  clear: () => void;
  getDirtyKeys: () => string[];
  getSnapshot: () => DirtySnapshot;
  subscribe: (listener: () => void) => () => void;
};

const EMPTY_SNAPSHOT: DirtySnapshot = {dirty: false, count: 0};

export function createDirtyTracker(): DirtyTracker {
  const dirtyKeys = new Set<string>();
  const listeners = new Set<() => void>();
  let snapshot: DirtySnapshot = EMPTY_SNAPSHOT;

  const emit = () => {
    const count = dirtyKeys.size;
    snapshot = count === 0 ? EMPTY_SNAPSHOT : {dirty: true, count};
    for (const listener of listeners) listener();
  };

  return {
    set(key, value, original) {
      const changed = String(value) !== String(original);
      const had = dirtyKeys.has(key);
      if (changed === had) return;
      if (changed) dirtyKeys.add(key);
      else dirtyKeys.delete(key);
      emit();
    },
    mark(key, isDirty) {
      const had = dirtyKeys.has(key);
      if (isDirty === had) return;
      if (isDirty) dirtyKeys.add(key);
      else dirtyKeys.delete(key);
      emit();
    },
    clear() {
      if (dirtyKeys.size === 0) return;
      dirtyKeys.clear();
      emit();
    },
    getDirtyKeys() {
      return [...dirtyKeys];
    },
    getSnapshot() {
      return snapshot;
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

const NOOP_SUBSCRIBE = () => () => {};
const getEmptySnapshot = () => EMPTY_SNAPSHOT;

/** 仅订阅脏状态摘要，不会导致父表单整体受控重渲染。 */
export function useDirtyTracker(tracker?: DirtyTracker): DirtySnapshot {
  return useSyncExternalStore(
    tracker ? tracker.subscribe : NOOP_SUBSCRIBE,
    tracker ? tracker.getSnapshot : getEmptySnapshot,
    getEmptySnapshot,
  );
}

/** 方向 A 浮动胶囊保存栏；支持受控 `dirty`/`dirtyCount` 或非重渲染 `tracker`。 */
export function SaveBar({
  dirty,
  dirtyCount,
  tracker,
  busy = false,
  error = "",
  submitLabel = "保存",
  resetLabel = "撤销",
  form,
  extra,
  onReset,
}: {
  dirty?: boolean;
  dirtyCount?: number;
  tracker?: DirtyTracker;
  busy?: boolean;
  error?: string;
  submitLabel?: string;
  resetLabel?: string;
  form?: string;
  extra?: ReactNode;
  onReset?: () => void;
}) {
  const tracked = useDirtyTracker(tracker);
  const effectiveDirty = tracker ? tracked.dirty : Boolean(dirty);
  const effectiveCount = tracker ? tracked.count : dirtyCount;

  if (!effectiveDirty && !busy && !error) return null;

  const label = busy
    ? "正在保存…"
    : effectiveDirty
      ? (effectiveCount !== undefined ? `${effectiveCount} 项修改未保存` : "有未保存的修改")
      : "当前已是最新配置";

  return (
    <div className="weir-savebar" role="region" aria-label="保存修改">
      <div className="min-w-0">
        {error ? (
          <div className="weir-savebar-error" role="alert">{error}</div>
        ) : (
          <span className="weir-savebar-state" role="status">{label}</span>
        )}
      </div>
      <div className="weir-savebar-actions">
        {extra}
        {onReset && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={!effectiveDirty || busy}
            onClick={onReset}
          >
            {resetLabel}
          </Button>
        )}
        <Button type="submit" size="sm" form={form} disabled={!effectiveDirty} busy={busy}>
          {submitLabel}
        </Button>
      </div>
    </div>
  );
}
