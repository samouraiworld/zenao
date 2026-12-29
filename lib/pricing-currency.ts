export enum VerificationState {
  unknown = "unknown",
  verified = "verified",
  failed = "failed",
  pending = "pending",
}

export enum PayoutState {
  started = "started",
  completed = "completed",
  missingAccount = "missing_account",
  unknown = "unknown",
}

export type CurrencyOption = {
  value: string;
  label: string;
};

export type PayoutStatusSnapshot = {
  verificationState?: string;
  currencies?: readonly string[];
};

export type CurrencyOptionsInput = {
  communityId: string | null | undefined;
  payoutStatus: PayoutStatusSnapshot | undefined;
  isLoading: boolean;
  isError: boolean;
  freeLabel: string;
  preservedCurrencies?: readonly string[];
};

export type ResolvedCurrencyOptions = {
  options: CurrencyOption[];
  isLoading: boolean;
  isError: boolean;
  /** True only when a community is selected and payout status definitively resolved without verified currencies (never during loading or error). */
  isStripeUnconfigured: boolean;
  /** True when paid prices can be actively configured using verified payout currencies. */
  canEditPaidPrices: boolean;
};

const normalizeCurrencyCode = (code: string | null | undefined): string =>
  (code ?? "").trim().toUpperCase();

export const preserveExistingCurrencyOption = (
  options: readonly CurrencyOption[],
  currentCurrencyCode: string | null | undefined,
): CurrencyOption[] => {
  const normalized = normalizeCurrencyCode(currentCurrencyCode);
  if (!normalized) {
    return [...options];
  }
  const alreadyPresent = options.some(
    (option) => normalizeCurrencyCode(option.value) === normalized,
  );
  if (alreadyPresent) {
    return [...options];
  }
  return [...options, { value: normalized, label: normalized }];
};

export const resolveCommunityCurrencyOptions = ({
  communityId,
  payoutStatus,
  isLoading,
  isError,
  freeLabel,
  preservedCurrencies = [],
}: CurrencyOptionsInput): ResolvedCurrencyOptions => {
  const hasCommunity = Boolean(communityId);
  const effectiveLoading = hasCommunity && isLoading;
  const hasVerifiedStatus =
    hasCommunity &&
    payoutStatus?.verificationState === VerificationState.verified;

  const verifiedCurrencies = hasVerifiedStatus
    ? (payoutStatus?.currencies ?? [])
        .map(normalizeCurrencyCode)
        .filter((code) => code.length > 0)
    : [];

  const uniqueCurrencies: string[] = [];
  const seen = new Set<string>();
  const addCurrency = (code: string) => {
    const normalized = normalizeCurrencyCode(code);
    if (!normalized || seen.has(normalized)) {
      return;
    }
    seen.add(normalized);
    uniqueCurrencies.push(normalized);
  };

  verifiedCurrencies.forEach(addCurrency);
  preservedCurrencies.forEach(addCurrency);

  const options: CurrencyOption[] = [
    { value: "", label: freeLabel },
    ...uniqueCurrencies.map((code) => ({ value: code, label: code })),
  ];

  const canEditPaidPrices =
    hasCommunity && !effectiveLoading && verifiedCurrencies.length > 0;
  // Treat cached verified data as valid even if a background refetch fails.
  const effectiveError =
    hasCommunity && isError && !hasVerifiedStatus && !effectiveLoading;
  const isStripeUnconfigured =
    hasCommunity && !effectiveLoading && !effectiveError && !canEditPaidPrices;

  return {
    options,
    isLoading: effectiveLoading,
    isError: effectiveError,
    isStripeUnconfigured,
    canEditPaidPrices,
  };
};

export const shouldDisablePriceInputs = ({
  parentDisabled,
  isLoading,
  isError,
  canEditPaidPrices,
  currentAmountMinor,
  currentCurrencyCode,
}: {
  parentDisabled: boolean;
  isLoading: boolean;
  isError: boolean;
  canEditPaidPrices: boolean;
  currentAmountMinor: bigint;
  currentCurrencyCode: string;
}): { amountDisabled: boolean; currencyDisabled: boolean } => {
  if (parentDisabled || isLoading || isError) {
    return { amountDisabled: true, currencyDisabled: true };
  }

  if (canEditPaidPrices) {
    return { amountDisabled: false, currencyDisabled: false };
  }

  const hasStoredPaidPrice =
    currentAmountMinor > BigInt(0) ||
    normalizeCurrencyCode(currentCurrencyCode).length > 0;

  // When Stripe is definitively unconfigured on an existing paid event,
  // keep the stored price intact (never auto-wipe) while letting the organizer
  // explicitly switch the currency selector to Free if they choose to.
  return {
    amountDisabled: true,
    currencyDisabled: !hasStoredPaidPrice,
  };
};

export const applyExplicitCurrencySelection = (
  nextCurrencyCode: string,
  currentAmountMinor: bigint,
): { currencyCode: string; amountMinor: bigint } => {
  const normalized = normalizeCurrencyCode(nextCurrencyCode);
  if (!normalized) {
    return { currencyCode: "", amountMinor: BigInt(0) };
  }
  return { currencyCode: normalized, amountMinor: currentAmountMinor };
};
