import Link from "next/link";
import Image from "next/image";
import { getLocale, getTranslations } from "next-intl/server";
import { ArrowUpRight, Check, Sparkles } from "lucide-react";
import { Button } from "@/components/shadcn/button";
import { GenerativeEventPoster } from "@/components/widgets/generative/generative-event-poster";
import Heading from "@/components/widgets/texts/heading";
import Text from "@/components/widgets/texts/text";
import {
  DEFAULT_PRICING_POLICY,
  PricingPolicy,
  calculatePlatformFeeMinor,
  clampFeeBps,
  formatFeeBpsPercent,
} from "@/lib/pricing-policy";
import { zenaoClient } from "@/lib/zenao-client";

async function fetchPricingPolicy(): Promise<PricingPolicy> {
  try {
    const res = await zenaoClient.getPricingPolicy(
      {},
      { signal: AbortSignal.timeout(400) },
    );
    return {
      platformFeeBps: clampFeeBps(res.platformFeeBps),
      paidEventsEnabled: res.paidEventsEnabled,
      freeEventsFeeBps: clampFeeBps(res.freeEventsFeeBps),
      supportedCurrencies:
        res.supportedCurrencies.length > 0
          ? res.supportedCurrencies
          : DEFAULT_PRICING_POLICY.supportedCurrencies,
    };
  } catch {
    return DEFAULT_PRICING_POLICY;
  }
}

export default async function Home() {
  const [t, tImages, locale, policy] = await Promise.all([
    getTranslations("home"),
    getTranslations("images"),
    getLocale(),
    fetchPricingPolicy(),
  ]);

  const paidRateFormatted = formatFeeBpsPercent(policy.platformFeeBps, locale);
  const freeRateFormatted = formatFeeBpsPercent(
    policy.freeEventsFeeBps,
    locale,
  );
  const exampleTicketMinor = BigInt(2500);
  const exampleFeeMinor = calculatePlatformFeeMinor(
    exampleTicketMinor,
    policy.platformFeeBps,
  );
  const exampleFeeFormatted = new Intl.NumberFormat(locale, {
    style: "currency",
    currency: "EUR",
  }).format(Number(exampleFeeMinor) / 100);

  const capabilities = [
    {
      index: "01",
      title: t("cap-1-title"),
      description: t("cap-1-desc"),
    },
    {
      index: "02",
      title: t("cap-2-title"),
      description: t("cap-2-desc"),
    },
    {
      index: "03",
      title: t("cap-3-title"),
      description: t("cap-3-desc"),
    },
  ];

  return (
    <div className="w-full">
      <div className="mx-auto w-full max-w-6xl px-4 sm:px-6 lg:px-8 pt-10 pb-20 flex flex-col gap-16 sm:gap-24">
        {/* Hero section — Lu.ma clarity × Kodera architectural discipline */}
        <section className="grid grid-cols-1 lg:grid-cols-12 gap-10 lg:gap-12 items-center">
          <div className="lg:col-span-7 flex flex-col items-start gap-6">
            <div className="inline-flex items-center gap-3">
              <div className="rounded-xl border border-border bg-card p-1.5 shadow-sm">
                <Image
                  src="/zenao-logo.png"
                  alt={tImages("zenao-logo")}
                  width={44}
                  height={44}
                  className="rounded-lg"
                />
              </div>
              <span className="inline-flex items-center gap-2 rounded-full border border-border bg-card px-3 py-1 font-mono text-xs tracking-wider text-muted-foreground">
                <span
                  aria-hidden="true"
                  className="h-2 w-2 rounded-full bg-[#E8451C]"
                />
                {t("eyebrow")}
              </span>
            </div>

            <Heading
              level={1}
              size="4xl"
              className="text-4xl sm:text-5xl lg:text-[54px] font-semibold tracking-tight leading-[1.06] text-foreground max-w-xl"
            >
              {t("main-text")}
            </Heading>

            <Text
              variant="secondary"
              size="lg"
              className="max-w-lg text-base sm:text-lg leading-relaxed"
            >
              {t("secondary-text")}
            </Text>

            <div className="flex flex-wrap items-center gap-3 pt-1">
              <Link href="/dashboard/event/create">
                <Button
                  size="lg"
                  className="h-11 px-6 rounded-lg font-medium gap-2"
                >
                  {t("button")}
                  <ArrowUpRight className="w-4 h-4" />
                </Button>
              </Link>
              <Link href="/tickets">
                <Button
                  size="lg"
                  variant="outline"
                  className="h-11 px-5 rounded-lg font-medium border-border bg-card hover:bg-secondary/60"
                >
                  {t("secondary-cta")}
                </Button>
              </Link>
            </div>
          </div>

          {/* Live architectural specimen */}
          <div className="lg:col-span-5">
            <div className="rounded-2xl border border-border bg-card overflow-hidden shadow-sm">
              <div className="relative aspect-[16/10] w-full overflow-hidden border-b border-border">
                <GenerativeEventPoster
                  seed="zenao-kodera-specimen-2026"
                  label={t("specimen-title")}
                  className="w-full h-full"
                />
              </div>
              <div className="p-5 flex flex-col gap-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-mono text-xs uppercase tracking-wider text-muted-foreground whitespace-nowrap">
                    {t("specimen-kicker")}
                  </span>
                  <span className="inline-flex items-center gap-1.5 rounded-full border border-border bg-background px-2.5 py-0.5 font-mono text-xs text-foreground whitespace-nowrap">
                    <Sparkles className="w-3 h-3 text-[#E8451C]" />
                    {t("specimen-status")}
                  </span>
                </div>
                <Heading level={2} size="lg" className="font-semibold">
                  {t("specimen-title")}
                </Heading>
                <p className="font-mono text-xs text-muted-foreground">
                  {t("specimen-meta")}
                </p>
              </div>
            </div>
          </div>
        </section>

        {/* Three hairline capabilities */}
        <section className="grid grid-cols-1 md:grid-cols-3 border border-border rounded-2xl bg-card divide-y md:divide-y-0 md:divide-x divide-border overflow-hidden">
          {capabilities.map((cap) => (
            <div key={cap.index} className="p-6 sm:p-7 flex flex-col gap-3">
              <span className="font-mono text-xs text-muted-foreground">
                {cap.index}
              </span>
              <Heading level={3} size="default" className="font-semibold">
                {cap.title}
              </Heading>
              <Text variant="secondary" size="sm" className="leading-relaxed">
                {cap.description}
              </Text>
            </div>
          ))}
        </section>

        {/* Fee-only pricing specification */}
        <section className="flex flex-col gap-8">
          <div className="flex flex-col gap-3 max-w-2xl">
            <span className="font-mono text-xs uppercase tracking-wider text-[var(--vermilion-text)]">
              {t("pricing-kicker")}
            </span>
            <Heading
              level={2}
              size="3xl"
              className="font-semibold tracking-tight"
            >
              {t("pricing-title")}
            </Heading>
            <Text variant="secondary" className="leading-relaxed">
              {t("pricing-subtitle")}
            </Text>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
            <div className="rounded-2xl border border-border bg-card p-6 sm:p-8 flex flex-col justify-between gap-6">
              <div className="flex flex-col gap-3">
                <span className="font-mono text-xs uppercase tracking-wider text-muted-foreground">
                  {t("pricing-free-label")}
                </span>
                <p className="text-4xl font-semibold tracking-tight text-foreground">
                  {freeRateFormatted}
                </p>
                <Text variant="secondary" size="sm" className="leading-relaxed">
                  {t("pricing-free-desc")}
                </Text>
              </div>
              <div className="flex items-center gap-2 font-mono text-xs text-foreground">
                <Check className="w-4 h-4 text-[#E8451C]" />
                <span>{t("manifesto-quote")}</span>
              </div>
            </div>

            <div className="rounded-2xl border border-border bg-card p-6 sm:p-8 flex flex-col justify-between gap-6">
              <div className="flex flex-col gap-3">
                <span className="font-mono text-xs uppercase tracking-wider text-muted-foreground">
                  {t("pricing-paid-label")}
                </span>
                <p className="text-3xl sm:text-4xl font-semibold tracking-tight text-foreground">
                  {policy.paidEventsEnabled
                    ? t("pricing-paid-rate", { fee: paidRateFormatted })
                    : t("pricing-paid-rate-disabled")}
                </p>
                <Text variant="secondary" size="sm" className="leading-relaxed">
                  {!policy.paidEventsEnabled
                    ? t("pricing-paid-desc-inactive")
                    : policy.platformFeeBps > 0
                      ? t("pricing-paid-desc-active", {
                          exampleFee: exampleFeeFormatted,
                        })
                      : t("pricing-paid-desc-zero-fee")}
                </Text>
              </div>
              <div className="flex flex-wrap items-center gap-2 pt-2 border-t border-border">
                <span className="font-mono text-xs text-muted-foreground mr-1">
                  {t("pricing-currencies-label")}
                </span>
                {policy.supportedCurrencies.map((currency) => (
                  <span
                    key={currency}
                    className="rounded-md border border-border bg-background px-2 py-0.5 font-mono text-xs text-foreground"
                  >
                    {currency.toUpperCase()}
                  </span>
                ))}
              </div>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}
