"use client";

import { useTranslations } from "next-intl";
import { Suspense, useMemo } from "react";
import { Loader2 } from "lucide-react";
import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { Separator } from "@/components/shadcn/separator";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import {
  CommunityTabsSchemaType,
  socialFeedPostFormSchema,
  SocialFeedPostFormSchemaType,
} from "@/types/schemas";
import { userInfoOptions } from "@/lib/queries/user";
import { communityUserRoles } from "@/lib/queries/community";
import SocialFeedForm from "@/components/social-feed/forms/social-feed-form";
import { PostCardSkeleton } from "@/components/social-feed/cards/post-card-skeleton";
import CommunityChat from "@/app/(general)/community/(general)/[id]/[tab]/chat";
import CommunityEvents from "@/app/(general)/community/(general)/[id]/[tab]/events";
import CommunityMembers from "@/app/(general)/community/(general)/[id]/[tab]/members";
import CommunityPortfolio from "@/app/(general)/community/(general)/[id]/[tab]/portfolio";
import CommunityProposals from "@/app/(general)/community/(general)/[id]/[tab]/proposals";
import CommunityPolls from "@/app/(general)/community/(general)/[id]/[tab]/votes";

type CommunityMainSectionsProps = {
  communityId: string;
  section: CommunityTabsSchemaType;
  now: number;
};

function CommunityMainSections({
  communityId,
  section,
  now,
}: CommunityMainSectionsProps) {
  const t = useTranslations("community");

  const { getToken, userId } = useAuth();
  const { data: userInfo } = useSuspenseQuery(
    userInfoOptions(getToken, userId),
  );
  const userProfileId = userInfo?.userId || "";
  const { data: userRoles } = useSuspenseQuery(
    communityUserRoles(communityId, userProfileId),
  );
  const isMember = useMemo(
    () => userRoles.includes("member") || userRoles.includes("administrator"),
    [userRoles],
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
    <div className="w-full">
      <RoutedTabNav
        activeValue={section}
        items={[
          {
            value: "chat",
            href: `/community/${communityId}`,
            label: t("chat"),
          },
          {
            value: "votes",
            href: `/community/${communityId}/votes`,
            label: t("votes"),
          },
          {
            value: "events",
            href: `/community/${communityId}/events`,
            label: t("events"),
          },
          {
            value: "members",
            href: `/community/${communityId}/members`,
            label: t("members"),
          },
          {
            value: "portfolio",
            href: `/community/${communityId}/portfolio`,
            label: t("portfolio"),
          },
        ]}
      />

      <Separator className="mb-3" />

      <div className="flex flex-col gap-6 min-h-0 pt-4">
        {(section === "chat" || section === "votes") && isMember && (
          <SocialFeedForm orgType="community" orgId={communityId} form={form} />
        )}

        {section === "chat" && (
          <Suspense fallback={<PostCardSkeleton />}>
            <CommunityChat communityId={communityId} />
          </Suspense>
        )}
        {section === "votes" && (
          <Suspense fallback={<PostCardSkeleton />}>
            <CommunityPolls communityId={communityId} />
          </Suspense>
        )}
        {section === "events" && (
          <Suspense fallback={<Loader2 className="animate-spin" />}>
            <CommunityEvents communityId={communityId} now={now} />
          </Suspense>
        )}
        {section === "members" && (
          <Suspense fallback={<Loader2 className="animate-spin" />}>
            <CommunityMembers communityId={communityId} />
          </Suspense>
        )}
        {section === "portfolio" && (
          <Suspense fallback={<Loader2 className="animate-spin" />}>
            <CommunityPortfolio communityId={communityId} />
          </Suspense>
        )}
        {section === "proposals" && (
          <Suspense fallback={<Loader2 className="animate-spin" />}>
            <CommunityProposals />
          </Suspense>
        )}
      </div>
    </div>
  );
}

export default CommunityMainSections;
