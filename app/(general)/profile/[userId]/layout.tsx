import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { notFound } from "next/navigation";
import { Metadata } from "next";
import { ProfileInfoLayout } from "./profile-info-layout";
import { ScreenContainer } from "@/components/layout/screen-container";
import { getQueryClient } from "@/lib/get-query-client";
import { profileOptions } from "@/lib/queries/profile";

import { profileDetailsSchema } from "@/types/schemas";
import { deserializeWithFrontMatter } from "@/lib/serialization";
import { web2URL } from "@/lib/uris";

type PageProps = {
  params: Promise<{ userId: string }>;
  children?: React.ReactNode;
};

export const revalidate = 60;

export async function generateStaticParams() {
  return [];
}

export async function generateMetadata({
  params,
}: PageProps): Promise<Metadata> {
  const { userId } = await params;

  // Validate userId is numeric before calling backend (prevents strconv.ParseUint errors)
  if (!/^\d+$/.test(userId)) {
    notFound();
  }

  const queryClient = getQueryClient();

  try {
    const profileData = await queryClient.fetchQuery(profileOptions(userId));

    if (
      !profileData?.bio &&
      !profileData?.displayName &&
      !profileData?.avatarUri
    ) {
      notFound();
    }

    const profileDetails = deserializeWithFrontMatter({
      serialized: profileData?.bio,
      schema: profileDetailsSchema,
      defaultValue: {
        portfolio: [],
        bio: "",
        socialMediaLinks: [],
        location: "",
        shortBio: "",
        bannerUri: "",
        experiences: [],
        skills: [],
      },
      contentFieldName: "bio",
    });

    return {
      title: `${profileData.displayName} - Zenao`,
      description: profileDetails.shortBio || profileDetails.bio || undefined,
      openGraph: {
        title: `${profileData.displayName}`,
        description: profileDetails.shortBio || profileDetails.bio || undefined,
        images: [
          {
            url: web2URL(profileData.avatarUri),
          },
          {
            url: web2URL(profileDetails.bannerUri),
          },
        ],
      },
    };
  } catch (e) {
    console.log("Failed to fetch profile: ", e);
    notFound();
  }
}

export default async function ProfilePageLayout({
  params,
  children,
}: PageProps) {
  const queryClient = getQueryClient();
  const { userId } = await params;

  // Validate userId is numeric before calling backend
  if (!userId || !/^\d+$/.test(userId)) {
    notFound();
  }

  try {
    await queryClient.prefetchQuery(profileOptions(userId));
  } catch {
    // Backend unreachable during SSR — client-side query will retry
  }

  let dehydratedState;
  try {
    dehydratedState = dehydrate(queryClient);
  } catch (err) {
    console.error(
      "Failed to dehydrate query client on /profile/[userId]:",
      err,
    );
    dehydratedState = { queries: [], mutations: [] };
  }

  return (
    <HydrationBoundary state={dehydratedState}>
      <ScreenContainer>
        <ProfileInfoLayout userId={userId}>{children}</ProfileInfoLayout>
      </ScreenContainer>
    </HydrationBoundary>
  );
}
