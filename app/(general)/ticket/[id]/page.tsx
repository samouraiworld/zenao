import { auth } from "@clerk/nextjs/server";
import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { notFound } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { TicketsInfo } from "./tickets-info";
import {
  ScreenContainer,
  ScreenContainerCentered,
} from "@/components/layout/screen-container";
import { getQueryClient } from "@/lib/get-query-client";
import { getActiveAccountServer } from "@/lib/active-account/server";
import { userInfoOptions } from "@/lib/queries/user";
import { eventOptions } from "@/lib/queries/event";
import { eventUserRoles } from "@/lib/queries/event-users";
import { imageWidth, imageHeight } from "@/components/features/event/constants";
import { eventTickets } from "@/lib/queries/ticket";

type PageProps = {
  params: Promise<{ id: string }>;
};

export default async function TicketsPage({ params }: PageProps) {
  const { id } = await params;
  const queryClient = getQueryClient();
  const t = await getTranslations("tickets");

  const { getToken, userId } = await auth();
  const token = await getToken();

  const activeAccount = await getActiveAccountServer();
  let activeTeamId = activeAccount?.type === "team" ? activeAccount.id : null;

  let userInfo = null;
  try {
    userInfo = await queryClient.fetchQuery(
      userInfoOptions(getToken, userId, activeTeamId ?? undefined),
    );
  } catch {
    activeTeamId = null;
    userInfo = await queryClient.fetchQuery(userInfoOptions(getToken, userId));
  }
  const actorProfileId = userInfo?.actorId || userInfo?.userId;

  if (!token || !actorProfileId) {
    return (
      <ScreenContainerCentered isSignedOutModal>
        {t("log-in")}
      </ScreenContainerCentered>
    );
  }

  let eventData;
  try {
    eventData = await queryClient.fetchQuery({
      ...eventOptions(id, { token, teamId: activeTeamId }),
    });
  } catch (err) {
    console.error("error", err);
    notFound();
  }

  // Check if active actor (personal or team) is a participant
  const roles = await queryClient.fetchQuery(
    eventUserRoles(id, actorProfileId, { token, teamId: activeTeamId }),
  );

  if (!roles.includes("participant")) {
    // For now not found handler
    notFound();
  }

  await queryClient.prefetchQuery(
    eventTickets(id, undefined, { token, userId, teamId: activeTeamId }),
  );

  return (
    <HydrationBoundary state={dehydrate(queryClient)}>
      <ScreenContainer
        background={{
          src: eventData.imageUri,
          width: imageWidth,
          height: imageHeight,
        }}
      >
        <TicketsInfo
          id={id}
          initialUserId={userId ?? undefined}
          initialTeamId={activeTeamId}
        />
      </ScreenContainer>
    </HydrationBoundary>
  );
}
