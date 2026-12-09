import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { notFound } from "next/navigation";
import PostInfo from "./post-info";
import { getQueryClient } from "@/lib/get-query-client";
import { OrgType } from "@/lib/organization";
import { ScreenContainer } from "@/components/layout/screen-container";
import { EventScreenContainer } from "@/components/features/event/event-screen-container";
import { feedPost } from "@/lib/queries/social-feed";
import { eventOptions } from "@/lib/queries/event";
import { communityInfo } from "@/lib/queries/community";

interface PageProps {
  params: Promise<{ orgType: string; orgId: string; postId: string }>;
}

const COMMUNITY_BANNER_FALLBACK = "/images/community-image-fallback.png";

export default async function SocialFeedPostPage({ params }: PageProps) {
  const queryClient = getQueryClient();
  const { orgType, orgId, postId } = await params;

  if (orgType !== "community" && orgType !== "event") {
    notFound();
  }

  const feedId = `${orgType}:${orgId}:main`;

  if (orgType === "event") {
    let eventData;
    try {
      eventData = await queryClient.fetchQuery(eventOptions(orgId));
    } catch {
      notFound();
    }

    const exclusive = eventData.privacy?.eventPrivacy.case === "guarded";
    if (!exclusive) {
      try {
        await queryClient.fetchQuery(feedPost(postId, ""));
      } catch (error) {
        console.error("Error fetching post:", error);
        notFound();
      }
    }

    return (
      <HydrationBoundary state={dehydrate(queryClient)}>
        <EventScreenContainer id={orgId}>
          <PostInfo
            orgType={orgType as OrgType}
            orgId={orgId}
            postId={postId}
            feedId={feedId}
          />
        </EventScreenContainer>
      </HydrationBoundary>
    );
  }

  try {
    await queryClient.fetchQuery(feedPost(postId, ""));
  } catch (error) {
    console.error("Error fetching post:", error);
    notFound();
  }

  let backgroundSrc = "";
  let backgroundWidth = 0;
  let backgroundHeight = 0;

  try {
    const communityData = await queryClient.fetchQuery(communityInfo(orgId));
    backgroundSrc =
      communityData.bannerUri.length > 0
        ? communityData.bannerUri
        : COMMUNITY_BANNER_FALLBACK;
    backgroundWidth = 3840;
    backgroundHeight = 720;
  } catch {
    notFound();
  }

  return (
    <HydrationBoundary state={dehydrate(queryClient)}>
      <ScreenContainer
        background={{
          src: backgroundSrc,
          width: backgroundWidth,
          height: backgroundHeight,
        }}
      >
        <PostInfo
          orgType={orgType as OrgType}
          orgId={orgId}
          postId={postId}
          feedId={feedId}
        />
      </ScreenContainer>
    </HydrationBoundary>
  );
}
