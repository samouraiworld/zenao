"use client";

import { useInfiniteQuery } from "@tanstack/react-query";
import { Suspense, useMemo } from "react";
import Link from "next/link";
import CommunitiesLoadingPage from "./loading";
import {
  communitiesList,
  DEFAULT_COMMUNITIES_LIMIT,
} from "@/lib/queries/community";
import CommunityCard from "@/components/community/community-card";
import CommunityCardSkeleton from "@/components/community/community-card-skeleton";

function CommunitiesListPage() {
  const { data: communitiesPages, isPending } = useInfiniteQuery(
    communitiesList(DEFAULT_COMMUNITIES_LIMIT),
  );
  const communities = useMemo(
    () => communitiesPages?.pages.flat() ?? [],
    [communitiesPages],
  );

  if (isPending) {
    return <CommunitiesLoadingPage />;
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
    </div>
  );
}

export default CommunitiesListPage;
