import assert from "node:assert/strict";
import {existsSync, readFileSync} from "node:fs";
import {dirname, join, resolve} from "node:path";
import test from "node:test";
import {fileURLToPath} from "node:url";

const testDir = dirname(fileURLToPath(import.meta.url));
const webDir = resolve(testDir, "..");

test("currency-display module is removed and billing/affiliate pages format credited amounts via moneyMicros", () => {
  assert.equal(existsSync(join(webDir, "src", "features", "billing", "currency-display.ts")), false);

  const dashboard = readFileSync(join(webDir, "src", "features", "billing", "payment-dashboard.tsx"), "utf8");
  assert.doesNotMatch(dashboard, /currency-display|formatUsdPayment|币种|\bcurrency\b/);
  assert.match(dashboard, /moneyOrUnknown\(data\.today_amount_micros\)/);
  assert.match(dashboard, /其中实付（网关）/);
  assert.match(dashboard, /moneyMicros\(r\.amount_micros\)/);

  const orders = readFileSync(join(webDir, "src", "features", "billing", "payment.tsx"), "utf8");
  assert.doesNotMatch(orders, /currency-display|formatUsdPayment|币种|\bcurrency\b/);
  assert.match(orders, /moneyMicros\(row\.amount_micros\)/);
  assert.match(orders, /其中赠送/);
  assert.match(orders, /实付（网关）/);
  assert.match(orders, /moneyMicros\(row\.bonus_amount_micros\)/);
  assert.match(orders, /moneyMicros\(row\.pay_amount_micros\)/);

  const plans = readFileSync(join(webDir, "src", "features", "billing", "payment-plans.tsx"), "utf8");
  assert.doesNotMatch(plans, /currency-display|币种|\bcurrency\b/);

  const affiliates = readFileSync(join(webDir, "src", "features", "users", "affiliates", "affiliate-tables.tsx"), "utf8");
  assert.doesNotMatch(affiliates, /currency-display|formatUsdPayment|\bcurrency\b/);
  assert.match(affiliates, /moneyMicros\(amount\)/);
});
