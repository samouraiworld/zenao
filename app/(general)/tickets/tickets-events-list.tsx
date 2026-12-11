"use client";

import { useSuspenseInfiniteQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { useAuth } from "@clerk/nextjs";
import { useLocale } from "next-intl";
import { DiscoverableFilter } from "../../gen/zenao/v1/zenao_pb";
import {
  DEFAULT_EVENTS_LIMIT,
  eventsByParticipantList,
} from "@/lib/queries/events-list";
import { FromFilter } from "@/lib/search-params";
import EmptyEventsList from "@/components/features/event/event-empty-list";
import { EventCard } from "@/components/features/event/event-card";
import Text from "@/components/widgets/texts/text";
import EventCardListLayout from "@/components/features/event/event-card-list-layout";
import { LoaderMoreButton } from "@/components/widgets/buttons/load-more-button";
import { SafeEventInfo } from "@/types/schemas";
import useActor from "@/hooks/use-actor";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { formatEventDayKey, getEventDayKey } from "@/lib/event-time";

export function TicketsEventsList({
  now,
  from,
}: {
  now: number;
  from: FromFilter;
}) {
  const actor = useActor();
  const { getToken } = useAuth();
  const locale = useLocale();
  const timeZone = useLayoutTimezone();

  const teamId = actor?.type === "team" ? actor.actingAs : undefined;

  const {
    data: eventsPages,
    isFetchingNextPage,
    hasNextPage,
    isFetching,
    fetchNextPage,
  } = useSuspenseInfiniteQuery(
    from === "upcoming"
      ? eventsByParticipantList(
          actor?.actingAs,
          DiscoverableFilter.UNSPECIFIED,
          now,
          Number.MAX_SAFE_INTEGER,
          DEFAULT_EVENTS_LIMIT,
          getToken,
          teamId,
        )
      : eventsByParticipantList(
          actor?.actingAs,
          DiscoverableFilter.UNSPECIFIED,
          now - 1,
          0,
          DEFAULT_EVENTS_LIMIT,
          getToken,
          teamId,
        ),
  );

  const events = useMemo(() => eventsPages.pages.flat(), [eventsPages]);

  const eventsByDay = useMemo(() => {
    return events.reduce(
      (acc, event) => {
        const dateKey = getEventDayKey(Number(event.startDate), timeZone);

        if (!acc[dateKey]) {
          acc[dateKey] = [];
        }

        acc[dateKey].push(event);
        return acc;
      },
      {} as Record<string, SafeEventInfo[]>,
    );
  }, [events, timeZone]);

  if (events.length === 0) {
    return (
      <div className="my-5">
        <EmptyEventsList />
      </div>
    );
  }

  return (
    <div className="space-y-8">
      {Object.entries(eventsByDay).map(([startOfDay, eventsOfTheDay]) => {
        return (
          <div key={startOfDay} className="flex flex-col gap-4">
            <Text suppressHydrationWarning size="lg" className="font-semibold">
              {formatEventDayKey(startOfDay, "iiii d  MMM", locale)}
            </Text>

            <EventCardListLayout>
              {eventsOfTheDay.map((evt) => (
                <EventCard key={evt.id} evt={evt} href={`/ticket/${evt.id}`} />
              ))}
            </EventCardListLayout>
          </div>
        );
      })}
      <LoaderMoreButton
        fetchNextPage={fetchNextPage}
        hasNextPage={hasNextPage}
        isFetching={isFetching}
        isFetchingNextPage={isFetchingNextPage}
        page={events}
        noMoreLabel={""}
      />
    </div>
  );
}
