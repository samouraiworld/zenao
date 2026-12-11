"use client";

import { useSelectedLayoutSegment } from "next/navigation";
import { useTranslations } from "next-intl";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { Separator } from "@/components/shadcn/separator";
import { useDashboardEventContext } from "@/components/providers/dashboard-event-context-provider";
import { EventUserRole } from "@/lib/queries/event-users";
import useActor from "@/hooks/use-actor";

export default function DashboardEventTabs({
  children,
  roles,
}: {
  children: React.ReactNode;
  roles: EventUserRole[];
}) {
  const actor = useActor();
  const plan = actor?.plan || "free";
  const isOrganizer = roles.includes("organizer");
  const isPro = plan === "pro";

  const t = useTranslations("dashboard.eventDetails.eventTabs");
  const { eventId } = useDashboardEventContext();
  const section = useSelectedLayoutSegment() || "general";

  return (
    <div className="w-full min-h-[300px]">
      <RoutedTabNav
        activeValue={section}
        items={[
          {
            value: "general",
            href: `/dashboard/event/${eventId}`,
            label: t("general"),
            visible: isOrganizer,
          },
          {
            value: "participants",
            href: `/dashboard/event/${eventId}/participants`,
            label: t("participants"),
          },
          {
            value: "gatekeepers",
            href: `/dashboard/event/${eventId}/gatekeepers`,
            label: t("gatekeepers"),
            visible: isOrganizer,
          },
          {
            value: "broadcast",
            href: `/dashboard/event/${eventId}/broadcast`,
            label: t("broadcast"),
            visible: isOrganizer,
            locked: !isPro,
          },
        ]}
      />
      <Separator className="mb-3" />

      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-6 min-h-0 pt-4">{children}</div>
      </div>
    </div>
  );
}
