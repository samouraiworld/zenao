import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { notFound } from "next/navigation";
import { imageHeight, imageWidth } from "./constants";
import { ExclusiveEventGuard } from "./event-exclusive-guard";
import { EventQueryAuthOpts, eventOptions } from "@/lib/queries/event";
import { getQueryClient } from "@/lib/get-query-client";
import { ScreenContainer } from "@/components/layout/screen-container";

type Props = {
  id: string;
  authOpts?: EventQueryAuthOpts;
  children?: React.ReactNode;
};

export async function EventScreenContainer({ id, authOpts, children }: Props) {
  const queryClient = getQueryClient();

  let eventData;
  try {
    eventData = await queryClient.fetchQuery(eventOptions(id, authOpts));
  } catch {
    notFound();
  }

  const exclusive = eventData.privacy?.eventPrivacy.case === "guarded";

  const content = (
    <ScreenContainer
      background={{
        src: eventData.imageUri,
        width: imageWidth,
        height: imageHeight,
      }}
    >
      {children}
    </ScreenContainer>
  );

  return (
    <HydrationBoundary state={dehydrate(queryClient)}>
      <ExclusiveEventGuard
        eventId={id}
        title={eventData.title}
        imageUri={eventData.imageUri}
        exclusive={exclusive}
      >
        {content}
      </ExclusiveEventGuard>
    </HydrationBoundary>
  );
}
