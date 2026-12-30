"use client";

import { useSuspenseQuery } from "@tanstack/react-query";
import { memo, useMemo, useRef } from "react";
import { useAuth } from "@clerk/nextjs";
import { z } from "zod";
import {
  communityInfo as communityInfoQuery,
  communityUserRoles,
} from "@/lib/queries/community";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import { buildCommunityRevision } from "@/lib/editor-revision";
import {
  CommunityDetails,
  communityDetailsSchema,
  PortfolioItem,
  storedPortfolioItemSchema,
} from "@/types/schemas";
import { useEditCommunity } from "@/lib/mutations/community-edit";
import { zenaoClient } from "@/lib/zenao-client";
import { userInfoOptions } from "@/lib/queries/user";
import { MarkdownPreview } from "@/components/widgets/markdown-preview";

import { useAnalyticsEvents } from "@/hooks/use-analytics-events";
import { PortfolioTab } from "@/components/portfolio/portfolio-tab";

type CommunityPortfolioProps = {
  communityId: string;
};

const MemoizedVideoPreview = memo(({ uri }: { uri: string }) => (
  <MarkdownPreview
    className="w-full pointer-events-none"
    markdownString={uri}
  />
));
MemoizedVideoPreview.displayName = "MemoizedVideoPreview";

export default function CommunityPortfolio({
  communityId,
}: CommunityPortfolioProps) {
  const { getToken, userId } = useAuth();
  const { trackEvent } = useAnalyticsEvents();
  const { data: userInfo } = useSuspenseQuery(
    userInfoOptions(getToken, userId),
  );
  const { data: userRoles = [] } = useSuspenseQuery(
    communityUserRoles(communityId, userInfo?.userId),
  );

  const { data: communityInfo } = useSuspenseQuery(
    communityInfoQuery(communityId),
  );
  const isAdmin = userRoles.includes("administrator");

  const rawSerialized = communityInfo?.description ?? "";
  const {
    data: { portfolio, ...otherDetails },
    ok: decodedOk,
  } = useMemo(
    () =>
      tryDeserializeWithFrontMatter({
        contentFieldName: "description",
        schema: communityDetailsSchema,
        serialized: rawSerialized,
        defaultValue: {
          description: "",
          shortDescription: "",
          portfolio: [],
          socialMediaLinks: [],
        },
      }),
    [rawSerialized],
  );

  const recordRevision = useMemo(
    () =>
      buildCommunityRevision({
        displayName: communityInfo?.displayName,
        avatarUri: communityInfo?.avatarUri,
        bannerUri: communityInfo?.bannerUri,
        serializedDescription: rawSerialized,
      }),
    [
      communityInfo?.displayName,
      communityInfo?.avatarUri,
      communityInfo?.bannerUri,
      rawSerialized,
    ],
  );

  const latestRecordStateRef = useRef({ decodedOk, recordRevision });
  latestRecordStateRef.current = { decodedOk, recordRevision };

  const { mutateAsync: editCommunity } = useEditCommunity();

  const onSave = async (
    newPortfolio: PortfolioItem[],
    itemType: "image" | "audio" | "video",
  ) => {
    const expectedRevision = recordRevision;
    if (
      !decodedOk ||
      !latestRecordStateRef.current.decodedOk ||
      latestRecordStateRef.current.recordRevision !== expectedRevision
    ) {
      throw new Error(
        "Refusing to overwrite community description because existing metadata could not be decoded safely.",
      );
    }
    const validatedPortfolio = z
      .array(storedPortfolioItemSchema)
      .parse(newPortfolio);
    const token = await getToken();
    if (!token) throw new Error("invalid clerk token");

    const adminsRes = await zenaoClient.getCommunityAdministrators(
      { communityId },
      { headers: { Authorization: `Bearer ${token}` } },
    );

    if (
      !latestRecordStateRef.current.decodedOk ||
      latestRecordStateRef.current.recordRevision !== expectedRevision
    ) {
      throw new Error(
        "Refusing to overwrite community description because a newer record revision arrived while saving.",
      );
    }

    const description = serializeWithFrontMatter<
      Omit<CommunityDetails, "description">
    >(otherDetails.description, {
      shortDescription: otherDetails.shortDescription,
      portfolio: validatedPortfolio,
      socialMediaLinks: otherDetails.socialMediaLinks,
    });

    await editCommunity({
      ...communityInfo,
      communityId,
      administrators: adminsRes.administrators,
      token,
      description,
    });

    trackEvent("PortfolioUpdated", {
      props: {
        orgType: "community",
        orgId: communityId,
        itemType,
      },
    });
  };

  return (
    <PortfolioTab
      portfolioItems={portfolio}
      isOwner={isAdmin}
      onSave={onSave}
      canSave={decodedOk}
      sourceRevision={decodedOk ? recordRevision : null}
    />
  );
}
