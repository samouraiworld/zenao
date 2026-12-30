"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useTranslations } from "next-intl";
import { Alert, AlertDescription, AlertTitle } from "@/components/shadcn/alert";
import { Button } from "@/components/shadcn/button";
import Text from "@/components/widgets/texts/text";
import { cn } from "@/lib/tailwind";
import { useConfirmTicketPayment } from "@/lib/mutations/confirm-ticket-payment";

type BannerStatus =
  | "idle"
  | "processing"
  | "checking"
  | "success"
  | "pending"
  | "canceled"
  | "error";

const processingDelayMs = [1_000, 10_000, 20_000];

export function PaymentStatusBanner() {
  const searchParams = useSearchParams();
  const checkout = searchParams.get("checkout");
  const orderId = searchParams.get("order_id") ?? "";
  const sessionId = searchParams.get("session_id") ?? "";

  const shouldShow =
    checkout === "success" || checkout === "cancel" || !!orderId;
  const [status, setStatus] = useState<BannerStatus>("idle");
  const [receiptReference, setReceiptReference] = useState<string>("");
  const t = useTranslations("event.payment-status-banner");
  const { confirmPayment } = useConfirmTicketPayment();
  const scheduledRef = useRef<number[] | null>(null);
  const activeRunIdRef = useRef<number>(0);
  const completedRef = useRef<boolean>(false);
  const inFlightRef = useRef<boolean>(false);

  const clearScheduled = useCallback(() => {
    scheduledRef.current?.forEach((timer) => window.clearTimeout(timer));
    scheduledRef.current = null;
  }, []);

  const confirmStatus = useCallback(async () => {
    if (!orderId) {
      setStatus("error");
      return;
    }
    if (completedRef.current || inFlightRef.current) {
      return;
    }
    const runId = activeRunIdRef.current;
    inFlightRef.current = true;
    setStatus("checking");
    try {
      const response = await confirmPayment({
        orderId,
        checkoutSessionId: sessionId || undefined,
      });
      if (runId !== activeRunIdRef.current) {
        return;
      }
      const responseStatus = response.status;
      if (responseStatus === "success") {
        completedRef.current = true;
        setReceiptReference(response.receiptReference ?? "");
        setStatus("success");
        clearScheduled();
        return;
      }
      if (responseStatus === "pending") {
        setStatus("pending");
        return;
      }
      setStatus("error");
    } catch {
      if (runId !== activeRunIdRef.current) {
        return;
      }
      setStatus("error");
    } finally {
      if (runId === activeRunIdRef.current) {
        inFlightRef.current = false;
      }
    }
  }, [clearScheduled, confirmPayment, orderId, sessionId]);

  const confirmStatusRef = useRef(confirmStatus);
  confirmStatusRef.current = confirmStatus;

  useEffect(() => {
    activeRunIdRef.current += 1;
    completedRef.current = false;
    inFlightRef.current = false;
    clearScheduled();

    if (!shouldShow) {
      setStatus("idle");
      return;
    }
    if (checkout === "cancel") {
      setStatus("canceled");
      return;
    }
    if (!orderId) {
      setStatus("error");
      return;
    }

    setStatus("processing");
    scheduledRef.current = processingDelayMs.map((delay) =>
      window.setTimeout(() => {
        void confirmStatusRef.current();
      }, delay),
    );

    return () => {
      activeRunIdRef.current += 1;
      clearScheduled();
    };
  }, [checkout, clearScheduled, orderId, sessionId, shouldShow]);

  if (!shouldShow || status === "idle") {
    return null;
  }

  const styles = {
    processing:
      "border-amber-200 bg-amber-50 text-amber-900 dark:border-amber-900/50 dark:bg-amber-950/40 dark:text-amber-100",
    checking:
      "border-amber-200 bg-amber-50 text-amber-900 dark:border-amber-900/50 dark:bg-amber-950/40 dark:text-amber-100",
    success:
      "border-emerald-200 bg-emerald-50 text-emerald-900 dark:border-emerald-900/50 dark:bg-emerald-950/40 dark:text-emerald-100",
    pending:
      "border-slate-200 bg-slate-50 text-slate-900 dark:border-border dark:bg-secondary dark:text-foreground",
    canceled:
      "border-red-200 bg-red-50 text-red-900 dark:border-red-900/50 dark:bg-red-950/40 dark:text-red-100",
    error:
      "border-red-200 bg-red-50 text-red-900 dark:border-red-900/50 dark:bg-red-950/40 dark:text-red-100",
  } as const;

  const className = styles[status];
  const statusContent: Record<
    BannerStatus,
    {
      alertTitle: string;
      alertDescription: string;
      buttonTitle?: string;
      buttonAction?: () => void;
    }
  > = {
    idle: {
      alertTitle: "",
      alertDescription: "",
    },
    processing: {
      alertTitle: t("processing-title"),
      alertDescription: t("processing-description"),
    },
    checking: {
      alertTitle: t("checking-title"),
      alertDescription: t("checking-description"),
    },
    success: {
      alertTitle: t("success-title"),
      alertDescription: t("success-description"),
    },
    pending: {
      alertTitle: t("pending-title"),
      alertDescription: t("pending-description"),
      buttonTitle: t("pending-button"),
      buttonAction: confirmStatus,
    },
    canceled: {
      alertTitle: t("canceled-title"),
      alertDescription: t("canceled-description"),
    },
    error: {
      alertTitle: t("error-title"),
      alertDescription: t("error-description"),
      buttonTitle: t("error-button"),
      buttonAction: confirmStatus,
    },
  };

  const content = statusContent[status];

  return (
    <Alert className={cn("mb-6", className)}>
      <AlertTitle className="text-base">{content.alertTitle}</AlertTitle>
      <AlertDescription>
        {status === "success" ? (
          <div className="flex flex-col gap-2">
            <Text variant="secondary">{content.alertDescription}</Text>
            {receiptReference ? (
              <Text variant="secondary" size="sm" className="font-mono">
                {t("receipt-reference")}: {receiptReference}
              </Text>
            ) : null}
            {orderId ? (
              <Link href={`/order/${orderId}`} className="w-fit">
                <Button variant="outline" size="sm">
                  {t("view-order")}
                </Button>
              </Link>
            ) : null}
          </div>
        ) : (
          <div className="flex flex-col gap-2">
            <Text variant="secondary">{content.alertDescription}</Text>
            {content.buttonTitle ? (
              <div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={content.buttonAction}
                >
                  {content.buttonTitle}
                </Button>
              </div>
            ) : null}
          </div>
        )}
      </AlertDescription>
    </Alert>
  );
}
