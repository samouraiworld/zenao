"use client";

import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { memo, useMemo, useRef } from "react";
import { useAuth } from "@clerk/nextjs";
import { z } from "zod";
import { useEditUserProfile } from "@/lib/mutations/profile";
import { profileOptions } from "@/lib/queries/profile";
import { userInfoOptions } from "@/lib/queries/user";
import { zenaoClient } from "@/lib/zenao-client";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import { buildProfileRevision } from "@/lib/editor-revision";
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
  const queryClient = useQueryClient();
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

  const recordRevision = useMemo(
    () =>
      buildProfileRevision({
        displayName: consultedProfile?.displayName,
        avatarUri: consultedProfile?.avatarUri,
        serializedBio: rawSerialized,
      }),
    [consultedProfile?.displayName, consultedProfile?.avatarUri, rawSerialized],
  );

  const latestRecordStateRef = useRef({ decodedOk, recordRevision });
  latestRecordStateRef.current = { decodedOk, recordRevision };

  const { portfolio } = profile;

  const { editUser } = useEditUserProfile();

  const onSave = async (newPortfolio: PortfolioItem[]) => {
    const expectedRevision = recordRevision;
    if (
      !decodedOk ||
      !latestRecordStateRef.current.decodedOk ||
      latestRecordStateRef.current.recordRevision !== expectedRevision
    ) {
      throw new Error(
        "Refusing to overwrite profile bio because existing metadata could not be decoded safely.",
      );
    }
    const validatedPortfolio = z
      .array(storedPortfolioItemSchema)
      .parse(newPortfolio);
    const token = await getToken();
    if (!token) throw new Error("invalid clerk token");

    const freshProfileRes = await zenaoClient.getUsersProfile({
      ids: [userId],
    });
    const liveServerProfile =
      freshProfileRes?.profiles?.find((p) => p.userId === userId) ??
      freshProfileRes?.profiles?.[0];
    const cachedProfile = queryClient.getQueryData(
      profileOptions(userId).queryKey,
    );
    const liveProfile = liveServerProfile ?? cachedProfile;
    const liveDecodedOk = liveProfile
      ? tryDeserializeWithFrontMatter({
          serialized: liveProfile.bio ?? "",
          schema: profileDetailsSchema,
          contentFieldName: "bio",
        }).ok
      : latestRecordStateRef.current.decodedOk;
    const liveRevision = liveProfile
      ? buildProfileRevision({
          displayName: liveProfile.displayName,
          avatarUri: liveProfile.avatarUri,
          serializedBio: liveProfile.bio ?? "",
        })
      : latestRecordStateRef.current.recordRevision;

    if (
      !latestRecordStateRef.current.decodedOk ||
      !liveDecodedOk ||
      latestRecordStateRef.current.recordRevision !== expectedRevision ||
      liveRevision !== expectedRevision
    ) {
      throw new Error(
        "Refusing to overwrite profile bio because a newer record revision arrived while saving.",
      );
    }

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
      sourceRevision={decodedOk ? recordRevision : null}
    />
  );
}
