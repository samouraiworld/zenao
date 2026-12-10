import React, { Suspense } from "react";
import { Metadata } from "next";
import { notFound } from "next/navigation";
import { EventInfoLayout } from "./event-info-layout";
import { EventScreenContainer } from "@/components/features/event/event-screen-container";
import { getQueryClient } from "@/lib/get-query-client";
import { eventOptions } from "@/lib/queries/event";
import { web2URL } from "@/lib/uris";
import EventDashboardQuickAccessBanner from "@/components/features/event/event-dashboard-quick-access-banner";
import { isValidUint64Id } from "@/lib/route-id";

type Props = {
  params: Promise<{ id: string }>;
  children?: React.ReactNode;
};

function formatMetadataDescription(raw?: string): string | undefined {
  if (!raw?.trim()) {
    return undefined;
  }

  const plain = raw
    .replace(/!\[([^\]]*)\]\([^)]+\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/(^|\n)\s{0,3}(?:#{1,6}\s+|>\s*|[-*+]\s+|\d+\.\s+)/g, "$1")
    .replace(/[`*_~]+/g, "")
    .replace(/\s+/g, " ")
    .trim();

  if (!plain) {
    return undefined;
  }

  return [...plain].slice(0, 160).join("");
}

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { id } = await params;

  if (!isValidUint64Id(id)) {
    notFound();
  }

  let event;

  try {
    const queryClient = getQueryClient();
    event = await queryClient.fetchQuery(eventOptions(id));
    const description = formatMetadataDescription(event.description);
    const imageUrl = web2URL(event.imageUri);
    return {
      title: event.title,
      ...(description ? { description } : {}),
      openGraph: {
        title: event.title,
        ...(description ? { description } : {}),
        type: "website",
        images: [{ url: imageUrl }],
      },
      twitter: {
        card: "summary_large_image",
        title: event.title,
        ...(description ? { description } : {}),
        images: [imageUrl],
      },
    };
  } catch {
    notFound();
  }
}

export default async function EventLayout({ params, children }: Props) {
  const p = await params;

  if (!isValidUint64Id(p.id)) {
    notFound();
  }

  let event;

  try {
    const queryClient = getQueryClient();
    event = await queryClient.fetchQuery(eventOptions(p.id));
  } catch {
    notFound();
  }

  return (
    <EventScreenContainer id={p.id}>
      <div className="flex flex-col gap-8">
        <Suspense fallback={null}>
          <EventDashboardQuickAccessBanner eventId={p.id} />
        </Suspense>
        <EventInfoLayout eventId={p.id} data={event} />
        <div>{children}</div>
      </div>
    </EventScreenContainer>
  );
}
