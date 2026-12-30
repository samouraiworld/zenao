export const MAX_PLATFORM_FEE_BPS = 1000;

export type PricingPolicy = {
  platformFeeBps: number;
  paidEventsEnabled: boolean;
  freeEventsFeeBps: number;
  supportedCurrencies: string[];
};

export const DEFAULT_PRICING_POLICY: PricingPolicy = {
  platformFeeBps: 0,
  paidEventsEnabled: false,
  freeEventsFeeBps: 0,
  supportedCurrencies: ["EUR", "USD"],
};

export function clampFeeBps(feeBps: number): number {
  if (!Number.isFinite(feeBps) || feeBps <= 0) {
    return 0;
  }
  const truncated = Math.trunc(feeBps);
  if (truncated > MAX_PLATFORM_FEE_BPS) {
    return MAX_PLATFORM_FEE_BPS;
  }
  return truncated;
}

/**
 * Mirrors backend zpstripe.ComputeApplicationFeeMinor with half-up basis-point rounding.
 */
export function calculatePlatformFeeMinor(
  totalMinor: bigint,
  feeBps: number,
): bigint {
  const clampedBps = clampFeeBps(feeBps);
  if (clampedBps <= 0 || totalMinor <= BigInt(1)) {
    return BigInt(0);
  }
  const fee = (totalMinor * BigInt(clampedBps) + BigInt(5000)) / BigInt(10000);
  if (fee >= totalMinor) {
    return totalMinor - BigInt(1);
  }
  return fee;
}

export function formatFeeBpsPercent(feeBps: number, locale = "en"): string {
  const percent = clampFeeBps(feeBps) / 100;
  return `${new Intl.NumberFormat(locale, {
    minimumFractionDigits: 0,
    maximumFractionDigits: 2,
  }).format(percent)}%`;
}
