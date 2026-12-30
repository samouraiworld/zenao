import { auth } from "@clerk/nextjs/server";
import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { getTranslations } from "next-intl/server";
import { OrdersList } from "./orders-list";
import {
  ScreenContainer,
  ScreenContainerCentered,
} from "@/components/layout/screen-container";
import { getQueryClient } from "@/lib/get-query-client";
import { eventOptions } from "@/lib/queries/event";
import { userOrders } from "@/lib/queries/order";
import { userInfoOptions } from "@/lib/queries/user";

export default async function OrdersPage() {
  const t = await getTranslations("orders");
  const { getToken, userId } = await auth();
  const token = await getToken();

  const queryClient = getQueryClient();
  const userAddrOpts = userInfoOptions(getToken, userId);
  const userInfo = await queryClient.fetchQuery(userAddrOpts);
  const userProfileId = userInfo?.userId;

  if (!token || !userProfileId) {
    return (
      <ScreenContainerCentered isSignedOutModal>
        {t("log-in")}
      </ScreenContainerCentered>
    );
  }

  const ordersOpts = userOrders(undefined, { token, userId });
  await queryClient.prefetchQuery(ordersOpts);
  const ordersData = queryClient.getQueryData(ordersOpts.queryKey);
  const uniqueEventIds = Array.from(
    new Set(
      (ordersData?.orders ?? []).map((order) => order.eventId).filter(Boolean),
    ),
  );
  await Promise.allSettled(
    uniqueEventIds.map((eventId) =>
      queryClient.prefetchQuery(eventOptions(eventId, { token })),
    ),
  );

  return (
    <HydrationBoundary state={dehydrate(queryClient)}>
      <ScreenContainer>
        <OrdersList initialUserId={userId ?? undefined} />
      </ScreenContainer>
    </HydrationBoundary>
  );
}
