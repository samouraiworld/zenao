"use client";

import { useEffect } from "react";
import { useQueryErrorResetBoundary } from "@tanstack/react-query";
import { useTranslations } from "next-intl";
import { Button } from "@/components/shadcn/button";
import { captureException } from "@/lib/report";

export default function DashboardError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  const t = useTranslations("error");
  const { reset: resetQueries } = useQueryErrorResetBoundary();

  useEffect(() => {
    captureException(error);
  }, [error]);

  return (
    <div
      className="flex-grow h-full flex items-center justify-center p-4"
      role="alert"
    >
      <div className="max-w-md w-full text-center">
        <h1 className="text-2xl font-bold mb-4">
          {t("oops-something-went-wrong")}
        </h1>
        <p className="mb-6">{t("unexpected-error-occurred")}</p>
        <Button
          onClick={() => {
            resetQueries();
            reset();
          }}
        >
          {t("retry-button")}
        </Button>
      </div>
    </div>
  );
}
