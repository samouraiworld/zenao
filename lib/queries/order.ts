import { queryOptions } from "@tanstack/react-query";
import { withSpan } from "../tracer";
import { buildQueryHeaders } from "./build-query-headers";
import { zenaoClient } from "@/lib/zenao-client";
import { GetToken } from "@/lib/utils";

export type OrderQueryAuthOpts = {
  token?: string | null;
  userId?: string | null;
  teamId?: string | null;
};

async function resolveOrderToken(
  getToken?: GetToken,
  opts?: OrderQueryAuthOpts,
): Promise<string | null> {
  if (opts?.token !== undefined) {
    return opts.token;
  }
  if (typeof getToken === "function") {
    return getToken();
  }
  return null;
}

export const orderDetails = (
  orderId: string,
  getToken?: GetToken,
  opts?: OrderQueryAuthOpts,
) =>
  queryOptions({
    queryKey: ["order", orderId, opts?.userId ?? null, opts?.teamId ?? null],
    queryFn: async () => {
      const token = await resolveOrderToken(getToken, opts);

      return withSpan(`query:backend:order:${orderId}`, async () => {
        if (!token) {
          throw new Error("User not logged in");
        }

        const data = await zenaoClient.getOrderDetails(
          { orderId },
          { headers: buildQueryHeaders(token, opts?.teamId ?? null) },
        );

        return data;
      });
    },
  });

export const userOrders = (getToken?: GetToken, opts?: OrderQueryAuthOpts) =>
  queryOptions({
    queryKey: ["orders", opts?.userId ?? null, opts?.teamId ?? null],
    queryFn: async () => {
      const token = await resolveOrderToken(getToken, opts);

      return withSpan("query:backend:orders", async () => {
        if (!token) {
          throw new Error("User not logged in");
        }

        const data = await zenaoClient.getUserOrders(
          {},
          { headers: buildQueryHeaders(token, opts?.teamId ?? null) },
        );

        return data;
      });
    },
  });
