"use client";

import { useTranslations } from "next-intl";
import { useMemo } from "react";
import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useSelectedLayoutSegment } from "next/navigation";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { Separator } from "@/components/shadcn/separator";
import { userInfoOptions } from "@/lib/queries/user";
import { eventUserRoles } from "@/lib/queries/event-users";
import {
  EventInfoTabsSchemaType,
  socialFeedPostFormSchema,
  SocialFeedPostFormSchemaType,
} from "@/types/schemas";
import SocialFeedForm from "@/components/social-feed/forms/social-feed-form";

export function EventTabs({
  eventId,
  children,
}: {
  eventId: string;
  children?: React.ReactNode;
}) {
  const t = useTranslations("event");

  const section = useSelectedLayoutSegment() || "description";

  return (
    <div className="w-full min-h-[300px]">
      <RoutedTabNav
        activeValue={section}
        items={[
          {
            value: "description",
            href: `/event/${eventId}`,
            label: t("about-event"),
          },
          {
            value: "feed",
            href: `/event/${eventId}/feed`,
            label: t("discussion"),
          },
          {
            value: "votes",
            href: `/event/${eventId}/votes`,
            label: t("votes"),
          },
        ]}
      />
      <Separator className="mb-3" />

      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-6 min-h-0 pt-4">
          <MainEventSectionsContent
            eventId={eventId}
            section={section as unknown as EventInfoTabsSchemaType}
          >
            {children}
          </MainEventSectionsContent>
        </div>
      </div>
    </div>
  );
}

function MainEventSectionsContent({
  eventId,
  section,
  children,
}: {
  eventId: string;
  section: EventInfoTabsSchemaType;
  children?: React.ReactNode;
}) {
  const { getToken, userId } = useAuth();
  const { data: userInfo } = useSuspenseQuery(
    userInfoOptions(getToken, userId),
  );
  const userProfileId = userInfo?.userId || "";

  const { data: roles } = useSuspenseQuery(
    eventUserRoles(eventId, userProfileId, { getToken }),
  );

  const isOrganizer = useMemo(() => roles.includes("organizer"), [roles]);
  const isParticipant = useMemo(() => roles.includes("participant"), [roles]);
  const isMember = useMemo(
    () => isOrganizer || isParticipant,
    [isOrganizer, isParticipant],
  );
  const form = useForm<SocialFeedPostFormSchemaType>({
    mode: "all",
    resolver: zodResolver(socialFeedPostFormSchema),
    defaultValues: {
      content: "",
      question: "",
      options: [{ text: "" }, { text: "" }],
      allowMultipleOptions: false,
      duration: {
        days: 1,
        hours: 0,
        minutes: 0,
      },
    },
  });

  return (
    <>
      {section !== "description" && isMember && (
        <SocialFeedForm orgId={eventId} orgType="event" form={form} />
      )}
      {children}
    </>
  );
}
