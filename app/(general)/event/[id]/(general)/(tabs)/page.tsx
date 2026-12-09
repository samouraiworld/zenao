import { notFound } from "next/navigation";
import { EventDescription } from "./event-description";
import { eventOptions } from "@/lib/queries/event";
import { getQueryClient } from "@/lib/get-query-client";
import { isValidUint64Id } from "@/lib/route-id";

type Props = {
  params: Promise<{ id: string }>;
};

export default async function DescriptionPage({ params }: Props) {
  const { id } = await params;

  if (!isValidUint64Id(id)) {
    notFound();
  }

  const queryClient = getQueryClient();

  try {
    await queryClient.fetchQuery(eventOptions(id));
  } catch {
    notFound();
  }

  return <EventDescription id={id} />;
}
