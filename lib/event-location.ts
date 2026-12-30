import GeoTZFind from "tz-lookup";
import { isValidIanaTimeZone } from "./event-time";
import type { EventFormSchemaType } from "@/types/schemas";

export const locationTimezone = (location: EventFormSchemaType["location"]) => {
  switch (location.kind) {
    case "custom": {
      const trimmed = location.timeZone.trim();
      return isValidIanaTimeZone(trimmed) ? trimmed : undefined;
    }
    case "virtual":
      return undefined;
    case "geo": {
      const tz = GeoTZFind(location.lat, location.lng);
      return isValidIanaTimeZone(tz) ? tz : undefined;
    }
  }
};

export const resolveEventTimezone = (
  location: EventFormSchemaType["location"],
  explicitTimezone?: string,
) => {
  if (isValidIanaTimeZone(explicitTimezone)) {
    return explicitTimezone.trim();
  }
  return locationTimezone(location);
};

/**
 * Resolves the active draft timezone while creating or editing an event.
 * Unlike display-only `resolveEventTimezone`, the currently edited venue's
 * timezone takes precedence over any stale persisted timezone so date/time
 * pickers and event persistence always agree on the same zone.
 */
export const resolveDraftEventTimezone = (
  location: EventFormSchemaType["location"],
  persistedTimezone?: string,
) => {
  const draftLocationTz = locationTimezone(location);
  if (draftLocationTz) {
    return draftLocationTz;
  }
  if (isValidIanaTimeZone(persistedTimezone)) {
    return persistedTimezone.trim();
  }
  return undefined;
};
