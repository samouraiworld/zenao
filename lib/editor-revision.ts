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
  serializedDescription,
}: {
  displayName?: string | null;
  avatarUri?: string | null;
  bannerUri?: string | null;
  administrators?: readonly string[] | null;
  serializedDescription: string;
}): string {
  return JSON.stringify([
    displayName ?? "",
    avatarUri ?? "",
    bannerUri ?? "",
    administrators ?? [],
    serializedDescription,
  ]);
}
