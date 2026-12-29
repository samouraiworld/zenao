import { auth } from "@clerk/nextjs/server";
import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { OrderDetails } from "./order-details";
import {
  ScreenContainer,
  ScreenContainerCentered,
} from "@/components/layout/screen-container";
import { getQueryClient } from "@/lib/get-query-client";
import { eventOptions } from "@/lib/queries/event";
import { orderDetails } from "@/lib/queries/order";
import { userInfoOptions } from "@/lib/queries/user";

type PageProps = {
  params: Promise<{ id: string }>;
};

export default async function OrderPage({ params }: PageProps) {
  const { id } = await params;
  const t = await getTranslations("order");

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

  let orderData;
  try {
    orderData = await queryClient.fetchQuery(
      orderDetails(id, undefined, { token, userId }),
    );
  } catch {
    notFound();
  }

  if (orderData.order?.eventId) {
    await queryClient.prefetchQuery(
      eventOptions(orderData.order.eventId, { token }),
    );
  }

  return (
    <HydrationBoundary state={dehydrate(queryClient)}>
      <ScreenContainer>
        <OrderDetails orderId={id} initialUserId={userId ?? undefined} />
      </ScreenContainer>
    </HydrationBoundary>
  );
}
