"use client";

import { useAuth } from "@clerk/nextjs";
import {
  useSuspenseInfiniteQuery,
  useSuspenseQuery,
} from "@tanstack/react-query";
import { fromUnixTime } from "date-fns";
import { format as formatTZ } from "date-fns-tz";
import { Calendar, Banknote } from "lucide-react";
import { useTranslations } from "next-intl";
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
import { locationTimezone } from "@/lib/event-location";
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
import { EventShareButton } from "@/components/features/event/event-share-button";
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
  const eventTimezone = locationTimezone(location);
  const timezone = useLayoutTimezone(eventTimezone);

  const t = useTranslations("event");
  const tImages = useTranslations("images");
  const priceLabel = usePriceLabel(data.pricesGroups);

  const jsonLd: WithContext<Event> = {
    "@context": "https://schema.org",
    "@type": "Event",
    name: data.title,
    ...(data.description ? { description: data.description } : {}),
    startDate: new Date(Number(data.startDate) * 1000).toISOString(),
    endDate: new Date(Number(data.endDate) * 1000).toISOString(),
    ...(hasLocation
      ? {
          location:
            location.kind === "virtual" ? location.location : location.address,
        }
      : {}),
    maximumAttendeeCapacity: data.capacity,
    image: web2URL(data.imageUri),
  };

  return (
    <div className="flex w-full flex-col gap-8">
      <script
        type="application/ld+json"
        dangerouslySetInnerHTML={{ __html: serializeJsonLd(jsonLd) }}
      />

      <div className="grid grid-cols-1 items-start gap-8 lg:grid-cols-12 lg:gap-10">
        {/* Cover */}
        <div className="lg:col-span-5 lg:col-start-1 lg:row-start-1">
          <div className="overflow-hidden rounded-2xl border border-border/70 bg-card shadow-lg">
            <EventImage
              src={data.imageUri}
              sizes="(max-width: 1024px) 100vw, 42vw"
              fill
              alt={tImages("event")}
              priority
              fetchPriority="high"
            />
          </div>
        </div>

        {/* Main details & registration */}
        <div className="flex flex-col gap-6 lg:col-span-7 lg:col-start-6 lg:row-span-2 lg:row-start-1">
          <div className="flex items-start justify-between gap-4">
            <Heading level={1} size="4xl" className="tracking-tight">
              {data.title}
            </Heading>
            <EventShareButton />
          </div>

          <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm backdrop-blur-sm">
            <div className="flex flex-row items-center gap-4">
              <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-main/15 text-main">
                <Calendar width={iconSize} height={iconSize} />
              </div>
              <div className="flex flex-col">
                <Heading level={2} size="xl" suppressHydrationWarning>
                  {formatTZ(fromUnixTime(Number(data.startDate)), "PPP", {
                    timeZone: timezone,
                  })}
                </Heading>
                <div
                  className="flex flex-row flex-wrap gap-1 text-sm"
                  suppressHydrationWarning
                >
                  <Text variant="secondary" size="sm">
                    {formatTZ(fromUnixTime(Number(data.startDate)), "p", {
                      timeZone: timezone,
                    })}
                  </Text>
                  <Text variant="secondary" size="sm">
                    -
                  </Text>
                  <Text variant="secondary" size="sm" suppressHydrationWarning>
                    {formatTZ(fromUnixTime(Number(data.endDate)), "PPp O", {
                      timeZone: timezone,
                    })}
                  </Text>
                </div>
              </div>
            </div>

            <div className="flex flex-row items-center gap-4">
              <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-main/15 text-main">
                <Banknote width={iconSize} height={iconSize} />
              </div>
              <Heading level={3} size="lg">
                {priceLabel}
              </Heading>
            </div>

            {/* Location */}
            {hasLocation && (
              <div className="border-t border-border/60 pt-3">
                <EventLocationSection location={location} />
              </div>
            )}
          </div>

          {/* Participate Card */}
          <div id="event-registration-card">
            <Suspense
              fallback={<Skeleton className="h-28 w-full rounded-2xl" />}
            >
              <EventParticipationInfo eventId={eventId} eventData={data} />
            </Suspense>
          </div>
        </div>

        {/* Host, Community & Participants */}
        <div className="flex flex-col gap-6 lg:col-span-5 lg:col-start-1 lg:row-start-2">
          {communityId && <EventCommunitySection communityId={communityId} />}

          <div className="flex flex-col gap-5 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm backdrop-blur-sm">
            <EventSection title={t("hosted-by")}>
              <UserAvatarWithName linkToProfile userId={data.organizers[0]} />
            </EventSection>

            <div className="border-t border-border/60 pt-4">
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
      </div>

      <GoTopButton />
    </div>
  );
}
