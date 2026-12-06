import type { MetadataRoute } from "next";
import { PHASE_PRODUCTION_BUILD } from "next/constants";
import { DiscoverableFilter } from "@/app/gen/zenao/v1/zenao_pb";
import { captureException } from "@/lib/report";
import { zenaoClient } from "@/lib/zenao-client";
import { eventInfoSchema, SafeEventInfo } from "@/types/schemas";

export const revalidate = 3600;

// The backend caps ListEvents limit at 100, so paginate in pages of 100.
const PAGE_SIZE = 100;
// Emit at most 500 upcoming + 500 past events (1000 total).
const MAX_EVENTS_PER_RANGE = 500;

const fetchEventsRange = async (
  fromUnixSec: number,
  toUnixSec: number,
): Promise<SafeEventInfo[]> => {
  const events: SafeEventInfo[] = [];
  const maxPages = Math.ceil(MAX_EVENTS_PER_RANGE / PAGE_SIZE);

  try {
    for (let page = 0; page < maxPages; page++) {
      const res = await zenaoClient.listEvents({
        limit: PAGE_SIZE,
        offset: page * PAGE_SIZE,
        from: BigInt(Math.floor(fromUnixSec)),
        to: BigInt(Math.floor(toUnixSec)),
        discoverableFilter: DiscoverableFilter.DISCOVERABLE,
      });
      const rawEvents = res.events ?? [];
      for (const rawEvent of rawEvents) {
        const parsed = eventInfoSchema.safeParse(rawEvent);
        if (parsed.success) {
          events.push(parsed.data);
        }
      }
      if (rawEvents.length < PAGE_SIZE) {
        break;
      }
    }
  } catch (err) {
    captureException(err);
    // Allow static builds without a running backend, but fail runtime ISR so Next keeps the cached sitemap.
    if (process.env.NEXT_PHASE !== PHASE_PRODUCTION_BUILD) {
      throw err;
    }
    return events.slice(0, MAX_EVENTS_PER_RANGE);
  }

  return events.slice(0, MAX_EVENTS_PER_RANGE);
};

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const now = Math.floor(Date.now() / 1000);
  const [upcoming, past] = await Promise.all([
    fetchEventsRange(now, Number.MAX_SAFE_INTEGER),
    fetchEventsRange(now - 1, 0),
  ]);

  return [...upcoming, ...past].map((event) => {
    return {
      url: `https://zenao.io/event/${event.id}`,
    };
  });
}
