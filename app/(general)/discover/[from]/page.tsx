import type { Metadata } from "next";
import { getTranslations } from "next-intl/server";
import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { redirect, RedirectType } from "next/navigation";
import { DiscoverEventsList } from "../discover-events-list";
import { getQueryClient } from "@/lib/get-query-client";
import { ScreenContainer } from "@/components/layout/screen-container";
import { EventsListLayout } from "@/components/features/event/events-list-layout";
import { DEFAULT_EVENTS_LIMIT, eventsList } from "@/lib/queries/events-list";
import { isPublicDiscoveryEnabled } from "@/lib/features";

export const revalidate = 60;

export const metadata: Metadata = isPublicDiscoveryEnabled
  ? {}
  : {
      robots: {
        index: false,
        follow: false,
      },
    };

type PageProps = {
  params: Promise<{ from: string }>;
};

export default async function DiscoverPage({ params }: PageProps) {
  if (!isPublicDiscoveryEnabled) {
    redirect("/");
  }

  const { from } = await params;

  const queryClient = getQueryClient();
  const now = Date.now() / 1000;

  if (from !== "upcoming" && from !== "past") {
    redirect("/discover/upcoming", RedirectType.replace);
  }

  try {
    await queryClient.prefetchInfiniteQuery(
      from === "upcoming"
        ? eventsList(now, Number.MAX_SAFE_INTEGER, DEFAULT_EVENTS_LIMIT)
        : eventsList(now - 1, 0, DEFAULT_EVENTS_LIMIT),
    );
  } catch {
    // Backend unreachable during SSR — client-side query will retry
  }

  const t = await getTranslations("discover");

  let dehydratedState;
  try {
    dehydratedState = dehydrate(queryClient);
  } catch (err) {
    console.error(
      `Failed to dehydrate query client on /discover/${from}:`,
      err,
    );
    dehydratedState = { queries: [], mutations: [] };
  }

  return (
    <HydrationBoundary state={dehydratedState}>
      <ScreenContainer>
        <EventsListLayout
          from={from}
          title={t("title")}
          description={t("description")}
          tabLinks={{ upcoming: "/discover", past: "/discover/past" }}
        >
          <DiscoverEventsList from={from} now={now} />
        </EventsListLayout>
      </ScreenContainer>
    </HydrationBoundary>
  );
}
