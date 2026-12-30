"use client";

import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { memo, useMemo, useRef } from "react";
import { useAuth } from "@clerk/nextjs";
import { z } from "zod";
import {
  communityInfo as communityInfoQuery,
  communityUserRoles,
} from "@/lib/queries/community";
import { buildQueryHeaders } from "@/lib/queries/build-query-headers";
import { useHeaderBuilder } from "@/hooks/use-header-builder";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import { buildCommunityRevision } from "@/lib/editor-revision";
import {
  CommunityDetails,
  communityDetailsSchema,
  PortfolioItem,
  SafeCommunityInfo,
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
  const { isTeamContext, activeAccount } = useHeaderBuilder();
  const queryClient = useQueryClient();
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
        administratorIds: communityInfo?.administrators,
        serializedDescription: rawSerialized,
      }),
    [
      communityInfo?.displayName,
      communityInfo?.avatarUri,
      communityInfo?.bannerUri,
      communityInfo?.administrators,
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

    // Fetch fresh administrator emails directly with team actor headers
    // so team-run communities succeed and stale cached emails cannot overwrite newer admins.
    const teamHeaderId =
      isTeamContext && activeAccount?.id ? activeAccount.id : undefined;
    const adminsRes = await zenaoClient.getCommunityAdministrators(
      { communityId },
      { headers: buildQueryHeaders(token, teamHeaderId) },
    );
    const freshAdministrators = adminsRes.administrators;

    const cachedCommunity = queryClient.getQueryData<SafeCommunityInfo>(
      communityInfoQuery(communityId).queryKey,
    );
    const liveDecodedOk = cachedCommunity
      ? tryDeserializeWithFrontMatter({
          serialized: cachedCommunity.description ?? "",
          schema: communityDetailsSchema,
          contentFieldName: "description",
        }).ok
      : latestRecordStateRef.current.decodedOk;
    const liveRevision = cachedCommunity
      ? buildCommunityRevision({
          displayName: cachedCommunity.displayName,
          avatarUri: cachedCommunity.avatarUri,
          bannerUri: cachedCommunity.bannerUri,
          administratorIds: cachedCommunity.administrators,
          serializedDescription: cachedCommunity.description ?? "",
        })
      : latestRecordStateRef.current.recordRevision;

    if (
      !latestRecordStateRef.current.decodedOk ||
      !liveDecodedOk ||
      latestRecordStateRef.current.recordRevision !== expectedRevision ||
      liveRevision !== expectedRevision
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
      administrators: freshAdministrators,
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
