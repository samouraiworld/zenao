import type { Metadata } from "next";
import { dehydrate, HydrationBoundary } from "@tanstack/react-query";
import { getTranslations } from "next-intl/server";
import { redirect } from "next/navigation";
import { ScreenContainer } from "@/components/layout/screen-container";
import { getQueryClient } from "@/lib/get-query-client";
import {
  communitiesList,
  DEFAULT_COMMUNITIES_LIMIT,
} from "@/lib/queries/community";
import Heading from "@/components/widgets/texts/heading";
import { isPublicDiscoveryEnabled } from "@/lib/features";

export const revalidate = 600;

export const metadata: Metadata = isPublicDiscoveryEnabled
  ? {}
  : {
      robots: {
        index: false,
        follow: false,
      },
    };

type CommunitiesLayoutProps = {
  children: React.ReactNode;
};

async function CommunitiesLayout({ children }: CommunitiesLayoutProps) {
  if (!isPublicDiscoveryEnabled) {
    redirect("/");
  }

  const queryClient = getQueryClient();

  try {
    await queryClient.prefetchInfiniteQuery(
      communitiesList(DEFAULT_COMMUNITIES_LIMIT),
    );
  } catch {
    // Backend unreachable during SSR — client-side query will retry
  }

  const t = await getTranslations("community");

  let dehydratedState;
  try {
    dehydratedState = dehydrate(queryClient);
  } catch (err) {
    console.error("Failed to dehydrate query client on /communities:", err);
    dehydratedState = { queries: [], mutations: [] };
  }

  return (
    <HydrationBoundary state={dehydratedState}>
      <ScreenContainer>
        <div className="flex flex-col gap-12 mb-3">
          <div className="flex flex-col gap-2 md:gap-0 md:flex-row md:justify-between md:items-center">
            <div className="flex flex-col md:flex-row gap-2 md:items-center">
              <Heading level={1} size="4xl" className="truncate">
                {t("communities")}
              </Heading>
            </div>
          </div>
          {children}
        </div>
      </ScreenContainer>
    </HydrationBoundary>
  );
}

export default CommunitiesLayout;
