import { queryOptions } from "@tanstack/react-query";
import { GetToken } from "../utils";
import { withSpan } from "../tracer";
import { buildQueryHeaders } from "./build-query-headers";
import { zenaoClient } from "@/lib/zenao-client";

export type TicketQueryAuthOpts = {
  token?: string | null;
  userId?: string | null;
  teamId?: string | null;
};

export const eventTickets = (
  eventId: string,
  getToken?: GetToken,
  opts?: TicketQueryAuthOpts,
) =>
  queryOptions({
    queryKey: ["tickets", eventId, opts?.userId ?? null, opts?.teamId ?? null],
    queryFn: async () => {
      const token =
        opts?.token !== undefined
          ? opts.token
          : typeof getToken === "function"
            ? await getToken()
            : null;

      return withSpan(`query:backend:event:${eventId}:tickets`, async () => {
        if (!token) {
          throw new Error("User not logged in");
        }

        const data = await zenaoClient.getEventTickets(
          {
            eventId,
          },
          { headers: buildQueryHeaders(token, opts?.teamId) },
        );

        return data;
      });
    },
  });
