"use client";

import { useInfiniteQuery } from "@tanstack/react-query";
import { useMemo, useState, useCallback } from "react";
import { Loader2 } from "lucide-react";
import { useLocale } from "next-intl";
import {
  DEFAULT_EVENTS_LIMIT,
  eventsList,
  LocationFilterParams,
} from "@/lib/queries/events-list";
import EmptyEventsList from "@/components/features/event/event-empty-list";
import Text from "@/components/widgets/texts/text";
import EventCardListLayout from "@/components/features/event/event-card-list-layout";
import { EventCard } from "@/components/features/event/event-card";
import { LoaderMoreButton } from "@/components/widgets/buttons/load-more-button";
import { EventLocationFilter } from "@/components/features/event/event-location-filter";
import { SafeEventInfo } from "@/types/schemas";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { formatEventDayKey, getEventDayKey } from "@/lib/event-time";

export function DiscoverEventsList({
  from,
  now,
}: {
  from: "upcoming" | "past";
  now: number;
}) {
  const locale = useLocale();
  const timeZone = useLayoutTimezone();
  const [locationFilter, setLocationFilter] = useState<
    LocationFilterParams | undefined
  >(undefined);

  const handleFilterChange = useCallback(
    (filter: LocationFilterParams | undefined) => {
      setLocationFilter(filter);
    },
    [],
  );

  const {
    data: eventsPages,
    isFetchingNextPage,
    hasNextPage,
    isFetching,
    isLoading,
    fetchNextPage,
  } = useInfiniteQuery(
    from === "upcoming"
      ? eventsList(
          now,
          Number.MAX_SAFE_INTEGER,
          DEFAULT_EVENTS_LIMIT,
          undefined,
          locationFilter,
        )
      : eventsList(
          now - 1,
          0,
          DEFAULT_EVENTS_LIMIT,
          {
            staleTime: 1000 * 60, // 1 minute
          },
          locationFilter,
        ),
  );

  const events = useMemo(() => eventsPages?.pages.flat() ?? [], [eventsPages]);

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

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <EventLocationFilter
          onFilterChange={handleFilterChange}
          currentFilter={locationFilter}
        />
      </div>

      {isLoading ? (
        <div className="flex justify-center py-12">
          <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
        </div>
      ) : events.length === 0 ? (
        <div className="my-5">
          <EmptyEventsList />
        </div>
      ) : (
        <div className="space-y-8">
          {Object.entries(eventsByDay).map(([startOfDay, eventsOfTheDay]) => {
            return (
              <div key={startOfDay} className="flex flex-col gap-4">
                <Text
                  size="lg"
                  className="font-semibold"
                  suppressHydrationWarning
                >
                  {formatEventDayKey(startOfDay, "iiii d  MMM", locale)}
                </Text>

                <EventCardListLayout>
                  {eventsOfTheDay.map((evt) => (
                    <EventCard
                      key={evt.id}
                      evt={evt}
                      href={`/event/${evt.id}`}
                    />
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
      )}
    </div>
  );
}
