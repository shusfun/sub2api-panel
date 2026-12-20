import {DEFAULT_BASE_URL, createBrowserPool} from "./core/browser-pool.mjs";
import {runCrossRoleLane} from "./lanes/cross-role.mjs";
import {runDomain1AuthUserLane} from "./lanes/domain-1-auth-user.mjs";
import {runDomain2PoolRoutingLane} from "./lanes/domain-2-pool-routing.mjs";
import {runDomain3ObserveBillingLane} from "./lanes/domain-3-observe-billing.mjs";
import {runDomain4GovernanceCrossLane} from "./lanes/domain-4-governance-cross.mjs";
import {runAdminLane} from "./lanes/role-admin.mjs";
import {runGuestLane} from "./lanes/role-guest.mjs";
import {runSubadminLane} from "./lanes/role-subadmin.mjs";
import {runUserLane} from "./lanes/role-user.mjs";

const LANE_RUNNERS = Object.freeze({
  guest: runGuestLane,
  user: runUserLane,
  subadmin: runSubadminLane,
  admin: runAdminLane,
  cross: runCrossRoleLane,
  domain1: runDomain1AuthUserLane,
  domain2: runDomain2PoolRoutingLane,
  domain3: runDomain3ObserveBillingLane,
  domain4: runDomain4GovernanceCrossLane,
});

const VALID_LANE_CHOICES = Object.freeze(["all", ...Object.keys(LANE_RUNNERS)]);

function printUsage() {
  console.log(
    [
      "Usage: node e2e/run.mjs [options]",
      "",
      "Options:",
      "  --seed <num>       Deterministic chaos seed (default: 20261219)",
      "  --lane <name>      Lane to run: all | guest | user | subadmin | admin | cross | domain1 | domain2 | domain3 | domain4 (default: all)",
      `  --base-url <url>   Target preview URL (default: ${DEFAULT_BASE_URL})`,
      "  --headless <bool>  Run browser headless: true | false (default: true)",
      "  -h, --help         Show this help",
    ].join("\n"),
  );
}

function parseBooleanFlag(raw, flagName) {
  const normalized = String(raw).trim().toLowerCase();
  if (normalized === "true" || normalized === "1" || normalized === "yes") return true;
  if (normalized === "false" || normalized === "0" || normalized === "no") return false;
  throw new Error(`Invalid value for ${flagName}: "${raw}". Expected true or false.`);
}

function parseCliArgs(argv) {
  const options = {
    seed: 20261219,
    lane: "all",
    baseUrl: DEFAULT_BASE_URL,
    headless: process.env.HEADLESS !== "false",
    help: false,
  };

  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "-h" || arg === "--help") {
      options.help = true;
      continue;
    }
    if (arg === "--no-headless") {
      options.headless = false;
      continue;
    }

    let key = arg;
    let val = null;
    const eqIdx = arg.indexOf("=");
    if (eqIdx > 0) {
      key = arg.slice(0, eqIdx);
      val = arg.slice(eqIdx + 1);
    }

    const takeValue = () => {
      if (val !== null) return val;
      if (i + 1 >= argv.length) {
        throw new Error(`Missing value for CLI flag ${key}`);
      }
      i += 1;
      return argv[i];
    };

    switch (key) {
      case "--seed": {
        const raw = takeValue();
        const num = Number(raw);
        if (!Number.isFinite(num)) {
          throw new Error(`Invalid --seed "${raw}". Expected a finite number.`);
        }
        options.seed = Math.trunc(num);
        break;
      }
      case "--lane": {
        const raw = takeValue().trim().toLowerCase();
        if (!VALID_LANE_CHOICES.includes(raw)) {
          throw new Error(`Invalid --lane "${raw}". Expected one of: ${VALID_LANE_CHOICES.join(", ")}`);
        }
        options.lane = raw;
        break;
      }
      case "--base-url": {
        const raw = takeValue().trim();
        let parsed;
        try {
          parsed = new URL(raw);
        } catch {
          throw new Error(`Invalid --base-url "${raw}". Expected a valid HTTP(S) URL.`);
        }
        options.baseUrl = parsed.toString().replace(/\/$/, "");
        break;
      }
      case "--headless": {
        const next = argv[i + 1];
        if (val === null && (next === undefined || next.startsWith("-"))) {
          options.headless = true;
        } else {
          options.headless = parseBooleanFlag(takeValue(), "--headless");
        }
        break;
      }
      default:
        throw new Error(`Unknown CLI argument: ${arg}`);
    }
  }

  return options;
}

async function main() {
  const opts = parseCliArgs(process.argv.slice(2));
  if (opts.help) {
    printUsage();
    return;
  }

  const laneNames = opts.lane === "all" ? Object.keys(LANE_RUNNERS) : [opts.lane];
  const pool = createBrowserPool({
    baseUrl: opts.baseUrl,
    headless: opts.headless,
    trace: "retain-on-failure",
  });

  const results = [];
  const totalStart = Date.now();

  console.log(`[e2e] baseUrl=${opts.baseUrl} seed=${opts.seed} headless=${opts.headless} lanes=${laneNames.join(",")}`);

  try {
    await pool.launch();
    for (const laneName of laneNames) {
      const runner = LANE_RUNNERS[laneName];
      const laneStart = Date.now();
      console.log(`[e2e] -> running lane "${laneName}"...`);
      try {
        await runner(pool, {baseUrl: opts.baseUrl, seed: opts.seed});
        const durationMs = Date.now() - laneStart;
        results.push({lane: laneName, status: "passed", durationMs});
        console.log(`[e2e] <- lane "${laneName}" passed in ${durationMs}ms`);
      } catch (err) {
        const durationMs = Date.now() - laneStart;
        results.push({lane: laneName, status: "failed", durationMs, error: err?.message || String(err)});
        console.error(`[e2e] <- lane "${laneName}" FAILED after ${durationMs}ms: ${err?.message || err}`);
        console.error(`[e2e] Failure trace.zip and screenshots saved under: ${pool.artifactsDir}`);
        throw err;
      }
    }
  } finally {
    await pool.close();
  }

  const totalDurationMs = Date.now() - totalStart;
  console.log("");
  console.log(`[e2e] Summary (seed=${opts.seed}, total=${totalDurationMs}ms):`);
  for (const r of results) {
    console.log(`  - ${r.lane.padEnd(10)} ${r.status.toUpperCase()} (${r.durationMs}ms)`);
  }
}

main().catch(err => {
  console.error(err?.stack || err?.message || String(err));
  process.exitCode = 1;
});
