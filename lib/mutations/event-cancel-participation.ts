import { useMutation } from "@tanstack/react-query";
import { getQueryClient } from "../get-query-client";
import { eventOptions } from "../queries/event";
import { eventUserRoles, eventUsersWithRole } from "../queries/event-users";
import { GetToken } from "../utils";
import { zenaoClient } from "@/lib/zenao-client";
import { useHeaderBuilder } from "@/hooks/use-header-builder";

type EventCancelParticipationRequest = {
  eventId: string;
  getToken: GetToken;
  userId: string | null;
};

export const useEventCancelParticipation = () => {
  const queryClient = getQueryClient();
  const { buildHeaders } = useHeaderBuilder();

  const { mutateAsync, isPending, isSuccess, isError } = useMutation({
    mutationFn: async ({
      eventId,
      getToken,
    }: EventCancelParticipationRequest) => {
      const token = await getToken();

      if (!token) {
        throw new Error("not authenticated");
      }

      await zenaoClient.cancelParticipation(
        {
          eventId,
        },
        {
          headers: buildHeaders(token),
        },
      );
    },
    onSuccess: (_, variables, _ctx) => {
      const eventInfoOpts = eventOptions(variables.eventId);
      const eventUserRolesOpts = eventUserRoles(
        variables.eventId,
        variables.userId,
      );
      const eventUsersWithRoleOpts = eventUsersWithRole(
        variables.eventId,
        "participant",
      );

      queryClient.invalidateQueries(eventInfoOpts);
      queryClient.invalidateQueries({
        queryKey: ["tickets", variables.eventId],
      });
      queryClient.invalidateQueries(eventUserRolesOpts);
      queryClient.invalidateQueries(eventUsersWithRoleOpts);
      // Refresh the "my tickets" list so the cancelled event disappears from it
      queryClient.invalidateQueries({ queryKey: ["eventsByParticipant"] });
    },
  });

  return {
    cancelParticipation: mutateAsync,
    isPending,
    isSuccess,
    isError,
  };
};
