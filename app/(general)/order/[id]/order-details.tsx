"use client";

import Link from "next/link";
import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { useLocale, useTranslations } from "next-intl";
import {
  Carousel,
  CarouselContent,
  CarouselDot,
  CarouselItem,
  CarouselNext,
  CarouselPrevious,
} from "@/components/shadcn/carousel";
import Heading from "@/components/widgets/texts/heading";
import Text from "@/components/widgets/texts/text";
import { Button } from "@/components/shadcn/button";
import { OrderStatusBadge } from "@/components/features/order/order-status-badge";
import { eventOptions } from "@/lib/queries/event";
import { orderDetails } from "@/lib/queries/order";
import { TicketCard } from "@/components/features/ticket/ticket-card";
import { makeLocationFromEvent } from "@/lib/location";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { resolveEventTimezone } from "@/lib/event-location";
import { formatPrice } from "@/lib/pricing";

type OrderDetailsProps = {
  orderId: string;
  initialUserId?: string;
};

export function OrderDetails({ orderId, initialUserId }: OrderDetailsProps) {
  const { getToken, userId, isLoaded } = useAuth();
  const effectiveUserId = isLoaded
    ? (userId ?? null)
    : (userId ?? initialUserId ?? null);
  const t = useTranslations("order");
  const locale = useLocale();

  const {
    data: orderData,
    refetch,
    isFetching,
  } = useSuspenseQuery(
    orderDetails(orderId, getToken, { userId: effectiveUserId }),
  );
  const order = orderData.order;
  const tickets = orderData.tickets ?? [];
  const attendees = orderData.attendees ?? [];
  const hasTickets = tickets.length > 0;
  const normalizedStatus = (order?.status ?? "").trim().toLowerCase();
  const isPaid = normalizedStatus === "success" || hasTickets;
  const isExplicitlyUnpaid =
    !isPaid &&
    (normalizedStatus === "pending" ||
      normalizedStatus === "failed" ||
      normalizedStatus === "expired" ||
      normalizedStatus === "cancelled" ||
      normalizedStatus === "canceled");
  const isStatusUnknown = !isPaid && !isExplicitlyUnpaid;
  const ticketQuantity = hasTickets ? tickets.length : attendees.length;

  const { data: event } = useSuspenseQuery(
    eventOptions(order?.eventId ?? "", { getToken }),
  );
  const eventStarted = Date.now() > Number(event.startDate) * 1000;
  const location = makeLocationFromEvent(event.location);
  const eventTimezone = resolveEventTimezone(location, event.timezone);
  const timezone = useLayoutTimezone(eventTimezone);

  const totalLabel = formatPrice(
    order?.amountMinor ?? 0,
    order?.currencyCode ?? "",
    {
      freeLabel: t("free"),
      locale,
    },
  );

  return (
    <div className="mx-auto flex w-full max-w-2xl flex-col gap-6">
      <div className="text-center">
        <Heading level={1} size="2xl" className="mb-2">
          {t("title")}
        </Heading>
        <Text variant="secondary">{t("subtitle")}</Text>
      </div>

      <div className="rounded-lg border bg-card p-5 shadow-sm">
        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Text className="font-semibold">{t("event-label")}</Text>
            <Link
              href={`/event/${order?.eventId ?? ""}`}
              className="text-sm text-right hover:underline"
              onClick={(e) => e.stopPropagation()}
            >
              {event.title}
            </Link>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Text className="font-semibold">{t("order-id-label")}</Text>
            <Text variant="secondary" size="sm" className="font-mono">
              {order?.orderId ?? ""}
            </Text>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Text className="font-semibold">{t("quantity-label")}</Text>
            <Text variant="secondary">{ticketQuantity}</Text>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Text className="font-semibold">{t("total-label")}</Text>
            <Text variant="secondary">{totalLabel}</Text>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <Text className="font-semibold">{t("status-label")}</Text>
            <OrderStatusBadge
              isPaid={isPaid}
              eventStarted={eventStarted}
              isStatusUnknown={isStatusUnknown}
            />
          </div>
        </div>
      </div>

      {isStatusUnknown ? (
        <div className="rounded-lg border border-border bg-card p-6">
          <div className="flex flex-col gap-4">
            <div className="flex flex-col gap-1">
              <Heading level={2} size="lg">
                {t("status-reconciling-title")}
              </Heading>
              <Text variant="secondary">
                {t("status-reconciling-description")}
              </Text>
            </div>
            <div className="flex flex-wrap gap-3">
              <Button
                type="button"
                variant="outline"
                disabled={isFetching}
                onClick={() => void refetch()}
              >
                {t("check-tickets-again")}
              </Button>
              <Link href={`/event/${order?.eventId ?? ""}`}>
                <Button variant="outline">{t("view-event")}</Button>
              </Link>
            </div>
          </div>
        </div>
      ) : !isPaid ? (
        eventStarted ? (
          <div className="rounded-lg border border-border bg-card p-6">
            <div className="flex flex-col gap-4">
              <div className="flex flex-col gap-1">
                <Heading level={2} size="lg">
                  {t("event-started-title")}
                </Heading>
                <Text variant="secondary">
                  {t("event-started-description")}
                </Text>
              </div>
              <div>
                <Link href={`/event/${order?.eventId ?? ""}`}>
                  <Button variant="outline">{t("view-event")}</Button>
                </Link>
              </div>
            </div>
          </div>
        ) : (
          <div className="rounded-lg border border-amber-200 bg-amber-50 p-6 dark:border-amber-900/50 dark:bg-amber-950/40">
            <div className="flex flex-col gap-4">
              <div className="flex flex-col gap-1">
                <Heading level={2} size="lg">
                  {t("payment-incomplete-title")}
                </Heading>
                <Text variant="secondary">
                  {t("payment-incomplete-description")}
                </Text>
              </div>
              <div>
                <Link href={`/event/${order?.eventId ?? ""}`}>
                  <Button>{t("continue-payment")}</Button>
                </Link>
              </div>
            </div>
          </div>
        )
      ) : !hasTickets ? (
        <div className="rounded-lg border border-emerald-200 bg-emerald-50 p-6 dark:border-emerald-900/50 dark:bg-emerald-950/40">
          <div className="flex flex-col gap-4">
            <div className="flex flex-col gap-1">
              <Heading level={2} size="lg">
                {t("payment-confirmed-tickets-pending-title")}
              </Heading>
              <Text variant="secondary">
                {t("payment-confirmed-tickets-pending-description")}
              </Text>
            </div>
            <div className="flex flex-wrap gap-3">
              <Button
                type="button"
                variant="outline"
                disabled={isFetching}
                onClick={() => void refetch()}
              >
                {t("check-tickets-again")}
              </Button>
              <Link href={`/event/${order?.eventId ?? ""}`}>
                <Button variant="outline">{t("view-event")}</Button>
              </Link>
            </div>
          </div>
        </div>
      ) : (
        <Carousel>
          <CarouselContent>
            {tickets.map((ticketInfo, index) => (
              <CarouselItem key={`${ticketInfo.ticketSecret}-${index}`}>
                <div className="flex flex-col gap-2">
                  <Heading level={2}>
                    {t("ticket-label", { index: index + 1 })}
                  </Heading>
                  <TicketCard
                    eventId={order?.eventId ?? ""}
                    event={event}
                    timezone={timezone}
                    ticketInfo={ticketInfo}
                  />
                </div>
              </CarouselItem>
            ))}
          </CarouselContent>
          <CarouselPrevious className="max-md:hidden" />
          <CarouselNext className="max-md:hidden" />
          <CarouselDot />
        </Carousel>
      )}
    </div>
  );
}
