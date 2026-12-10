import Link from "next/link";
import { useTranslations } from "next-intl";
import {
  ArrowRight,
  CalendarCheck,
  Check,
  CreditCard,
  QrCode,
  ShieldCheck,
  Sparkles,
  Zap,
} from "lucide-react";
import { Button } from "@/components/shadcn/button";
import { Badge } from "@/components/shadcn/badge";
import { LazyInstallButton } from "@/components/widgets/buttons/pwa-install-button";

export function LandingPage() {
  const t = useTranslations("home");

  const pillars = [
    {
      icon: Zap,
      title: t("pillar-speed-title"),
      description: t("pillar-speed-desc"),
    },
    {
      icon: CreditCard,
      title: t("pillar-payments-title"),
      description: t("pillar-payments-desc"),
    },
    {
      icon: ShieldCheck,
      title: t("pillar-sovereignty-title"),
      description: t("pillar-sovereignty-desc"),
    },
  ];

  const steps = [
    {
      number: "01",
      icon: Sparkles,
      title: t("step-create-title"),
      description: t("step-create-desc"),
    },
    {
      number: "02",
      icon: CalendarCheck,
      title: t("step-share-title"),
      description: t("step-share-desc"),
    },
    {
      number: "03",
      icon: QrCode,
      title: t("step-checkin-title"),
      description: t("step-checkin-desc"),
    },
  ];

  const pricingTiers = [
    {
      name: t("pricing-free-name"),
      price: t("pricing-free-price"),
      caption: t("pricing-free-caption"),
      features: [
        t("pricing-free-f1"),
        t("pricing-free-f2"),
        t("pricing-free-f3"),
      ],
      highlight: false,
      badge: null,
    },
    {
      name: t("pricing-paid-name"),
      price: t("pricing-paid-price"),
      caption: t("pricing-paid-caption"),
      features: [
        t("pricing-paid-f1"),
        t("pricing-paid-f2"),
        t("pricing-paid-f3"),
      ],
      highlight: true,
      badge: t("pricing-paid-badge"),
    },
    {
      name: t("pricing-pro-name"),
      price: t("pricing-pro-price"),
      caption: t("pricing-pro-caption"),
      features: [t("pricing-pro-f1"), t("pricing-pro-f2"), t("pricing-pro-f3")],
      highlight: false,
      badge: t("pricing-pro-badge"),
    },
  ];

  return (
    <main className="relative overflow-hidden">
      {/* Subtle warm atmospheric glow */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 -top-24 -z-10 flex justify-center overflow-hidden"
      >
        <div className="h-[340px] w-[760px] rounded-full bg-[#EC7E17]/15 blur-3xl dark:bg-[#EC7E17]/10" />
      </div>

      {/* Hero Section */}
      <section className="mx-auto max-w-6xl px-4 pb-16 pt-12 sm:px-6 sm:pb-24 sm:pt-20">
        <div className="grid items-center gap-12 lg:grid-cols-12 lg:gap-10">
          <div className="flex flex-col items-start gap-6 lg:col-span-7">
            <Badge
              variant="secondary"
              className="rounded-full border border-border/80 bg-card/80 px-3.5 py-1 text-xs font-medium tracking-wide text-foreground backdrop-blur-sm"
            >
              {t("hero-badge")}
            </Badge>

            <h1 className="text-balance text-4xl font-bold tracking-tight text-foreground sm:text-5xl lg:text-6xl lg:leading-[1.06]">
              {t("main-text")}
            </h1>

            <p className="max-w-xl text-pretty text-base leading-relaxed text-muted-foreground sm:text-lg">
              {t("hero-subtitle")}
            </p>

            <div className="flex flex-wrap items-center gap-3 pt-1">
              <Button
                asChild
                size="lg"
                className="h-12 rounded-full bg-primary px-7 text-sm font-semibold text-primary-foreground shadow-sm transition-transform hover:scale-[1.01]"
              >
                <Link href="/dashboard/event/create">
                  {t("button")}
                  <ArrowRight className="h-4 w-4" />
                </Link>
              </Button>

              <Button
                asChild
                variant="outline"
                size="lg"
                className="h-12 rounded-full px-6 text-sm font-medium"
              >
                <a href="#how-it-works">{t("cta-how-it-works")}</a>
              </Button>
            </div>

            <div className="flex items-center gap-4 pt-1">
              <div className="h-[2.25rem] flex items-center">
                <LazyInstallButton />
              </div>
              <span className="text-xs text-muted-foreground">
                {t("hero-no-card")}
              </span>
            </div>
          </div>

          {/* Editorial Product Pass Preview Card */}
          <div className="lg:col-span-5">
            <div className="relative mx-auto max-w-md rounded-3xl border border-border/80 bg-card/90 p-5 shadow-xl backdrop-blur-sm">
              <div className="mb-4 flex items-center justify-between text-xs text-muted-foreground">
                <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                  <span
                    aria-hidden="true"
                    className="h-2 w-2 rounded-full bg-main"
                  />
                  {t("preview-kicker")}
                </span>
                <span className="rounded-full bg-secondary px-2.5 py-0.5 font-medium text-foreground">
                  {t("preview-status")}
                </span>
              </div>

              <div className="overflow-hidden rounded-2xl border border-border/70 bg-gradient-to-br from-[#EC7E17]/20 via-background to-secondary p-5">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-semibold uppercase tracking-wider text-amber-800 dark:text-amber-400">
                    {t("preview-date")}
                  </span>
                  <span className="rounded-full bg-background/80 px-2.5 py-0.5 text-xs font-medium text-foreground">
                    {t("preview-price")}
                  </span>
                </div>
                <p className="mt-3 text-xl font-bold tracking-tight text-foreground">
                  {t("preview-title")}
                </p>
                <p className="mt-1 text-sm text-foreground/80">
                  {t("preview-location")}
                </p>

                <div className="mt-6 flex items-center justify-between border-t border-border/60 pt-4">
                  <div>
                    <p className="text-xs text-foreground/80">
                      {t("preview-settlement-label")}
                    </p>
                    <p className="text-sm font-semibold text-foreground">
                      {t("preview-settlement-value")}
                    </p>
                  </div>
                  <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-border bg-card shadow-sm">
                    <QrCode className="h-6 w-6 text-foreground" />
                  </div>
                </div>
              </div>

              <div className="mt-4 flex items-center justify-between px-1 text-xs text-muted-foreground">
                <span>{t("preview-footer-left")}</span>
                <span className="font-medium text-foreground">
                  {t("preview-footer-right")}
                </span>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Value Pillars */}
      <section className="border-t border-border/60 bg-card/40">
        <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
          <div className="mb-10 max-w-2xl">
            <h2 className="text-2xl font-bold tracking-tight text-foreground sm:text-3xl">
              {t("pillars-heading")}
            </h2>
            <p className="mt-2 text-base text-muted-foreground">
              {t("secondary-text")}
            </p>
          </div>

          <div className="grid gap-6 md:grid-cols-3">
            {pillars.map((pillar) => (
              <div
                key={pillar.title}
                className="flex flex-col gap-3 rounded-2xl border border-border/80 bg-card p-6 shadow-sm"
              >
                <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-[#EC7E17]/15 text-amber-700 dark:text-amber-400">
                  <pillar.icon className="h-5 w-5" />
                </div>
                <h3 className="text-lg font-semibold text-foreground">
                  {pillar.title}
                </h3>
                <p className="text-sm leading-relaxed text-muted-foreground">
                  {pillar.description}
                </p>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* How It Works */}
      <section
        id="how-it-works"
        className="scroll-mt-20 border-t border-border/60"
      >
        <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
          <div className="mb-10 max-w-2xl">
            <h2 className="text-2xl font-bold tracking-tight text-foreground sm:text-3xl">
              {t("steps-heading")}
            </h2>
            <p className="mt-2 text-base text-muted-foreground">
              {t("steps-subtitle")}
            </p>
          </div>

          <div className="grid gap-6 md:grid-cols-3">
            {steps.map((step) => (
              <div
                key={step.number}
                className="relative flex flex-col gap-3 rounded-2xl border border-border/80 bg-card/70 p-6"
              >
                <div className="flex items-center justify-between">
                  <span className="font-mono text-xs font-semibold text-amber-700 dark:text-amber-400">
                    {step.number}
                  </span>
                  <step.icon className="h-4 w-4 text-muted-foreground" />
                </div>
                <h3 className="text-lg font-semibold text-foreground">
                  {step.title}
                </h3>
                <p className="text-sm leading-relaxed text-muted-foreground">
                  {step.description}
                </p>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* Transparent Pricing */}
      <section className="border-t border-border/60 bg-card/40">
        <div className="mx-auto max-w-6xl px-4 py-16 sm:px-6 sm:py-20">
          <div className="mb-10 max-w-2xl">
            <h2 className="text-2xl font-bold tracking-tight text-foreground sm:text-3xl">
              {t("pricing-heading")}
            </h2>
            <p className="mt-2 text-base text-muted-foreground">
              {t("pricing-subtitle")}
            </p>
          </div>

          <div className="grid gap-6 lg:grid-cols-3">
            {pricingTiers.map((tier) => (
              <div
                key={tier.name}
                className={
                  tier.highlight
                    ? "flex flex-col justify-between rounded-2xl border-2 border-[#EC7E17]/70 bg-card p-6 shadow-md"
                    : "flex flex-col justify-between rounded-2xl border border-border/80 bg-card p-6 shadow-sm"
                }
              >
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <h3 className="text-lg font-semibold text-foreground">
                      {tier.name}
                    </h3>
                    {tier.badge && (
                      <Badge
                        variant={tier.highlight ? "default" : "secondary"}
                        className="rounded-full text-xs"
                      >
                        {tier.badge}
                      </Badge>
                    )}
                  </div>

                  <p className="mt-4 text-3xl font-bold tracking-tight text-foreground">
                    {tier.price}
                  </p>
                  <p className="mt-1.5 text-sm text-muted-foreground">
                    {tier.caption}
                  </p>

                  <ul className="mt-6 flex flex-col gap-2.5 border-t border-border/60 pt-5">
                    {tier.features.map((feature) => (
                      <li
                        key={feature}
                        className="flex items-start gap-2.5 text-sm text-foreground"
                      >
                        <Check className="mt-0.5 h-4 w-4 shrink-0 text-amber-700 dark:text-amber-400" />
                        <span>{feature}</span>
                      </li>
                    ))}
                  </ul>
                </div>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* Bottom CTA */}
      <section className="border-t border-border/60">
        <div className="mx-auto max-w-4xl px-4 py-16 text-center sm:px-6 sm:py-20">
          <h2 className="text-balance text-2xl font-bold tracking-tight text-foreground sm:text-4xl">
            {t("bottom-cta-title")}
          </h2>
          <p className="mx-auto mt-3 max-w-xl text-base text-muted-foreground">
            {t("bottom-cta-subtitle")}
          </p>
          <div className="mt-7 flex justify-center">
            <Button
              asChild
              size="lg"
              className="h-12 rounded-full bg-primary px-8 text-sm font-semibold text-primary-foreground shadow-sm"
            >
              <Link href="/dashboard/event/create">
                {t("button")}
                <ArrowRight className="h-4 w-4" />
              </Link>
            </Button>
          </div>
        </div>
      </section>
    </main>
  );
}
