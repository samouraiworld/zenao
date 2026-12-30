"use client";

import { createContext, useContext } from "react";
import { useQuery } from "@tanstack/react-query";
import { communityInfo as communityInfoQuery } from "@/lib/queries/community";
import { CommunityUserRole, SafeCommunityInfo } from "@/types/schemas";

interface DashboardCommunityContextProps {
  communityId: string;
  communityInfo: SafeCommunityInfo;
  roles: CommunityUserRole[];
}

const DashboardCommunityContext = createContext<DashboardCommunityContextProps>(
  {} as never,
);

interface DashboardCommunityContextProviderProps {
  communityData: SafeCommunityInfo;
  roles: CommunityUserRole[];
  children: React.ReactNode;
}

export default function DashboardCommunityContextProvider({
  communityData,
  roles,
  children,
}: DashboardCommunityContextProviderProps) {
  const communityOptions = communityInfoQuery(communityData.id);
  const { data: liveCommunityInfo } = useQuery<
    SafeCommunityInfo,
    Error,
    SafeCommunityInfo,
    string[]
  >({
    queryKey: communityOptions.queryKey,
    queryFn: communityOptions.queryFn,
    initialData: communityData,
  });

  return (
    <DashboardCommunityContext.Provider
      value={{
        communityId: communityData.id,
        communityInfo: liveCommunityInfo ?? communityData,
        roles,
      }}
    >
      {children}
    </DashboardCommunityContext.Provider>
  );
}

export function useDashboardCommunityContext() {
  const context = useContext(DashboardCommunityContext);

  if (!context) {
    throw new Error(
      "useDashboardCommunityContext must be used within a DashboardCommunityContextProvider",
    );
  }
  return context;
}
