import {mkdirSync, writeFileSync} from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

const CORE_DIR = path.dirname(fileURLToPath(import.meta.url));
const DEFAULT_CHAOS_ROOT = path.resolve(CORE_DIR, "..", "artifacts", "chaos");

/**
 * Create a deterministic seeded PRNG (Mulberry32) supporting numeric or string seeds.
 * @param {number | string} seed
 */
export function createRng(seed = 1) {
  const numericSeed = normalizeSeed(seed);
  let state = numericSeed >>> 0;

  function next() {
    state = (state + 0x6d2b79f5) >>> 0;
    let t = Math.imul(state ^ (state >>> 15), 1 | state);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  }

  function int(min, max) {
    const lo = Math.ceil(min);
    const hi = Math.floor(max);
    if (hi < lo) {
      throw new Error(`createRng.int: invalid bounds [${min}, ${max}]`);
    }
    return lo + Math.floor(next() * (hi - lo + 1));
  }

  function pick(items) {
    if (!Array.isArray(items) || items.length === 0) {
      throw new Error("createRng.pick: expected a non-empty array");
    }
    return items[int(0, items.length - 1)];
  }

  function shuffle(items) {
    const copy = [...items];
    for (let i = copy.length - 1; i > 0; i -= 1) {
      const j = int(0, i);
      [copy[i], copy[j]] = [copy[j], copy[i]];
    }
    return copy;
  }

  function bool(probability = 0.5) {
    return next() < probability;
  }

  return {
    seed: numericSeed,
    rawSeed: seed,
    next,
    int,
    pick,
    shuffle,
    bool,
  };
}

/**
 * Execute a deterministic chaos action sequence and persist all step actions/outcomes to actions.json.
 * @template S
 * @param {{
 *   name: string,
 *   seed?: number | string,
 *   steps: number | Array<any>,
 *   runStep: (ctx: { index: number, step: any, rng: ReturnType<typeof createRng>, state: S, setAction: (action: any) => void }) => Promise<any> | any,
 *   outDir?: string,
 *   initialState?: S,
 *   onFailure?: (ctx: { index: number, error: Error, actions: Array<any>, state: S }) => Promise<void> | void,
 * }} config
 */
export async function runChaosSequence({
  name,
  seed = Date.now(),
  steps,
  runStep,
  outDir,
  initialState,
  onFailure,
}) {
  if (!name) {
    throw new Error("runChaosSequence requires a sequence name");
  }
  if (typeof runStep !== "function") {
    throw new Error("runChaosSequence requires a runStep function");
  }

  const rng = createRng(seed);
  const stepList = Array.isArray(steps)
    ? steps
    : Array.from({length: Math.max(0, Number(steps) || 0)}, (_, i) => i);

  const safeName = String(name).replace(/[^a-zA-Z0-9._-]+/g, "-");
  const targetDir = outDir || path.join(DEFAULT_CHAOS_ROOT, `${safeName}-seed-${rng.seed}`);
  mkdirSync(targetDir, {recursive: true});
  const actionsPath = path.join(targetDir, "actions.json");

  const actions = [];
  const state = initialState !== undefined ? initialState : /** @type {S} */ ({});
  const startedAt = new Date().toISOString();

  const persist = status => {
    const payload = {
      name,
      seed: rng.rawSeed,
      normalizedSeed: rng.seed,
      status,
      startedAt,
      updatedAt: new Date().toISOString(),
      totalSteps: stepList.length,
      completedSteps: actions.length,
      actions,
    };
    writeFileSync(actionsPath, JSON.stringify(payload, null, 2) + "\n", "utf8");
  };

  let status = "running";
  try {
    for (let index = 0; index < stepList.length; index += 1) {
      const step = stepList[index];
      const stepStarted = Date.now();
      let recordedAction = null;
      const setAction = value => {
        recordedAction = value;
      };

      try {
        const result = await runStep({index, step, rng, state, setAction});
        actions.push({
          index,
          step,
          action: recordedAction ?? (result && typeof result === "object" && "action" in result ? result.action : null),
          ok: true,
          result: sanitizeJson(result),
          durationMs: Date.now() - stepStarted,
          timestamp: new Date().toISOString(),
        });
        persist("running");
      } catch (err) {
        const error = err instanceof Error ? err : new Error(String(err));
        actions.push({
          index,
          step,
          action: recordedAction,
          ok: false,
          error: {
            message: error.message,
            stack: error.stack,
          },
          durationMs: Date.now() - stepStarted,
          timestamp: new Date().toISOString(),
        });
        status = "failed";
        persist("failed");
        if (onFailure) {
          await onFailure({index, error, actions, state});
        }
        error.message = `[chaos:${name} seed=${seed} step=${index}] ${error.message} (actions: ${actionsPath})`;
        throw error;
      }
    }
    status = "passed";
    persist("passed");
    return {
      name,
      seed: rng.rawSeed,
      normalizedSeed: rng.seed,
      completedSteps: actions.length,
      totalSteps: stepList.length,
      actionsPath,
      actions,
      state,
    };
  } finally {
    if (status === "running") {
      persist("aborted");
    }
  }
}

function normalizeSeed(seed) {
  if (typeof seed === "number" && Number.isFinite(seed)) {
    return (Math.trunc(seed) >>> 0) || 1;
  }
  const str = String(seed ?? "1");
  let hash = 2166136261;
  for (let i = 0; i < str.length; i += 1) {
    hash ^= str.charCodeAt(i);
    hash = Math.imul(hash, 16777619);
  }
  return (hash >>> 0) || 1;
}

function sanitizeJson(value) {
  if (value === undefined) return null;
  try {
    return JSON.parse(JSON.stringify(value));
  } catch {
    return String(value);
  }
}
