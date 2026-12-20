import {useEffect, useRef, useState} from "react";
import {ApiError, describeError, operationTrace, withActionTrace} from "./http";

export type ResourceState<T> = {
  value?: T;
  error?: string;
  status?: number;
  loading: boolean;
  stale: boolean;
};

const MAX_CACHE_ENTRIES = 120;
const CACHE_TTL_MS = 5 * 60_000;
type CacheEntry = {value: unknown; updatedAt: number};
const resourceCache = new Map<string, CacheEntry>();
const inFlightRequests = new Map<string, {epoch: number; promise: Promise<unknown>}>();
const clearListeners = new Set<() => void>();
let cacheEpoch = 0;

function readCache<T>(cacheKey: string): {hit: true; value: T} | {hit: false} {
  const entry = resourceCache.get(cacheKey);
  if (!entry) return {hit: false};
  if (Date.now() - entry.updatedAt > CACHE_TTL_MS) {
    resourceCache.delete(cacheKey);
    return {hit: false};
  }
  return {hit: true, value: entry.value as T};
}

function writeCache<T>(cacheKey: string, value: T) {
  resourceCache.delete(cacheKey);
  resourceCache.set(cacheKey, {value, updatedAt: Date.now()});
  while (resourceCache.size > MAX_CACHE_ENTRIES) {
    const oldest = resourceCache.keys().next().value;
    if (oldest === undefined) break;
    resourceCache.delete(oldest);
  }
}

export function onResourceCacheClear(listener: () => void): () => void {
  clearListeners.add(listener);
  return () => {
    clearListeners.delete(listener);
  };
}

export function clearResourceCache() {
  cacheEpoch += 1;
  resourceCache.clear();
  inFlightRequests.clear();
  clearListeners.forEach(listener => listener());
}

export function invalidateResourceCache(prefix?: string) {
  if (!prefix) {
    resourceCache.clear();
    return;
  }
  for (const key of resourceCache.keys()) {
    if (key === prefix || key.startsWith(prefix)) {
      resourceCache.delete(key);
    }
  }
}

export function useResource<T>(load: () => Promise<T>, key: string | number, enabled = true, revision = 0): ResourceState<T> | undefined {
  const cacheKey = String(key);
  const token = `${cacheKey}::${revision}`;
  const [result, setResult] = useState<{token: string; cacheKey: string; value?: T; error?: string; status?: number}>();
  useEffect(() => {
    if (!enabled) return;
    let active = true;
    const epoch = cacheEpoch;
    const existing = inFlightRequests.get(token);
    let promise: Promise<T>;
    if (existing && existing.epoch === epoch) {
      promise = existing.promise as Promise<T>;
    } else {
      promise = load();
      const entry = {epoch, promise};
      inFlightRequests.set(token, entry);
      const cleanup = () => {
        if (inFlightRequests.get(token) === entry) {
          inFlightRequests.delete(token);
        }
      };
      promise.then(cleanup, cleanup);
    }
    promise.then(
      value => {
        if (!active || epoch !== cacheEpoch) return;
        writeCache(cacheKey, value);
        setResult({token, cacheKey, value});
      },
      error => {
        if (!active || epoch !== cacheEpoch) return;
        setResult(previous => {
          const prevSameKey = previous?.cacheKey === cacheKey ? previous.value : undefined;
          const cached = readCache<T>(cacheKey);
          const fallbackValue = prevSameKey !== undefined ? prevSameKey : cached.hit ? cached.value : undefined;
          if (fallbackValue === undefined) {
            resourceCache.delete(cacheKey);
          }
          return {
            token,
            cacheKey,
            value: fallbackValue,
            error: describeError(error),
            status: error instanceof ApiError ? error.status : undefined,
          };
        });
      },
    );
    return () => { active = false; };
  }, [token, cacheKey, enabled]);
  if (!enabled) return undefined;
  if (result?.token === token) {
    return {
      value: result.value,
      error: result.error,
      status: result.status,
      loading: false,
      stale: false,
    };
  }
  const cached = readCache<T>(cacheKey);
  if (cached.hit) {
    return {
      value: cached.value,
      loading: true,
      stale: true,
    };
  }
  if (result?.cacheKey === cacheKey && result.value !== undefined) {
    return {
      value: result.value,
      loading: true,
      stale: true,
    };
  }
  return {
    value: undefined,
    loading: true,
    stale: false,
  };
}

const emptyFieldErrors: Record<string, string> = {};

export function useAction() {
  const running = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>(emptyFieldErrors);
  const [code, setCode] = useState("");

  async function run(work: (trace: string) => Promise<void>) {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setError("");
    setCode("");
    setFieldErrors(emptyFieldErrors);
    const trace = operationTrace();
    try {
      await withActionTrace(trace, () => work(trace));
    } catch (failure) {
      if (failure instanceof ApiError) {
        setCode(failure.code);
        if (Object.keys(failure.fields).length > 0) {
          setFieldErrors(failure.fields);
        }
      }
      setError(describeError(failure));
    } finally {
      running.current = false;
      setBusy(false);
    }
  }

  return {
    busy,
    error,
    code,
    fieldErrors,
    run,
    clearError: () => {
      setError("");
      setCode("");
      setFieldErrors(emptyFieldErrors);
    },
  };
}

export function useDebouncedValue<T>(value: T, delay = 260): T {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}
