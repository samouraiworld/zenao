import { queryOptions } from "@tanstack/react-query";
import { withSpan } from "../tracer";
import { buildQueryHeaders } from "./build-query-headers";
import { GetToken } from "@/lib/utils";
import { zenaoClient } from "@/lib/zenao-client";
import { eventInfoSchema } from "@/types/schemas";

export type EventQueryAuthOpts = {
  token?: string | null;
  getToken?: GetToken;
  teamId?: string;
  password?: string;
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
    const token =
      opts?.token !== undefined
        ? opts.token
        : opts?.getToken
          ? await opts.getToken()
          : null;
    const headers = token ? buildQueryHeaders(token, opts?.teamId) : undefined;
    const res = await zenaoClient.getEvent(
      {
        eventId: id,
        password: opts?.password ?? "",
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
