"use client";

import { useInfiniteQuery } from "@tanstack/react-query";
import { Suspense, useMemo } from "react";
import Link from "next/link";
import { useTranslations } from "next-intl";
import CommunitiesLoadingPage from "./loading";
import {
  communitiesList,
  DEFAULT_COMMUNITIES_LIMIT,
} from "@/lib/queries/community";
import CommunityCard from "@/components/community/community-card";
import CommunityCardSkeleton from "@/components/community/community-card-skeleton";
import { Button } from "@/components/shadcn/button";
import { LoaderMoreButton } from "@/components/widgets/buttons/load-more-button";
import Text from "@/components/widgets/texts/text";

function CommunitiesListPage() {
  const t = useTranslations();
  const tError = useTranslations("error");
  const {
    data: communitiesPages,
    isPending,
    isError,
    refetch,
    fetchNextPage,
    hasNextPage,
    isFetching,
    isFetchingNextPage,
  } = useInfiniteQuery(communitiesList(DEFAULT_COMMUNITIES_LIMIT));
  const communities = useMemo(
    () => communitiesPages?.pages.flat() ?? [],
    [communitiesPages],
  );

  if (isPending) {
    return <CommunitiesLoadingPage />;
  }

  if (isError && !communitiesPages) {
    return (
      <div className="flex flex-col items-start gap-3 py-6">
        <Text>{tError("unexpected-error-occurred")}</Text>
        <Button variant="outline" onClick={() => refetch()}>
          {tError("retry-button")}
        </Button>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-2">
      {communities.map((community) => {
        return (
          <Link key={community.id} href={`/community/${community.id}`}>
            <Suspense fallback={<CommunityCardSkeleton />}>
              <CommunityCard id={community.id} community={community} />
            </Suspense>
          </Link>
        );
      })}
      <div className="py-4">
        <LoaderMoreButton
          fetchNextPage={fetchNextPage}
          hasNextPage={hasNextPage}
          isFetching={isFetching}
          isFetchingNextPage={isFetchingNextPage}
          page={communities}
          noMoreLabel={t("no-more-communities")}
        />
      </div>
    </div>
  );
}

export default CommunitiesListPage;
