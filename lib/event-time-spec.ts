import assert from "node:assert/strict";
import {
  formatEventDateInTimeZone,
  formatEventDayKey,
  getDefaultZonedTimeString,
  getEventDayKey,
  getZonedTimeString,
  getZonedWallParts,
  isValidIanaTimeZone,
  resolveEventTimeZone,
  resolveWallDateTimeToUnix,
  unixToZonedCalendarDate,
} from "./event-time";
import {
  resolveDraftEventTimezone,
  resolveEventTimezone,
} from "./event-location";

// 1. Cross-timezone formatting & instant preservation (UTC/Paris/LA viewers reading NY event)
const nyEveningUtc = Math.floor(Date.UTC(2027, 6, 15, 22, 30, 45) / 1000); // 18:30:45 EDT (UTC-4)
assert.equal(getZonedTimeString(nyEveningUtc, "America/New_York"), "18:30");
assert.equal(getZonedTimeString(nyEveningUtc, "Europe/Paris"), "00:30");
assert.equal(getEventDayKey(nyEveningUtc, "America/New_York"), "2027-07-15");
assert.equal(getEventDayKey(nyEveningUtc, "Europe/Paris"), "2027-07-16");

const formattedNyEn = formatEventDateInTimeZone(
  nyEveningUtc,
  "America/New_York",
  "MM/dd/yyyy HH:mm",
  "en",
);
assert.equal(formattedNyEn, "07/15/2027 18:30");

const formattedNyFr = formatEventDateInTimeZone(
  nyEveningUtc,
  "America/New_York",
  "P p",
  "fr",
);
assert.equal(formattedNyFr, "15/07/2027 18:30");

// 2. Preserves exact seconds on unchanged wall-time save
const parts = getZonedWallParts(nyEveningUtc, "America/New_York");
assert.equal(parts.second, 45);
const roundTrip = resolveWallDateTimeToUnix(parts, "America/New_York");
assert.equal(roundTrip.ok, true);
if (roundTrip.ok) {
  assert.equal(roundTrip.unixSec, nyEveningUtc);
}

// 3. Midnight rollover across UTC boundary in America/Los_Angeles (23:30 PDT = next UTC day 06:30)
const laLateNight = resolveWallDateTimeToUnix(
  { year: 2027, month: 8, day: 10, hour: 23, minute: 30 },
  "America/Los_Angeles",
);
assert.equal(laLateNight.ok, true);
if (laLateNight.ok) {
  assert.equal(
    getEventDayKey(laLateNight.unixSec, "America/Los_Angeles"),
    "2027-08-10",
  );
  assert.equal(getEventDayKey(laLateNight.unixSec, "UTC"), "2027-08-11");
}

// 4. Europe/Paris spring-forward nonexistent gap (2027-03-28 02:30 does not exist: 01:59 -> 03:00)
const parisGap = resolveWallDateTimeToUnix(
  { year: 2027, month: 3, day: 28, hour: 2, minute: 30 },
  "Europe/Paris",
);
assert.deepEqual(parisGap, { ok: false, reason: "nonexistent-dst-time" });

// 5. Europe/Paris fall-back repeated fold (2027-10-31 02:30 occurs twice: +02:00 and +01:00)
const parisFoldFirst = Math.floor(Date.UTC(2027, 9, 31, 0, 30, 0) / 1000); // 02:30 +02:00
const parisFoldSecond = Math.floor(Date.UTC(2027, 9, 31, 1, 30, 0) / 1000); // 02:30 +01:00
const foldRes = resolveWallDateTimeToUnix(
  { year: 2027, month: 10, day: 31, hour: 2, minute: 30 },
  "Europe/Paris",
  parisFoldSecond,
);
assert.equal(foldRes.ok, true);
if (foldRes.ok) {
  assert.equal(foldRes.isAmbiguous, true);
  assert.equal(foldRes.candidates.length, 2);
  assert.equal(foldRes.candidates[0].unixSec, parisFoldFirst);
  assert.equal(foldRes.candidates[1].unixSec, parisFoldSecond);
  // Preserves existing ambiguous occurrence when unchanged
  assert.equal(foldRes.unixSec, parisFoldSecond);
}

// 6. Non-hour & 30-min DST transitions: Asia/Kathmandu (+05:45) and Australia/Lord_Howe (+10:30 / +11:00)
const ktm = resolveWallDateTimeToUnix(
  { year: 2027, month: 5, day: 1, hour: 14, minute: 15 },
  "Asia/Kathmandu",
);
assert.equal(ktm.ok, true);
if (ktm.ok) {
  assert.equal(
    formatEventDateInTimeZone(ktm.unixSec, "Asia/Kathmandu", "HH:mm xxx"),
    "14:15 +05:45",
  );
}

const lhiSummer = resolveWallDateTimeToUnix(
  { year: 2027, month: 1, day: 15, hour: 12, minute: 0 },
  "Australia/Lord_Howe",
);
const lhiWinter = resolveWallDateTimeToUnix(
  { year: 2027, month: 6, day: 15, hour: 12, minute: 0 },
  "Australia/Lord_Howe",
);
assert.equal(lhiSummer.ok && lhiWinter.ok, true);
if (lhiSummer.ok && lhiWinter.ok) {
  assert.equal(
    formatEventDateInTimeZone(lhiSummer.unixSec, "Australia/Lord_Howe", "xxx"),
    "+11:00",
  );
  assert.equal(
    formatEventDateInTimeZone(lhiWinter.unixSec, "Australia/Lord_Howe", "xxx"),
    "+10:30",
  );
}

// 7. Zone validation & fallback policy
assert.equal(isValidIanaTimeZone("Europe/Paris"), true);
assert.equal(isValidIanaTimeZone("Local"), false);
assert.equal(isValidIanaTimeZone("Mars/Olympus"), false);
assert.equal(
  resolveEventTimeZone("Local", "America/New_York"),
  "America/New_York",
);
assert.equal(resolveEventTimeZone("", ""), "UTC");

// 8. Default time & day-key header formatting
const fixedNow = Date.UTC(2027, 0, 1, 10, 7, 0); // 11:07 + 15m -> 11:22 -> 11:15 in Paris (+01:00)
assert.equal(getDefaultZonedTimeString("Europe/Paris", fixedNow, 15), "11:15");
assert.equal(formatEventDayKey("2027-07-15", "yyyy-MM-dd", "en"), "2027-07-15");

// 9. Calendar adapter sanity
const pickerDate = unixToZonedCalendarDate(nyEveningUtc, "America/New_York");
assert.equal(pickerDate.getDate(), 15);
assert.equal(pickerDate.getHours(), 18);

// 10. Venue timezone change during edit uses draft venue timezone for both picker and persistence
{
  const persistedParisTz = "Europe/Paris";
  const nyGeoLocation = {
    kind: "geo" as const,
    address: "SoHo, New York, NY",
    lat: 40.7233,
    lng: -74.003,
    size: 1,
  };
  const nyCustomLocation = {
    kind: "custom" as const,
    address: "SoHo Loft",
    timeZone: "America/New_York",
  };
  const virtualLocation = {
    kind: "virtual" as const,
    location: "https://zenao.io/live",
  };

  // Display helper keeps persisted explicit timezone, whereas draft helper switches to new venue timezone
  assert.equal(
    resolveEventTimezone(nyGeoLocation, persistedParisTz),
    "Europe/Paris",
  );
  const draftGeoTz = resolveDraftEventTimezone(nyGeoLocation, persistedParisTz);
  assert.equal(draftGeoTz, "America/New_York");

  // Picking 18:00 after switching Paris -> New York must persist 18:00 America/New_York (not 12:00!)
  const picked = resolveWallDateTimeToUnix(
    { year: 2027, month: 7, day: 15, hour: 18, minute: 0 },
    draftGeoTz!,
  );
  assert.equal(picked.ok, true);
  if (picked.ok) {
    assert.equal(
      formatEventDateInTimeZone(picked.unixSec, draftGeoTz!, "HH:mm"),
      "18:00",
    );
    assert.equal(
      formatEventDateInTimeZone(picked.unixSec, "UTC", "HH:mm"),
      "22:00",
    );
  }

  // Custom location with explicit timezone also overrides stale persisted timezone
  assert.equal(
    resolveDraftEventTimezone(nyCustomLocation, persistedParisTz),
    "America/New_York",
  );

  // Switching to virtual keeps persisted timezone consistently between picker and save
  assert.equal(
    resolveDraftEventTimezone(virtualLocation, persistedParisTz),
    "Europe/Paris",
  );
  assert.equal(
    resolveDraftEventTimezone(virtualLocation, undefined),
    undefined,
  );
}

console.log("All Lot 0A event-time assertions passed.");
