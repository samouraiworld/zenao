import { useMemo } from "react";
import { useTranslations } from "next-intl";
import { useQuery } from "@tanstack/react-query";
import { useAuth } from "@clerk/nextjs";
import {
  applyExplicitCurrencySelection,
  type CurrencyOption,
  type CurrencyOptionsInput,
  PayoutState,
  type PayoutStatusSnapshot,
  preserveExistingCurrencyOption,
  resolveCommunityCurrencyOptions,
  type ResolvedCurrencyOptions,
  shouldDisablePriceInputs,
  VerificationState,
} from "./pricing-currency";
import {
  currencyFormStep,
  currencyMinorUnit,
  formatPrice,
  fromMinorUnits,
  toMinorUnits,
} from "./pricing-format";
import { communityPayoutStatus } from "@/lib/queries/community";

export {
  applyExplicitCurrencySelection,
  currencyFormStep,
  currencyMinorUnit,
  formatPrice,
  fromMinorUnits,
  PayoutState,
  preserveExistingCurrencyOption,
  resolveCommunityCurrencyOptions,
  shouldDisablePriceInputs,
  toMinorUnits,
  VerificationState,
};
export type {
  CurrencyOption,
  CurrencyOptionsInput,
  PayoutStatusSnapshot,
  ResolvedCurrencyOptions,
};

export const useCurrencyOptionsForCommunity = (
  communityId: string | null,
  preservedCurrencies?: readonly string[],
): ResolvedCurrencyOptions => {
  const { getToken } = useAuth();
  const {
    data: payoutStatus,
    isLoading,
    isError,
  } = useQuery({
    ...communityPayoutStatus(communityId ?? "", getToken),
    enabled: !!communityId,
  });

  const t = useTranslations("eventForm");

  return useMemo(
    () =>
      resolveCommunityCurrencyOptions({
        communityId,
        payoutStatus,
        isLoading: !!communityId && isLoading,
        isError: !!communityId && isError,
        freeLabel: t("currency-free-option"),
        preservedCurrencies,
      }),
    [communityId, payoutStatus, isLoading, isError, t, preservedCurrencies],
  );
};
