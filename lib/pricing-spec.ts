import assert from "node:assert/strict";
import {
  DEFAULT_PRICING_POLICY,
  MAX_PLATFORM_FEE_BPS,
  calculatePlatformFeeMinor,
  clampFeeBps,
  formatFeeBpsPercent,
} from "./pricing-policy";
import {
  VerificationState,
  applyExplicitCurrencySelection,
  preserveExistingCurrencyOption,
  resolveCommunityCurrencyOptions,
  shouldDisablePriceInputs,
} from "./pricing-currency";
import {
  currencyFormStep,
  currencyMinorUnit,
  formatPrice,
  fromMinorUnits,
  toMinorUnits,
} from "./pricing-format";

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

// 4. Payout status loading -> verified transition preserves stored paid price & currency
{
  const loadingState = resolveCommunityCurrencyOptions({
    communityId: "42",
    payoutStatus: undefined,
    isLoading: true,
    isError: false,
    freeLabel: "Free",
  });
  assert.equal(loadingState.isLoading, true);
  assert.equal(loadingState.isError, false);
  assert.equal(loadingState.isStripeUnconfigured, false);
  assert.equal(loadingState.canEditPaidPrices, false);
  assert.deepEqual(loadingState.options, [{ value: "", label: "Free" }]);

  // Stored currency stays renderable in Select during loading (never wiped to "")
  const loadingOptionsWithStored = preserveExistingCurrencyOption(
    loadingState.options,
    "EUR",
  );
  assert.deepEqual(loadingOptionsWithStored, [
    { value: "", label: "Free" },
    { value: "EUR", label: "EUR" },
  ]);
  assert.deepEqual(
    shouldDisablePriceInputs({
      parentDisabled: false,
      isLoading: loadingState.isLoading,
      isError: loadingState.isError,
      canEditPaidPrices: loadingState.canEditPaidPrices,
      currentAmountMinor: BigInt(2500),
      currentCurrencyCode: "EUR",
    }),
    { amountDisabled: true, currencyDisabled: true },
  );

  // Resolves to verified Stripe currencies
  const verifiedState = resolveCommunityCurrencyOptions({
    communityId: "42",
    payoutStatus: {
      verificationState: VerificationState.verified,
      currencies: ["eur", "usd"],
    },
    isLoading: false,
    isError: false,
    freeLabel: "Free",
  });
  assert.equal(verifiedState.isLoading, false);
  assert.equal(verifiedState.isError, false);
  assert.equal(verifiedState.isStripeUnconfigured, false);
  assert.equal(verifiedState.canEditPaidPrices, true);
  assert.deepEqual(verifiedState.options, [
    { value: "", label: "Free" },
    { value: "EUR", label: "EUR" },
    { value: "USD", label: "USD" },
  ]);
  // No duplicate EUR when already in verified options
  assert.deepEqual(
    preserveExistingCurrencyOption(verifiedState.options, "eur"),
    verifiedState.options,
  );
  assert.deepEqual(
    shouldDisablePriceInputs({
      parentDisabled: false,
      isLoading: verifiedState.isLoading,
      isError: verifiedState.isError,
      canEditPaidPrices: verifiedState.canEditPaidPrices,
      currentAmountMinor: BigInt(2500),
      currentCurrencyCode: "EUR",
    }),
    { amountDisabled: false, currencyDisabled: false },
  );
}

// 5. Payout status error (network failure / co-organizer without payout read rights)
//    preserves existing paid prices and does not falsely claim Stripe is unconfigured
{
  const errorState = resolveCommunityCurrencyOptions({
    communityId: "42",
    payoutStatus: undefined,
    isLoading: false,
    isError: true,
    freeLabel: "Free",
  });
  assert.equal(errorState.isLoading, false);
  assert.equal(errorState.isError, true);
  assert.equal(errorState.isStripeUnconfigured, false);
  assert.equal(errorState.canEditPaidPrices, false);
  assert.deepEqual(preserveExistingCurrencyOption(errorState.options, "JPY"), [
    { value: "", label: "Free" },
    { value: "JPY", label: "JPY" },
  ]);
  assert.deepEqual(
    shouldDisablePriceInputs({
      parentDisabled: false,
      isLoading: errorState.isLoading,
      isError: errorState.isError,
      canEditPaidPrices: errorState.canEditPaidPrices,
      currentAmountMinor: BigInt(1500),
      currentCurrencyCode: "JPY",
    }),
    { amountDisabled: true, currencyDisabled: true },
  );
}

// 6. Cached verified payout status survives a background refetch error
{
  const cachedRefetchError = resolveCommunityCurrencyOptions({
    communityId: "42",
    payoutStatus: {
      verificationState: VerificationState.verified,
      currencies: ["eur"],
    },
    isLoading: false,
    isError: true,
    freeLabel: "Free",
  });
  assert.equal(cachedRefetchError.isError, false);
  assert.equal(cachedRefetchError.isStripeUnconfigured, false);
  assert.equal(cachedRefetchError.canEditPaidPrices, true);
  assert.deepEqual(cachedRefetchError.options, [
    { value: "", label: "Free" },
    { value: "EUR", label: "EUR" },
  ]);
}

// 7. Definitively unverified payout status does not auto-wipe paid prices,
//    requiring an explicit user choice to switch paid tickets to free
{
  const unverifiedState = resolveCommunityCurrencyOptions({
    communityId: "42",
    payoutStatus: {
      verificationState: VerificationState.pending,
      currencies: [],
    },
    isLoading: false,
    isError: false,
    freeLabel: "Free",
  });
  assert.equal(unverifiedState.isStripeUnconfigured, true);
  assert.equal(unverifiedState.canEditPaidPrices, false);

  // Free event cannot set paid price when Stripe is unconfigured
  assert.deepEqual(
    shouldDisablePriceInputs({
      parentDisabled: false,
      isLoading: unverifiedState.isLoading,
      isError: unverifiedState.isError,
      canEditPaidPrices: unverifiedState.canEditPaidPrices,
      currentAmountMinor: BigInt(0),
      currentCurrencyCode: "",
    }),
    { amountDisabled: true, currencyDisabled: true },
  );

  // Existing paid event keeps stored price and lets user explicitly switch to Free
  assert.deepEqual(
    shouldDisablePriceInputs({
      parentDisabled: false,
      isLoading: unverifiedState.isLoading,
      isError: unverifiedState.isError,
      canEditPaidPrices: unverifiedState.canEditPaidPrices,
      currentAmountMinor: BigInt(2500),
      currentCurrencyCode: "EUR",
    }),
    { amountDisabled: true, currencyDisabled: false },
  );

  // Explicit user selection resets amount only when Free ("") is chosen
  assert.deepEqual(applyExplicitCurrencySelection("", BigInt(2500)), {
    currencyCode: "",
    amountMinor: BigInt(0),
  });
  assert.deepEqual(applyExplicitCurrencySelection("usd", BigInt(2500)), {
    currencyCode: "USD",
    amountMinor: BigInt(2500),
  });
}

// 8. formatPrice handles number 0, BigInt(0), deterministic default locale, and explicit locales
{
  assert.equal(formatPrice(0, "EUR", { freeLabel: "Free" }), "Free");
  assert.equal(formatPrice(BigInt(0), "EUR", { freeLabel: "Free" }), "Free");
  assert.equal(formatPrice(BigInt(0), "USD"), "");
  assert.equal(formatPrice(2500, "", { freeLabel: "Free" }), "Free");
  assert.equal(formatPrice(BigInt(2500), "   ", { freeLabel: "Free" }), "Free");

  // Default locale is deterministically en-US (SSR/client hydration safe)
  const expectedEnEur = new Intl.NumberFormat("en-US", {
    style: "currency",
    currency: "EUR",
    minimumFractionDigits: 2,
  }).format(25);
  assert.equal(formatPrice(2500, "EUR"), expectedEnEur);
  assert.equal(formatPrice(BigInt(2500), "eur"), expectedEnEur);

  // Explicit locale override
  const expectedFrEur = new Intl.NumberFormat("fr-FR", {
    style: "currency",
    currency: "EUR",
    minimumFractionDigits: 2,
  }).format(25.5);
  assert.equal(
    formatPrice(BigInt(2550), "EUR", { locale: "fr-FR" }),
    expectedFrEur,
  );

  // 0-decimal (JPY) and 3-decimal (KWD) currencies
  assert.equal(currencyMinorUnit("JPY"), 0);
  assert.equal(currencyMinorUnit("KWD"), 3);
  assert.equal(currencyMinorUnit("EUR"), 2);
  assert.equal(currencyFormStep("JPY"), 1);
  assert.equal(currencyFormStep("KWD"), 0.001);
  assert.equal(currencyFormStep("EUR"), 0.01);
  assert.equal(toMinorUnits(1500, "JPY"), BigInt(1500));
  assert.equal(fromMinorUnits(BigInt(1500), "JPY"), 1500);
  assert.equal(toMinorUnits(12.5, "KWD"), BigInt(12500));
  assert.equal(fromMinorUnits(BigInt(12500), "KWD"), 12.5);
  assert.equal(
    formatPrice(BigInt(1500), "JPY"),
    new Intl.NumberFormat("en-US", {
      style: "currency",
      currency: "JPY",
      minimumFractionDigits: 0,
    }).format(1500),
  );
  assert.equal(
    formatPrice(BigInt(12500), "KWD"),
    new Intl.NumberFormat("en-US", {
      style: "currency",
      currency: "KWD",
      minimumFractionDigits: 3,
    }).format(12.5),
  );
}

console.log("pricing-spec: all assertions passed");
