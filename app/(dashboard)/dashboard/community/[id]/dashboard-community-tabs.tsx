"use client";

import { useTranslations } from "next-intl";
import { useSelectedLayoutSegment } from "next/navigation";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { Separator } from "@/components/shadcn/separator";
import { useDashboardCommunityContext } from "@/components/providers/dashboard-community-context-provider";

interface DashboardCommunityTabsProps {
  children: React.ReactNode;
}

export default function DashboardCommunityTabs({
  children,
}: DashboardCommunityTabsProps) {
  const t = useTranslations("dashboard.communityDetails.communityTabs");
  const { communityId } = useDashboardCommunityContext();
  const section = useSelectedLayoutSegment() || "general";

  return (
    <div className="w-full min-h-[300px]">
      <RoutedTabNav
        activeValue={section}
        items={[
          {
            value: "general",
            href: `/dashboard/community/${communityId}`,
            label: t("general"),
          },
          {
            value: "members",
            href: `/dashboard/community/${communityId}/members`,
            label: t("members"),
          },
          {
            value: "administrators",
            href: `/dashboard/community/${communityId}/administrators`,
            label: t("administrators"),
          },
          {
            value: "events",
            href: `/dashboard/community/${communityId}/events`,
            label: t("events"),
          },
          {
            value: "payouts",
            href: `/dashboard/community/${communityId}/payouts`,
            label: t("payouts"),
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
