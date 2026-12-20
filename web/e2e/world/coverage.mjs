import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {WORLD_ROUTES} from "./catalog.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const lanesDir = path.resolve(__dirname, "../lanes");

function collectLaneSources() {
  const files = fs.readdirSync(lanesDir).filter(name => name.endsWith(".mjs") && !name.startsWith("_"));
  return files.map(name => ({
    name,
    content: fs.readFileSync(path.join(lanesDir, name), "utf8"),
  }));
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function routeMatchedInSource(routePath, content) {
  if (routePath === "/") {
    return /gotoRoute\([^)]*["'`]\/["'`]/.test(content) || /pathname:\s*["'`]\/["'`]/.test(content);
  }
  const escaped = escapeRegExp(routePath);
  const re = new RegExp(`["'\`]${escaped}(?:[?/#"'\`]|\\$\\{)`);
  return re.test(content);
}

const sources = collectLaneSources();
const covered = [];
const missing = [];

for (const entry of WORLD_ROUTES) {
  const matchedBy = sources.filter(src => routeMatchedInSource(entry.path, src.content)).map(src => src.name);
  if (matchedBy.length > 0) {
    covered.push({...entry, lanes: matchedBy});
  } else {
    missing.push(entry);
  }
}

const byDomain = {};
for (const entry of WORLD_ROUTES) {
  byDomain[entry.domain] ??= {total: 0, covered: 0, missing: []};
  byDomain[entry.domain].total += 1;
  if (covered.some(item => item.path === entry.path)) {
    byDomain[entry.domain].covered += 1;
  } else {
    byDomain[entry.domain].missing.push(entry.path);
  }
}

const report = {
  totalRoutes: WORLD_ROUTES.length,
  coveredRoutes: covered.length,
  coveragePercent: Number(((covered.length / WORLD_ROUTES.length) * 100).toFixed(1)),
  byDomain,
  missingRoutes: missing.map(item => ({path: item.path, domain: item.domain})),
};

console.log(JSON.stringify(report, null, 2));
if (process.argv.includes("--strict") && missing.length > 0) {
  process.exit(1);
}
