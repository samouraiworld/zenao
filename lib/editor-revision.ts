// Revision-tracking helpers shared across metadata-writing editors to prevent
// stale form/portfolio state from overwriting newer or recovered server records.

export type RevisionSyncAction = "invalidate" | "reset" | "keep";

export function getRevisionSyncAction({
  decodedOk,
  syncedRevision,
  recordRevision,
  isDirty,
}: {
  decodedOk: boolean;
  syncedRevision: string | null;
  recordRevision: string;
  isDirty: boolean;
}): RevisionSyncAction {
  if (!decodedOk) {
    return "invalidate";
  }
  if (syncedRevision === recordRevision) {
    return "keep";
  }
  if (syncedRevision === null || !isDirty) {
    return "reset";
  }
  return "keep";
}

export function canCommitEditorSave({
  decodedOk,
  syncedRevision,
  syncedRevisionRef,
  expectedRevision,
  latestDecodedOk,
  latestRevision,
}: {
  decodedOk: boolean;
  syncedRevision: string | null;
  syncedRevisionRef: string | null;
  expectedRevision: string;
  latestDecodedOk: boolean;
  latestRevision: string;
}): boolean {
  return (
    decodedOk &&
    syncedRevision === expectedRevision &&
    syncedRevisionRef === expectedRevision &&
    latestDecodedOk &&
    latestRevision === expectedRevision
  );
}

export function shouldApplyPortfolioSaveResult({
  latestCanSave,
  latestRevision,
  expectedRevision,
}: {
  latestCanSave: boolean;
  latestRevision: string | null;
  expectedRevision: string | null;
}): boolean {
  return (
    latestCanSave &&
    expectedRevision !== null &&
    latestRevision === expectedRevision
  );
}

export function buildProfileRevision({
  displayName,
  avatarUri,
  serializedBio,
}: {
  displayName?: string | null;
  avatarUri?: string | null;
  serializedBio: string;
}): string {
  return JSON.stringify([displayName ?? "", avatarUri ?? "", serializedBio]);
}

export function buildCommunityRevision({
  displayName,
  avatarUri,
  bannerUri,
  administrators,
  administratorIds,
  serializedDescription,
}: {
  displayName?: string | null;
  avatarUri?: string | null;
  bannerUri?: string | null;
  administrators?: readonly string[] | null;
  administratorIds?: readonly string[] | null;
  serializedDescription: string;
}): string {
  return JSON.stringify([
    displayName ?? "",
    avatarUri ?? "",
    bannerUri ?? "",
    administrators ?? [],
    administratorIds ?? [],
    serializedDescription,
  ]);
}

function stableStringify(value: unknown): string {
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value);
  }
  if (value instanceof Date) {
    return JSON.stringify(value.toISOString());
  }
  if (Array.isArray(value)) {
    return `[${value.map((item) => stableStringify(item)).join(",")}]`;
  }
  const entries = Object.entries(value as Record<string, unknown>)
    .filter(([, entry]) => entry !== undefined)
    .sort(([a], [b]) => a.localeCompare(b));
  return `{${entries
    .map(([key, entry]) => `${JSON.stringify(key)}:${stableStringify(entry)}`)
    .join(",")}}`;
}

// Key-order-independent structural equality for comparing submitted form values
// against current form values (detects in-flight typing without false positives).
export function areFormValuesEqual(a: unknown, b: unknown): boolean {
  return stableStringify(a) === stableStringify(b);
}

// Synchronous single-flight guard ensuring overlapping save submissions cannot
// race across pre-mutation awaits and complete out of order.
export async function runSingleFlight(
  inFlightRef: { current: boolean },
  task: () => Promise<void>,
): Promise<boolean> {
  if (inFlightRef.current) {
    return false;
  }
  inFlightRef.current = true;
  try {
    await task();
    return true;
  } finally {
    inFlightRef.current = false;
  }
}
