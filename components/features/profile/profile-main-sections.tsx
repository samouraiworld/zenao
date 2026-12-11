"use client";

import { Suspense } from "react";
import { useTranslations } from "next-intl";

import { Loader2 } from "lucide-react";
import { Separator } from "@/components/shadcn/separator";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { ProfileTabsSchemaType } from "@/types/schemas";
import ProfileEvents from "@/app/(general)/profile/[userId]/[tab]/events";
import ProfilePortfolio from "@/app/(general)/profile/[userId]/[tab]/portfolio";
import { PostCardSkeleton } from "@/components/social-feed/cards/post-card-skeleton";

type ProfileMainSectionsProps = {
  userId: string;
  section: ProfileTabsSchemaType;
  now: number;
};

function ProfileMainSections({
  userId,
  section,
  now,
}: ProfileMainSectionsProps) {
  const t = useTranslations("profile-info");

  return (
    <div className="w-full">
      <RoutedTabNav
        activeValue={section}
        items={[
          {
            value: "events",
            href: `/profile/${userId}`,
            label: t("events"),
          },
          {
            value: "portfolio",
            href: `/profile/${userId}/portfolio`,
            label: t("portfolio"),
          },
        ]}
      />

      <Separator className="mb-3" />

      <div className="flex flex-col gap-6 min-h-0 pt-4">
        {section === "events" && (
          <Suspense fallback={<PostCardSkeleton />}>
            <ProfileEvents userId={userId} now={now} />
          </Suspense>
        )}
        {section === "portfolio" && (
          <Suspense fallback={<Loader2 className="animate-spin" />}>
            <ProfilePortfolio userId={userId} />
          </Suspense>
        )}
      </div>
    </div>
  );
}
export default ProfileMainSections;
