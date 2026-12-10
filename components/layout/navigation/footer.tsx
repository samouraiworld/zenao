"use client";

import * as Sentry from "@sentry/nextjs";
import { GithubIcon, TwitterIcon } from "lucide-react";
import { useTranslations } from "next-intl";
import React, { useEffect, useState } from "react";
import Link from "next/link";
import Text from "@/components/widgets/texts/text";
import { Button } from "@/components/shadcn/button";
import { Discord } from "@/components/widgets/icons";

export const Footer = () => {
  const t = useTranslations("navigation");

  const [feedback, setFeedback] =
    useState<ReturnType<typeof Sentry.getFeedback>>(undefined);

  // Read `getFeedback` on the client only, to avoid hydration errors during server rendering
  useEffect(() => {
    setFeedback(Sentry.getFeedback());
  }, []);

  return (
    <footer className="standalone:hidden w-full border-t border-border/60 bg-background/60">
      <div className="mx-auto flex max-w-6xl flex-col items-center gap-4 px-4 py-6 sm:flex-row sm:justify-between sm:px-6">
        <div className="flex flex-col items-center gap-2 sm:flex-row sm:gap-5">
          <Text size="sm" variant="secondary">
            {t("footer.tagline")}
          </Text>
          <div className="flex items-center gap-4 text-sm">
            <Link
              href="/manifesto"
              className="text-secondary-color transition-colors hover:text-primary-color"
            >
              {t("manifesto")}
            </Link>
            <Link
              href="/blog"
              className="text-secondary-color transition-colors hover:text-primary-color"
            >
              {t("blog")}
            </Link>
          </div>
        </div>
        <div className="flex flex-row items-center gap-4 sm:gap-5">
          {!!feedback && (
            <Button
              variant="link"
              className="h-fit p-0"
              onClick={async () => {
                const form = await feedback.createForm();
                form.appendToDom();
                form.open();
              }}
            >
              <Text size="sm" variant="secondary" id="report-btn">
                {t("footer.report-bug")}
              </Text>
            </Button>
          )}
          <Link
            href="https://x.com/zenaoHQ"
            target="_blank"
            rel="noopener noreferrer"
            aria-label={t("footer.social-x")}
          >
            <TwitterIcon className="h-5 w-5 text-secondary-color transition-colors hover:text-primary-color" />
          </Link>
          <Link
            href="https://github.com/samouraiworld/zenao"
            target="_blank"
            rel="noopener noreferrer"
            aria-label={t("footer.social-github")}
          >
            <GithubIcon className="h-5 w-5 text-secondary-color transition-colors hover:text-primary-color" />
          </Link>
          <Link
            href="https://discord.gg/TkpJgp9zjK"
            target="_blank"
            rel="noopener noreferrer"
            aria-label={t("footer.social-discord")}
          >
            <Discord className="h-5 w-5 text-secondary-color transition-colors hover:text-primary-color" />
          </Link>
        </div>
      </div>
    </footer>
  );
};
