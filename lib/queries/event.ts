import { queryOptions } from "@tanstack/react-query";
import { withSpan } from "../tracer";
import { buildQueryHeaders } from "./build-query-headers";
import { GetToken } from "@/lib/utils";
import { zenaoClient } from "@/lib/zenao-client";
import { eventInfoSchema } from "@/types/schemas";

export type EventQueryAuthOpts = {
  token?: string | null;
  getToken?: GetToken;
  teamId?: string | null;
  password?: string;
};

type BrowserEventAuth = {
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

export const fetchUnlockedEvent = async (
  id: string,
  opts?: EventQueryAuthOpts,
) => {
  return withSpan(`query:backend:event:${id}`, async () => {
    // Reject non-numeric IDs before calling the backend (event IDs are
    // numeric; this prevents bot-triggered parse errors downstream)
    if (!/^\d+$/.test(id)) {
      throw new Error("event not found");
    }
    const stored =
      typeof window !== "undefined" ? browserEventAuth.get(id) : undefined;
    const effectivePassword = opts?.password || stored?.password || "";

    let token: string | null = null;
    let effectiveTeamId: string | null | undefined = opts?.teamId;
    if (opts?.token !== undefined) {
      token = opts.token;
    } else if (stored?.getToken) {
      token = await stored.getToken();
      effectiveTeamId = stored.teamId;
    } else if (opts?.getToken) {
      token = await opts.getToken();
    }

    const headers = token
      ? buildQueryHeaders(token, effectiveTeamId)
      : undefined;
    const res = await zenaoClient.getEvent(
      {
        eventId: id,
        password: effectivePassword,
      },
      headers ? { headers } : undefined,
    );
    if (res.event == null) {
      throw new Error("event not found");
    }
    return eventInfoSchema.parse(res.event);
  });
};

export const eventOptions = (id: string, opts?: EventQueryAuthOpts) =>
  queryOptions({
    queryKey: ["event", id],
    queryFn: () => fetchUnlockedEvent(id, opts),
    staleTime: Infinity,
  });

export const eventGatekeepersEmails = (
  eventId: string,
  getToken: GetToken,
  teamId?: string,
) =>
  queryOptions({
    queryKey: ["event", eventId, "gatekeepers"],
    queryFn: async () => {
      return withSpan(
        `query:backend:event:${eventId}:gatekeepers`,
        async () => {
          const token = await getToken();

          if (!token) {
            throw new Error("not authenticated");
          }

          const data = await zenaoClient.getEventGatekeepers(
            {
              eventId,
            },
            { headers: buildQueryHeaders(token, teamId) },
          );

          return data;
        },
      );
    },
  });
