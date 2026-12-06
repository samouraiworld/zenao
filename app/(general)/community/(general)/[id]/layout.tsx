import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { notFound } from "next/navigation";
import { Metadata } from "next";
import CommunityInfoLayout from "./community-info-layout";
import { getQueryClient } from "@/lib/get-query-client";
import { ScreenContainer } from "@/components/layout/screen-container";
import {
  communityInfo,
  communityUsersWithRoles,
} from "@/lib/queries/community";
import { profileOptions } from "@/lib/queries/profile";
import { web2URL } from "@/lib/uris";
import { deserializeWithFrontMatter } from "@/lib/serialization";
import { communityDetailsSchema } from "@/types/schemas";

interface PageProps {
  params: Promise<{ id: string }>;
  children?: React.ReactNode;
}

// enable ssg for all events
export async function generateStaticParams() {
  return [];
}

export async function generateMetadata({
  params,
}: PageProps): Promise<Metadata> {
  const { id: communityId } = await params;

  // Validate communityId is numeric before calling backend (prevents strconv.ParseUint errors)
  if (!communityId || !/^\d+$/.test(communityId)) {
    notFound();
  }

  const queryClient = getQueryClient();

  let communityData;

  try {
    communityData = await queryClient.fetchQuery(communityInfo(communityId));
  } catch (_) {
    notFound();
  }

  const { description, shortDescription } = deserializeWithFrontMatter({
    serialized: communityData.description || "",
    schema: communityDetailsSchema,
    defaultValue: {
      description: "",
      shortDescription: "",
      socialMediaLinks: [],
      portfolio: [],
    },
    contentFieldName: "description",
  });

  return {
    title: communityData.displayName,
    description: shortDescription || description || "",
    openGraph: {
      title: communityData.displayName,
      description: shortDescription || description || "",
      images: [
        {
          url: web2URL(communityData.avatarUri),
        },
        {
          url: web2URL(communityData.bannerUri),
        },
      ],
    },
  };
}

// revalidate every 60 seconds
export const revalidate = 60;

async function CommunityPageLayout({ params, children }: PageProps) {
  const queryClient = getQueryClient();
  const { id: communityId } = await params;

  // Validate communityId is numeric before calling backend
  if (!communityId || !/^\d+$/.test(communityId)) {
    notFound();
  }

  let communityData;
  try {
    communityData = await queryClient.fetchQuery(communityInfo(communityId));
  } catch (err) {
    console.error("error", err);
    notFound();
  }

  const prefetchTasks: Promise<unknown>[] = communityData.administrators.map(
    (admin) => queryClient.prefetchQuery(profileOptions(admin)),
  );

  // Prefetch all members profiles cleanly without rejecting SSR dehydration on transient errors
  try {
    const members = await queryClient.fetchQuery(
      communityUsersWithRoles(communityId, ["member"]),
    );
    for (const member of members) {
      prefetchTasks.push(
        queryClient.prefetchQuery(profileOptions(member.entityId)),
      );
    }
  } catch {
    // Client-side query will retry if needed
  }

  prefetchTasks.push(
    queryClient.prefetchQuery(communityUsersWithRoles(communityId, ["event"])),
  );

  await Promise.allSettled(prefetchTasks);

  let dehydratedState;
  try {
    dehydratedState = dehydrate(queryClient);
  } catch (err) {
    console.error("Failed to dehydrate query client on /community/[id]:", err);
    dehydratedState = { queries: [], mutations: [] };
  }

  return (
    <HydrationBoundary state={dehydratedState}>
      <ScreenContainer
        background={{
          src:
            communityData.bannerUri.length > 0
              ? communityData.bannerUri
              : "/images/community-image-fallback.png",
          width: 3840,
          height: 720,
        }}
      >
        <CommunityInfoLayout communityId={communityId}>
          {children}
        </CommunityInfoLayout>
      </ScreenContainer>
    </HydrationBoundary>
  );
}

export default CommunityPageLayout;
