"use client";

import { SignedIn, SignedOut, SignInButton, useAuth } from "@clerk/nextjs";
import { createContext, useContext, useMemo, useState } from "react";
import { useTranslations } from "next-intl";
import Link from "next/link";
import { Tickets } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { EventRegistrationForm } from "../event-registration";
import { EventUserRole } from "@/lib/queries/event-users";
import { GuestRegistrationSuccessDialog } from "@/components/dialogs/guest-registration-success-dialog";
import Heading from "@/components/widgets/texts/heading";
import Text from "@/components/widgets/texts/text";
import { Button } from "@/components/shadcn/button";
import { CancelRegistrationConfirmationDialog } from "@/components/dialogs/cancel-registration-confirmation-dialog";
import { useAnalyticsEvents } from "@/hooks/use-analytics-events";
import { SafeEventInfo } from "@/types/schemas";
import { userOrders } from "@/lib/queries/order";

type EventParticipationContextType = {
  password: string;
  roles: EventUserRole[];
  eventId: string;
  eventData: SafeEventInfo;
  isParticipant: boolean;
  isStarted: boolean;
  isSoldOut: boolean;
};

const defaultValue: EventParticipationContextType = {
  password: "",
  roles: [],
  eventId: "",
  eventData: {} as never,
  isParticipant: false, // Default to false
  isStarted: false, // Default to false
  isSoldOut: false, // Default to false
};

const EventParticipationContext =
  createContext<EventParticipationContextType>(defaultValue);

const useEventParticipation = () => {
  return useContext(EventParticipationContext);
};
export const EventParticipation = ({
  children,
  eventId,
  eventData,
  roles,
  password,
}: {
  eventId: string;
  children: React.ReactNode;
  eventData: SafeEventInfo;
  roles: EventUserRole[];
  password: string;
}) => {
  const isParticipant = useMemo(() => roles.includes("participant"), [roles]);
  const isStarted = Date.now() > Number(eventData.startDate) * 1000;
  const isSoldOut = eventData.capacity - eventData.participants <= 0;

  return (
    <EventParticipationContext.Provider
      value={{
        password,
        roles,
        eventId,
        eventData,
        isParticipant,
        isStarted,
        isSoldOut,
      }}
    >
      {children}
    </EventParticipationContext.Provider>
  );
};

EventParticipation.Registration = function EventParticipationRegistration() {
  const { eventId, eventData, isParticipant, isStarted, password, isSoldOut } =
    useEventParticipation();
  const [guestEmail, setGuestEmail] = useState("");
  const [guestDialogOpen, setGuestDialogOpen] = useState(false);
  const t = useTranslations("event");

  if (isParticipant || isStarted) return null;

  return (
    <>
      <GuestRegistrationSuccessDialog
        title={eventData.title}
        email={guestEmail}
        open={guestDialogOpen}
        onOpenChange={setGuestDialogOpen}
      />

      {isSoldOut ? (
        <Button
          disabled
          className="w-full bg-gray-300 text-gray-600 cursor-not-allowed"
        >
          {t("sold-out-msg")}
        </Button>
      ) : (
        <div>
          <Heading level={2} size="xl">
            {t("registration")}
          </Heading>
          <Text className="my-4">{t("join-desc")}</Text>
          <EventRegistrationForm
            eventId={eventId}
            eventPassword={password}
            onGuestRegistrationSuccess={(email) => {
              setGuestEmail(email);
              setGuestDialogOpen(true);
            }}
          />
        </div>
      )}
    </>
  );
};

EventParticipation.TooLate = function EventParticipationTooLate() {
  const { isParticipant, isStarted } = useEventParticipation();
  const t = useTranslations("event");

  if (isParticipant || !isStarted) return null;

  return (
    <div>
      <Heading level={2} size="xl">
        {t("already-begun")}
      </Heading>
      <Text className="my-4">{t("too-late")}</Text>
    </div>
  );
};

EventParticipation.SoldOut = function EventParticipationSoldOut() {
  const { isParticipant, isSoldOut } = useEventParticipation();
  const t = useTranslations("event");

  if (isParticipant || !isSoldOut) return null;

  return (
    <div>
      <Heading level={2} size="xl">
        {t("sold-out-msg")}
      </Heading>
    </div>
  );
};

EventParticipation.Participant = function EventParticipationParticipant() {
  const { trackEvent } = useAnalyticsEvents();
  const { eventId, eventData, isParticipant, isStarted } =
    useEventParticipation();
  const [confirmCancelDialogOpen, setConfirmCancelDialogOpen] = useState(false);
  const t = useTranslations("event");
  const { getToken, userId } = useAuth();

  const isPaidEvent = useMemo(
    () =>
      eventData.pricesGroups
        ?.flatMap((g) => g.prices)
        .some((p) => p.amountMinor > 0),
    [eventData.pricesGroups],
  );

  const { data: ordersData } = useQuery({
    ...userOrders(getToken, { userId }),
    enabled: !!userId && isParticipant && isPaidEvent,
  });

  const hasPaidOrder = useMemo(() => {
    if (!ordersData?.orders) return false;
    return ordersData.orders.some(
      (o) => o.eventId === eventId && o.status === "success",
    );
  }, [ordersData, eventId]);

  if (!isParticipant) return null;

  return (
    <>
      <CancelRegistrationConfirmationDialog
        open={confirmCancelDialogOpen}
        onOpenChange={setConfirmCancelDialogOpen}
        eventId={eventId}
      />

      <div>
        <div className="flex flex-row justify-between">
          <div className="flex flex-col gap-2">
            <Heading level={2} size="xl">
              {t("in")}
            </Heading>
            {!isStarted && (
              <SignedIn>
                {hasPaidOrder || isPaidEvent ? (
                  <div className="flex flex-col gap-1">
                    <div className="inline-flex items-center gap-1.5 rounded-full bg-emerald-100 px-3 py-1 text-sm font-medium text-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-100 w-fit">
                      <Tickets className="h-4 w-4" />
                      {t("tickets-paid")}
                    </div>
                    <Text variant="secondary" size="sm">
                      {t("tickets-paid-no-refund")}
                    </Text>
                  </div>
                ) : (
                  <>
                    <Text variant="secondary">{t("not-going-anymore")}</Text>
                    <Button
                      variant="link"
                      className="justify-normal px-0"
                      onClick={() => setConfirmCancelDialogOpen(true)}
                    >
                      {t("cancel-my-participation")}
                    </Button>
                  </>
                )}
              </SignedIn>
            )}
          </div>
          <SignedIn>
            <Link
              href={`/ticket/${eventId}`}
              className="text-[var(--vermilion-text)] underline rounded-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t("see-ticket")}
            </Link>
          </SignedIn>
          <SignedOut>
            <SignInButton forceRedirectUrl={`/ticket/${eventId}`}>
              <Button
                variant="link"
                className="h-auto p-0 text-[var(--vermilion-text)] underline"
                onClick={() => {
                  trackEvent("SignInClick", {
                    props: { context: "see-ticket" },
                  });
                }}
              >
                {t("login-to-see-tickets")}
              </Button>
            </SignInButton>
          </SignedOut>
          {/* TODO: create a clean decount timer */}
          {/* <SmallText>{t("start", { count: 2 })}</SmallText> */}
        </div>
      </div>
    </>
  );
};
