import { queryOptions } from "@tanstack/react-query";
import { withSpan } from "../tracer";
import { buildQueryHeaders } from "./build-query-headers";
import {
  clearBrowserEventAuth,
  type EventQueryAuthOpts,
  getBrowserEventAuth,
  setBrowserEventAuth,
} from "./event-auth";
import { zenaoClient } from "@/lib/zenao-client";
import type { GetToken } from "@/lib/utils";
import { eventInfoSchema } from "@/types/schemas";

export {
  clearBrowserEventAuth,
  type EventQueryAuthOpts,
  getBrowserEventAuth,
  setBrowserEventAuth,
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
    const stored = getBrowserEventAuth(id);
    const effectivePassword = opts?.password || stored?.password || "";

    let token: string | null = null;
    let effectiveTeamId: string | null | undefined = opts?.teamId;
    if (opts?.token !== undefined) {
      token = opts.token;
    } else if (typeof stored?.getToken === "function") {
      token = await stored.getToken();
      effectiveTeamId = stored.teamId;
    } else if (typeof opts?.getToken === "function") {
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
          const token =
            typeof getToken === "function" ? await getToken() : null;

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
