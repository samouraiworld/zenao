import assert from "node:assert/strict";
import {
  DEFAULT_PRICING_POLICY,
  MAX_PLATFORM_FEE_BPS,
  calculatePlatformFeeMinor,
  clampFeeBps,
  formatFeeBpsPercent,
} from "./pricing-policy";

// 1. Clamping & defaults
assert.equal(clampFeeBps(-10), 0);
assert.equal(clampFeeBps(Number.NaN), 0);
assert.equal(clampFeeBps(350), 350);
assert.equal(clampFeeBps(5000), MAX_PLATFORM_FEE_BPS);
assert.equal(DEFAULT_PRICING_POLICY.freeEventsFeeBps, 0);

// 2. Fee computation parity with backend ComputeApplicationFeeMinor
assert.equal(calculatePlatformFeeMinor(BigInt(0), 350), BigInt(0));
assert.equal(calculatePlatformFeeMinor(BigInt(1), 500), BigInt(0));
assert.equal(calculatePlatformFeeMinor(BigInt(10000), 0), BigInt(0));
assert.equal(calculatePlatformFeeMinor(BigInt(10000), 250), BigInt(250));
assert.equal(calculatePlatformFeeMinor(BigInt(2500), 350), BigInt(88)); // half-up: 87.5 -> 88
assert.equal(calculatePlatformFeeMinor(BigInt(2), 10000), BigInt(0)); // clamped to 10% -> 0.2 -> 0
assert.equal(calculatePlatformFeeMinor(BigInt(100), 1000), BigInt(10));

// 3. Formatting in supported locales
assert.equal(formatFeeBpsPercent(0, "en"), "0%");
assert.equal(formatFeeBpsPercent(350, "en"), "3.5%");
assert.equal(formatFeeBpsPercent(300, "fr"), "3%");
assert.equal(formatFeeBpsPercent(250, "fr"), "2,5%");

console.log("pricing-spec: all assertions passed");
