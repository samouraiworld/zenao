"use client";

import { useTranslations } from "next-intl";
import Link from "next/link";
import { Check } from "lucide-react";
import { Button } from "@/components/shadcn/button";

export default function UpgradePlan({ currentPlan }: { currentPlan: string }) {
  const t = useTranslations("dashboard.upgradePlan");

  return (
    <div className="w-full max-w-2xl rounded-lg border bg-card p-6 text-card-foreground shadow-sm">
      <div className="mb-2 flex items-center gap-2">
        <span className="rounded bg-primary px-2 py-0.5 text-xs font-semibold text-primary-foreground">
          {t("badge")}
        </span>
        <h2 className="text-lg font-semibold">{t("title")}</h2>
      </div>
      <p className="mb-6 text-sm text-muted-foreground">
        {t("subtitle", { currentPlan })}
      </p>

      <div className="grid gap-4 sm:grid-cols-2">
        <div className="rounded-md border p-4">
          <h3 className="mb-1 font-medium">{t("free-title")}</h3>
          <p className="mb-3 text-sm text-muted-foreground">
            {t("free-description")}
          </p>
          <p className="text-sm font-medium">{t("free-price")}</p>
        </div>

        <div className="rounded-md border border-primary p-4">
          <h3 className="mb-1 font-medium">{t("pro-title")}</h3>
          <p className="mb-3 text-sm text-muted-foreground">
            {t("pro-description")}
          </p>
          <ul className="mb-3 space-y-1 text-sm">
            <li className="flex items-center gap-2">
              <Check className="size-4 shrink-0" />
              {t("pro-feature-teams")}
            </li>
            <li className="flex items-center gap-2">
              <Check className="size-4 shrink-0" />
              {t("pro-feature-broadcast")}
            </li>
            <li className="flex items-center gap-2">
              <Check className="size-4 shrink-0" />
              {t("pro-feature-support")}
            </li>
          </ul>
          <p className="text-sm font-medium">{t("pro-price")}</p>
        </div>
      </div>

      <div className="mt-6">
        <Link
          href="https://discord.gg/TkpJgp9zjK"
          target="_blank"
          rel="noopener noreferrer"
        >
          <Button>{t("contact-us")}</Button>
        </Link>
      </div>
    </div>
  );
}
