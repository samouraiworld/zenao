"use client";

import { useAuth } from "@clerk/nextjs";
import {
  useSuspenseInfiniteQuery,
  useSuspenseQuery,
} from "@tanstack/react-query";
import { Calendar, Banknote } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import React, { Suspense, useMemo } from "react";
import { Event, WithContext } from "schema-dts";
import dynamic from "next/dynamic";
import Heading from "@/components/widgets/texts/heading";
import Text from "@/components/widgets/texts/text";
import { makeLocationFromEvent } from "@/lib/location";
import { serializeJsonLd } from "@/lib/json-ld";
import { web2URL } from "@/lib/uris";
import { UserAvatarWithName } from "@/components/features/user/user";
import { EventImage } from "@/components/features/event/event-image";
import { resolveEventTimezone } from "@/lib/event-location";
import { formatEventDateInTimeZone } from "@/lib/event-time";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import {
  communitiesListByEvent,
  DEFAULT_COMMUNITIES_LIMIT,
} from "@/lib/queries/community";
import { eventOptions } from "@/lib/queries/event";
import EventCommunitySection from "@/components/features/event/event-community-section";
import { Skeleton } from "@/components/shadcn/skeleton";
import { GoTopButton } from "@/components/widgets/buttons/go-top-button";
import EventLocationSection from "@/components/features/event/event-location-section";
import { ParticipantsSection } from "@/components/features/event/event-participants-section";
import { EventSection } from "@/components/features/event/event-section";
import { SafeEventInfo } from "@/types/schemas";
import { usePriceLabel } from "@/components/widgets/price-label";
import { useEventPassword } from "@/components/providers/event-password-provider";
import { useActiveAccount } from "@/components/providers/active-account-provider";

const EventParticipationInfo = dynamic(
  () => import("@/components/features/event/event-participation-info"),
  { ssr: false },
);

const iconSize = 22;

export function EventInfoLayout({
  eventId,
  data: initialData,
}: {
  eventId: string;
  data?: SafeEventInfo;
}) {
  const { getToken } = useAuth();
  const { activeAccount } = useActiveAccount();
  const { password } = useEventPassword();
  const teamId = activeAccount?.type === "team" ? activeAccount.id : undefined;
  const { data: liveData } = useSuspenseQuery(
    eventOptions(eventId, { password, getToken, teamId }),
  );
  const data = liveData ?? initialData;

  const { data: communitiesPages } = useSuspenseInfiniteQuery(
    communitiesListByEvent(eventId, DEFAULT_COMMUNITIES_LIMIT),
  );
  const communities = useMemo(
    () => communitiesPages.pages.flat(),
    [communitiesPages],
  );

  const communityId = communities.length > 0 ? communities[0].id : null;

  const location = makeLocationFromEvent(data.location);
  const hasLocation = data.location != null;
  const eventTimezone = resolveEventTimezone(location, data.timezone);
  const timezone = useLayoutTimezone(eventTimezone);

  const locale = useLocale();
  const t = useTranslations("event");
  const tImages = useTranslations("images");
  const priceLabel = usePriceLabel(data.pricesGroups);

  const isGuarded = data.privacy?.eventPrivacy.case === "guarded";

  const jsonLd: WithContext<Event> = {
    "@context": "https://schema.org",
    "@type": "Event",
    name: data.title,
    ...(!isGuarded && data.description
      ? { description: data.description }
      : {}),
    startDate: new Date(Number(data.startDate) * 1000).toISOString(),
    endDate: new Date(Number(data.endDate) * 1000).toISOString(),
    ...(!isGuarded && hasLocation
      ? {
          location:
            location.kind === "virtual" ? location.location : location.address,
        }
      : {}),
    maximumAttendeeCapacity: data.capacity,
    ...(data.imageUri ? { image: web2URL(data.imageUri) } : {}),
  };

  return (
    <div className="flex flex-col w-full sm:h-full gap-8">
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: serializeJsonLd(jsonLd) }}
      />

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-8 lg:gap-10 items-start">
        {/* Left media + social proof column */}
        <div className="lg:col-span-6 flex flex-col gap-6">
          <div className="rounded-2xl overflow-hidden border border-border bg-card">
            <EventImage
              src={data.imageUri}
              seed={data.id}
              posterLabel={data.title}
              sizes="(max-width: 768px) 100vw,
                (max-width: 1200px) 50vw,
                33vw"
              fill
              alt={tImages("event")}
              priority
              fetchPriority="high"
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div className="rounded-2xl border border-border bg-card p-5">
              <EventSection title={t("hosted-by")}>
                <UserAvatarWithName linkToProfile userId={data.organizers[0]} />
              </EventSection>
            </div>

            <div className="rounded-2xl border border-border bg-card p-5">
              <EventSection
                title={
                  data.participants === 0
                    ? t("nobody-going-yet")
                    : t("going", { count: data.participants })
                }
              >
                <Suspense>
                  <ParticipantsSection id={eventId} />
                </Suspense>
              </EventSection>
            </div>
          </div>
        </div>

        {/* Right decision-first column */}
        <div className="lg:col-span-6 flex flex-col gap-6">
          <Heading
            level={1}
            size="4xl"
            className="font-semibold tracking-tight leading-tight"
          >
            {data.title}
          </Heading>

          <div className="rounded-2xl border border-border bg-card p-5 sm:p-6 flex flex-col gap-5">
            <div className="flex flex-row gap-4 items-start">
              <Calendar
                width={iconSize}
                height={iconSize}
                className="mt-0.5 shrink-0 text-muted-foreground"
              />
              <div className="flex flex-col gap-1">
                <Heading level={2} size="xl" suppressHydrationWarning>
                  {formatEventDateInTimeZone(
                    data.startDate,
                    timezone,
                    "PPP",
                    locale,
                  )}
                </Heading>
                <div
                  className="flex flex-row flex-wrap items-center gap-1.5"
                  suppressHydrationWarning
                >
                  <Text variant="secondary" size="xs" className="font-mono">
                    {formatEventDateInTimeZone(
                      data.startDate,
                      timezone,
                      "p",
                      locale,
                    )}
                  </Text>
                  <Text variant="secondary" size="xs" className="font-mono">
                    -
                  </Text>
                  <Text
                    variant="secondary"
                    size="xs"
                    className="font-mono"
                    suppressHydrationWarning
                  >
                    {formatEventDateInTimeZone(
                      data.endDate,
                      timezone,
                      "PPp O",
                      locale,
                    )}
                  </Text>
                </div>
              </div>
            </div>

            <div className="border-t border-border pt-4 flex flex-row gap-4 items-center">
              <Banknote
                width={iconSize}
                height={iconSize}
                className="shrink-0 text-muted-foreground"
              />
              <Heading level={3} size="lg">
                {priceLabel}
              </Heading>
            </div>

            {/* Location */}
            {hasLocation && (
              <div className="border-t border-border pt-4">
                <EventLocationSection location={location} />
              </div>
            )}

            {/* Community */}
            {communityId && (
              <div className="border-t border-border pt-4">
                <EventCommunitySection communityId={communityId} />
              </div>
            )}
          </div>

          {/* Participate Card */}
          <Suspense fallback={<Skeleton className="h-28 w-full rounded-xl" />}>
            <EventParticipationInfo eventId={eventId} eventData={data} />
          </Suspense>
        </div>
      </div>

      <GoTopButton />
    </div>
  );
}
