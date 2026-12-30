"use client";

import { useSuspenseQuery } from "@tanstack/react-query";
import { memo, useMemo } from "react";
import { useAuth } from "@clerk/nextjs";
import { z } from "zod";
import { useEditUserProfile } from "@/lib/mutations/profile";
import { profileOptions } from "@/lib/queries/profile";
import { userInfoOptions } from "@/lib/queries/user";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import {
  PortfolioItem,
  ProfileDetails,
  profileDetailsSchema,
  storedPortfolioItemSchema,
} from "@/types/schemas";
import { MarkdownPreview } from "@/components/widgets/markdown-preview";

import { PortfolioTab } from "@/components/portfolio/portfolio-tab";

type ProfilePortfolioProps = {
  userId: string;
};

const MemoizedVideoPreview = memo(({ uri }: { uri: string }) => (
  <MarkdownPreview
    className="w-full pointer-events-none"
    markdownString={uri}
  />
));
MemoizedVideoPreview.displayName = "MemoizedVideoPreview";

export default function ProfilePortfolio({ userId }: ProfilePortfolioProps) {
  const { getToken, userId: authId } = useAuth();
  const { data: authUserInfo } = useSuspenseQuery(
    userInfoOptions(getToken, authId),
  );
  const isOwner = authUserInfo?.userId === userId;

  const { data: consultedProfile } = useSuspenseQuery(profileOptions(userId));

  const rawSerialized = consultedProfile?.bio ?? "";
  const { data: profile, ok: decodedOk } = useMemo(
    () =>
      tryDeserializeWithFrontMatter({
        serialized: rawSerialized,
        schema: profileDetailsSchema,
        defaultValue: {
          bio: "",
          socialMediaLinks: [],
          location: "",
          shortBio: "",
          bannerUri: "",
          experiences: [],
          skills: [],
          portfolio: [],
        },
        contentFieldName: "bio",
      }),
    [rawSerialized],
  );

  const { portfolio } = profile;

  const { editUser } = useEditUserProfile();

  const onSave = async (newPortfolio: PortfolioItem[]) => {
    if (!decodedOk) {
      throw new Error(
        "Refusing to overwrite profile bio because existing metadata could not be decoded safely.",
      );
    }
    const validatedPortfolio = z
      .array(storedPortfolioItemSchema)
      .parse(newPortfolio);
    const token = await getToken();
    if (!token) throw new Error("invalid clerk token");

    const bio = serializeWithFrontMatter<Omit<ProfileDetails, "bio">>(
      profile.bio,
      { ...profile, portfolio: validatedPortfolio },
    );

    await editUser({
      userId,
      token,
      avatarUri: consultedProfile?.avatarUri ?? "",
      displayName: consultedProfile?.displayName ?? "",
      bio,
    });
  };
  return (
    <PortfolioTab
      portfolioItems={portfolio}
      isOwner={isOwner}
      onSave={onSave}
      canSave={decodedOk}
      sourceRevision={decodedOk ? rawSerialized : null}
    />
  );
}
