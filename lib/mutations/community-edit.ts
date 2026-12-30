import { useMutation } from "@tanstack/react-query";
import { getQueryClient } from "../get-query-client";
import {
  communityInfo,
  communityUserRoles,
  communityUsersWithRoles,
} from "../queries/community";
import { zenaoClient } from "@/lib/zenao-client";
import { useHeaderBuilder } from "@/hooks/use-header-builder";

interface EditCommunityRequest {
  token: string;
  communityId: string;
  displayName: string;
  description: string;
  avatarUri: string;
  bannerUri: string;
  administrators: string[];
}

export const useEditCommunity = () => {
  const queryClient = getQueryClient();
  const { buildHeaders } = useHeaderBuilder();

  const { mutateAsync, isPending, isSuccess, isError } = useMutation({
    mutationFn: async ({
      token,
      communityId,
      displayName,
      description,
      avatarUri,
      bannerUri,
      administrators,
    }: EditCommunityRequest) => {
      if (!token) throw new Error("Missing auth token");

      await zenaoClient.editCommunity(
        {
          communityId,
          displayName,
          description,
          avatarUri,
          bannerUri,
          administrators,
        },
        {
          headers: buildHeaders(token),
        },
      );
    },
    onSuccess: async (_, { communityId, administrators }) => {
      const userId = administrators[0];
      await Promise.all([
        queryClient.invalidateQueries(communityInfo(communityId)),
        queryClient.invalidateQueries({
          queryKey: ["communityAdmins", communityId],
        }),
        queryClient.invalidateQueries(communityUserRoles(communityId, userId)),
        queryClient.invalidateQueries(
          communityUsersWithRoles(communityId, ["administrator", "member"]),
        ),
      ]);
    },
  });

  return {
    mutateAsync,
    isPending,
    isSuccess,
    isError,
  };
};
