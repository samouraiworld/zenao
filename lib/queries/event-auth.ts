import type { GetToken } from "@/lib/utils";

export type EventQueryAuthOpts = {
  token?: string | null;
  getToken?: GetToken;
  teamId?: string | null;
  password?: string;
};

export type BrowserEventAuth = {
  password?: string;
  getToken?: GetToken;
  teamId?: string | null;
};

// Browser-only cache of the active unlock credentials for a given eventId so
// `invalidateQueries(eventOptions(eventId))` (from mutations/polling) does not
// drop the password or verified actor and overwrite unlocked fields with
// server-redacted placeholders. Never read or written during SSR.
const browserEventAuth = new Map<string, BrowserEventAuth>();

export const setBrowserEventAuth = (id: string, auth: BrowserEventAuth) => {
  if (typeof window === "undefined") {
    return;
  }
  browserEventAuth.set(id, auth);
};

export const clearBrowserEventAuth = (id: string) => {
  if (typeof window === "undefined") {
    return;
  }
  browserEventAuth.delete(id);
};

export const getBrowserEventAuth = (
  id: string,
): BrowserEventAuth | undefined => {
  if (typeof window === "undefined") {
    return undefined;
  }
  return browserEventAuth.get(id);
};
