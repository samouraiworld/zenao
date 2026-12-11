import { fromUnixTime } from "date-fns";
import { formatInTimeZone, fromZonedTime, toZonedTime } from "date-fns-tz";
import { enUS, es, fr, type Locale as DateFnsLocale } from "date-fns/locale";

export interface WallDateParts {
  year: number;
  month: number; // 1-12
  day: number; // 1-31
  hour: number; // 0-23
  minute: number; // 0-59
  second?: number; // 0-59
}

export interface AmbiguousTimeCandidate {
  unixSec: number;
  offsetLabel: string;
}

export type ResolveWallDateResult =
  | {
      ok: true;
      unixSec: number;
      isAmbiguous: boolean;
      candidates: AmbiguousTimeCandidate[];
    }
  | {
      ok: false;
      reason: "nonexistent-dst-time" | "invalid-date";
    };

const LOCALE_MAP: Record<string, DateFnsLocale> = {
  en: enUS,
  fr,
  es,
};

export function resolveDateFnsLocale(locale?: string): DateFnsLocale {
  if (!locale) return enUS;
  return LOCALE_MAP[locale] ?? enUS;
}

export function isValidIanaTimeZone(
  timeZone?: string | null,
): timeZone is string {
  if (!timeZone) return false;
  const trimmed = timeZone.trim();
  if (!trimmed || trimmed.toLowerCase() === "local") return false;
  try {
    new Intl.DateTimeFormat("en-US", { timeZone: trimmed });
    return true;
  } catch {
    return false;
  }
}

export function resolveEventTimeZone(
  timeZone?: string | null,
  fallback = "UTC",
): string {
  if (isValidIanaTimeZone(timeZone)) return timeZone.trim();
  if (isValidIanaTimeZone(fallback)) return fallback.trim();
  return "UTC";
}

function getFormatterParts(unixSec: number, timeZone: string): WallDateParts {
  const tz = resolveEventTimeZone(timeZone);
  const fmt = new Intl.DateTimeFormat("en-CA", {
    timeZone: tz,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  const map: Record<string, number> = {};
  for (const part of fmt.formatToParts(fromUnixTime(unixSec))) {
    if (part.type !== "literal") {
      map[part.type] = Number(part.value);
    }
  }
  return {
    year: map.year,
    month: map.month,
    day: map.day,
    hour: map.hour === 24 ? 0 : map.hour,
    minute: map.minute,
    second: map.second,
  };
}

export function getZonedWallParts(
  unixSec: number | bigint,
  timeZone: string,
): WallDateParts {
  return getFormatterParts(Number(unixSec), timeZone);
}

export function formatEventDateInTimeZone(
  unixSec: number | bigint,
  timeZone: string,
  pattern: string,
  locale?: string,
): string {
  const num = Number(unixSec);
  if (!Number.isFinite(num)) return "";
  const tz = resolveEventTimeZone(timeZone);
  return formatInTimeZone(fromUnixTime(num), tz, pattern, {
    locale: resolveDateFnsLocale(locale),
  });
}

export function getEventDayKey(
  unixSec: number | bigint,
  timeZone: string,
): string {
  return formatEventDateInTimeZone(unixSec, timeZone, "yyyy-MM-dd");
}

export function formatEventDayKey(
  dayKey: string,
  pattern = "iiii d MMM",
  locale?: string,
): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dayKey);
  if (!match) return dayKey;
  const [, y, m, d] = match;
  // Format at noon UTC in UTC so calendar day never shifts across local timezones
  const noonUtc = Date.UTC(Number(y), Number(m) - 1, Number(d), 12, 0, 0);
  return formatInTimeZone(new Date(noonUtc), "UTC", pattern, {
    locale: resolveDateFnsLocale(locale),
  });
}

/**
 * Adapter ONLY for react-day-picker Calendar display (`selected` / `defaultMonth`).
 * Constructs a Date whose local wall components match `timeZone`'s wall date.
 * Never persist this shifted Date directly!
 */
export function unixToZonedCalendarDate(
  unixSec: number | bigint,
  timeZone: string,
): Date {
  const tz = resolveEventTimeZone(timeZone);
  return toZonedTime(fromUnixTime(Number(unixSec)), tz);
}

export function calendarDateToWallYMD(date: Date): {
  year: number;
  month: number;
  day: number;
} {
  return {
    year: date.getFullYear(),
    month: date.getMonth() + 1,
    day: date.getDate(),
  };
}

function sameWallDateParts(a: WallDateParts, b: WallDateParts): boolean {
  return (
    a.year === b.year &&
    a.month === b.month &&
    a.day === b.day &&
    a.hour === b.hour &&
    a.minute === b.minute &&
    (a.second ?? 0) === (b.second ?? 0)
  );
}

function isValidWallCalendar(parts: WallDateParts): boolean {
  if (
    !Number.isInteger(parts.year) ||
    !Number.isInteger(parts.month) ||
    !Number.isInteger(parts.day) ||
    !Number.isInteger(parts.hour) ||
    !Number.isInteger(parts.minute)
  ) {
    return false;
  }
  const probe = new Date(
    Date.UTC(parts.year, parts.month - 1, parts.day, parts.hour, parts.minute),
  );
  return (
    probe.getUTCFullYear() === parts.year &&
    probe.getUTCMonth() === parts.month - 1 &&
    probe.getUTCDate() === parts.day &&
    parts.hour >= 0 &&
    parts.hour <= 23 &&
    parts.minute >= 0 &&
    parts.minute <= 59 &&
    (parts.second ?? 0) >= 0 &&
    (parts.second ?? 0) <= 59
  );
}

/**
 * Resolves explicit target wall-clock components `(year, month, day, hour, minute, second)`
 * in `timeZone` into a UTC Unix second instant, verifying exact round-trip so DST
 * nonexistent times (gaps) are rejected and repeated fall-back folds are detected
 * (including fractional-hour zones like Lord Howe / Kathmandu).
 */
export function resolveWallDateTimeToUnix(
  parts: WallDateParts,
  timeZone: string,
  preferUnixSec?: number,
): ResolveWallDateResult {
  if (!isValidWallCalendar(parts)) {
    return { ok: false, reason: "invalid-date" };
  }
  const tz = resolveEventTimeZone(timeZone);
  const sec = parts.second ?? 0;
  const wallAsUtcSec = Math.floor(
    Date.UTC(
      parts.year,
      parts.month - 1,
      parts.day,
      parts.hour,
      parts.minute,
      sec,
    ) / 1000,
  );

  // Scan candidate UTC offsets from +18h to -18h in 15-minute steps (covers all IANA zones including :30 and :45)
  const seen = new Set<number>();
  const candidates: AmbiguousTimeCandidate[] = [];

  for (let offsetMin = 18 * 60; offsetMin >= -18 * 60; offsetMin -= 15) {
    const candidateUnix = wallAsUtcSec - offsetMin * 60;
    if (seen.has(candidateUnix)) continue;
    const roundTrip = getFormatterParts(candidateUnix, tz);
    if (sameWallDateParts(roundTrip, { ...parts, second: sec })) {
      seen.add(candidateUnix);
      const offsetLabel = formatInTimeZone(
        fromUnixTime(candidateUnix),
        tz,
        "xxx",
      );
      candidates.push({ unixSec: candidateUnix, offsetLabel });
    }
  }

  // Fallback check with date-fns-tz `fromZonedTime` for arbitrary historical offsets
  if (candidates.length === 0) {
    const pad = (n: number) => String(n).padStart(2, "0");
    const isoWall = `${parts.year}-${pad(parts.month)}-${pad(parts.day)}T${pad(parts.hour)}:${pad(parts.minute)}:${pad(sec)}`;
    const guessed = Math.floor(fromZonedTime(isoWall, tz).getTime() / 1000);
    const roundTrip = getFormatterParts(guessed, tz);
    if (sameWallDateParts(roundTrip, { ...parts, second: sec })) {
      candidates.push({
        unixSec: guessed,
        offsetLabel: formatInTimeZone(fromUnixTime(guessed), tz, "xxx"),
      });
    }
  }

  if (candidates.length === 0) {
    return { ok: false, reason: "nonexistent-dst-time" };
  }

  // Sort chronologically (earlier DST occurrence first)
  candidates.sort((a, b) => a.unixSec - b.unixSec);

  let chosen = candidates[0].unixSec;
  if (preferUnixSec !== undefined) {
    const exactMatch = candidates.find((c) => c.unixSec === preferUnixSec);
    if (exactMatch) chosen = exactMatch.unixSec;
  }

  return {
    ok: true,
    unixSec: chosen,
    isAmbiguous: candidates.length > 1,
    candidates,
  };
}

export function roundToNearestQuarter(
  hour: number,
  minute: number,
): { hour: number; minute: number } {
  let roundedMinutes = Math.round(minute / 15) * 15;
  let nextHour = hour;
  if (roundedMinutes === 60) {
    nextHour = (hour + 1) % 24;
    roundedMinutes = 0;
  }
  return { hour: nextHour, minute: roundedMinutes };
}

export function getDefaultZonedTimeString(
  timeZone: string,
  nowMs = Date.now(),
  offsetMinutes = 15,
): string {
  const futureUnix = Math.floor(nowMs / 1000) + offsetMinutes * 60;
  const parts = getFormatterParts(futureUnix, timeZone);
  const { hour, minute } = roundToNearestQuarter(parts.hour, parts.minute);
  return `${String(hour).padStart(2, "0")}:${String(minute).padStart(2, "0")}`;
}

export function getZonedTimeString(
  unixSec: number | bigint | undefined,
  timeZone: string,
  fallbackNowMs?: number,
): string {
  if (unixSec !== undefined && unixSec !== null && Number(unixSec) > 0) {
    const parts = getFormatterParts(Number(unixSec), timeZone);
    return `${String(parts.hour).padStart(2, "0")}:${String(parts.minute).padStart(2, "0")}`;
  }
  return getDefaultZonedTimeString(timeZone, fallbackNowMs);
}
