import { auth } from "@clerk/nextjs/server";
import { notFound } from "next/navigation";
import { EventTicketScanner } from "./event-ticket-scanner";
import { getQueryClient } from "@/lib/get-query-client";
import { eventOptions } from "@/lib/queries/event";
import { EventScreenContainer } from "@/components/features/event/event-screen-container";
import { withEventRoleRestrictions } from "@/lib/permissions/with-roles-required";
import getActor from "@/lib/utils/actor";

type Props = {
  params: Promise<{ id: string }>;
};

async function ScannerPage({ params }: Props) {
  const p = await params;

  const queryClient = getQueryClient();
  const { getToken } = await auth();
  const token = await getToken();
  const actor = await getActor();
  const teamId = actor?.type === "team" ? actor.actingAs : undefined;

  let eventData;
  try {
    eventData = await queryClient.fetchQuery({
      ...eventOptions(p.id, { token, teamId }),
    });
  } catch (err) {
    console.error("error", err);
    notFound();
  }

  return (
    <EventScreenContainer id={p.id} authOpts={{ token, teamId }}>
      <EventTicketScanner eventId={p.id} eventData={eventData} />
    </EventScreenContainer>
  );
}

export default withEventRoleRestrictions(
  ScannerPage,
  ["organizer", "gatekeeper"],
  {
    notFoundOnFail: true,
  },
);
