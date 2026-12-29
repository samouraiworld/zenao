"use client";

import { useMemo } from "react";
import { UseFormReturn, useWatch } from "react-hook-form";
import { useTranslations } from "next-intl";
import { FormField } from "@/components/shadcn/form";
import { Input } from "@/components/shadcn/input";
import { FormFieldInputCurrency } from "@/components/widgets/form/form-field-input-currency";
import { FormFieldInputPriceNumber } from "@/components/widgets/form/form-field-input-price-number";
import {
  applyExplicitCurrencySelection,
  type CurrencyOption,
  preserveExistingCurrencyOption,
  shouldDisablePriceInputs,
} from "@/lib/pricing";
import { cn } from "@/lib/tailwind";
import { EventFormSchemaType } from "@/types/schemas";

export type { CurrencyOption };

type PriceFieldSetProps = {
  form: UseFormReturn<EventFormSchemaType>;
  groupIndex: number;
  priceIndex: number;
  currencyOptions: CurrencyOption[];
  disabled?: boolean;
  isPayoutLoading?: boolean;
  isPayoutError?: boolean;
  canEditPaidPrices?: boolean;
  className?: string;
};

export const PriceFieldSet = ({
  form,
  groupIndex,
  priceIndex,
  currencyOptions,
  disabled = false,
  isPayoutLoading = false,
  isPayoutError = false,
  canEditPaidPrices,
  className,
}: PriceFieldSetProps) => {
  const t = useTranslations("eventForm");

  const emptyOptionValue = "__free__";
  const amountName =
    `pricesGroups.${groupIndex}.prices.${priceIndex}.amountMinor` as const;
  const currencyName =
    `pricesGroups.${groupIndex}.prices.${priceIndex}.currencyCode` as const;
  const priceIdName =
    `pricesGroups.${groupIndex}.prices.${priceIndex}.id` as const;
  const paymentAccountIdName =
    `pricesGroups.${groupIndex}.prices.${priceIndex}.paymentAccountId` as const;

  const currentCurrencyCode =
    useWatch({ control: form.control, name: currencyName }) ?? "";
  const rawAmountMinor = useWatch({ control: form.control, name: amountName });
  const currentAmountMinor = useMemo(() => {
    if (typeof rawAmountMinor === "bigint") return rawAmountMinor;
    if (typeof rawAmountMinor === "number")
      return BigInt(Math.trunc(rawAmountMinor));
    if (typeof rawAmountMinor === "string" && rawAmountMinor !== "") {
      return BigInt(rawAmountMinor);
    }
    return BigInt(0);
  }, [rawAmountMinor]);

  const effectiveCurrencyOptions = useMemo(
    () => preserveExistingCurrencyOption(currencyOptions, currentCurrencyCode),
    [currencyOptions, currentCurrencyCode],
  );

  const resolvedCanEditPaidPrices =
    canEditPaidPrices ?? currencyOptions.length >= 2;
  const { amountDisabled, currencyDisabled } = shouldDisablePriceInputs({
    parentDisabled: disabled,
    isLoading: isPayoutLoading,
    isError: isPayoutError,
    canEditPaidPrices: resolvedCanEditPaidPrices,
    currentAmountMinor,
    currentCurrencyCode,
  });

  return (
    <div className={cn("grid gap-4 md:grid-cols-2", className)}>
      <FormFieldInputPriceNumber
        control={form.control}
        name={amountName}
        currencyName={currencyName}
        className="w-full"
        label={t("price-label")}
        placeholder={t("price-placeholder")}
        disabled={amountDisabled}
      />
      <FormFieldInputCurrency
        control={form.control}
        name={currencyName}
        label={t("currency-label")}
        emptyValue={emptyOptionValue}
        currencyOptions={effectiveCurrencyOptions}
        disabled={currencyDisabled}
        onValueChange={(nextCurrency) => {
          const updated = applyExplicitCurrencySelection(
            nextCurrency,
            currentAmountMinor,
          );
          if (updated.amountMinor !== currentAmountMinor) {
            form.setValue(amountName, updated.amountMinor, {
              shouldDirty: true,
              shouldValidate: true,
            });
          }
        }}
      />

      <FormField
        control={form.control}
        name={priceIdName}
        render={({ field }) => <Input type="hidden" {...field} />}
      />
      <FormField
        control={form.control}
        name={paymentAccountIdName}
        render={({ field }) => <Input type="hidden" {...field} />}
      />
    </div>
  );
};
