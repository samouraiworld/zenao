"use client";

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useOptimistic,
  useRef,
  useState,
  useTransition,
} from "react";
import { useAuth } from "@clerk/nextjs";
import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { useTranslations } from "next-intl";
import { useDebouncedCallback } from "use-debounce";
import { useToast } from "@/hooks/use-toast";
import { useAnalyticsEvents } from "@/hooks/use-analytics-events";
import { useEditCommunity } from "@/lib/mutations/community-edit";
import {
  communityAdministrators,
  communityInfo as communityInfoQuery,
} from "@/lib/queries/community";
import { SafeCommunityInfo } from "@/types/schemas";
import { captureException } from "@/lib/report";
import { useDashboardCommunityContext } from "@/components/providers/dashboard-community-context-provider";
import { zenaoClient } from "@/lib/zenao-client";

interface CommunityAdministratorsEditionContextProviderProps {
  children: React.ReactNode;
}

interface CommunityAdministratorsEditionContextType {
  onAdd: (email: string) => void;
  onDelete: (email: string) => void;
  administrators: string[];
  isActionPending: boolean;
}

const CommunityAdministratorsEditionContext =
  createContext<CommunityAdministratorsEditionContextType>({} as never);

export function CommunityAdministratorsEditionContextProvider({
  children,
}: CommunityAdministratorsEditionContextProviderProps) {
  const t = useTranslations("dashboard.communityDetails.administrators");
  const { communityId, communityInfo } = useDashboardCommunityContext();
  const { toast } = useToast();
  const { trackEvent } = useAnalyticsEvents();
  const { getToken } = useAuth();
  const queryClient = useQueryClient();
  const { mutateAsync: editCommunity } = useEditCommunity();

  const { data: administrators } = useSuspenseQuery(
    communityAdministrators(communityId, getToken),
  );

  const pendingDeletesRef = useRef<Set<string>>(new Set());
  const pendingAddsRef = useRef<Set<string>>(new Set());
  const mutationChainRef = useRef<Promise<void>>(Promise.resolve());

  const applyPendingChanges = useCallback((base: readonly string[]) => {
    const filtered = base.filter(
      (email) => !pendingDeletesRef.current.has(email),
    );
    for (const added of pendingAddsRef.current) {
      if (!filtered.includes(added)) {
        filtered.push(added);
      }
    }
    return filtered;
  }, []);

  const [localAdministrators, setAdministrators] =
    useState<string[]>(administrators);
  const [isActionPending, startTransition] = useTransition();

  const [optimisticAdministrators, setOptimisticAdministrators] = useOptimistic(
    localAdministrators,
    (_, newAdministrators: string[]) => newAdministrators,
  );

  const enqueueMutation = useCallback((task: () => Promise<void>) => {
    const run = mutationChainRef.current.then(task, task);
    mutationChainRef.current = run.then(
      () => undefined,
      () => undefined,
    );
    return run;
  }, []);

  const flushPendingDeletes = useCallback(() => {
    return enqueueMutation(async () => {
      const toDelete = new Set(pendingDeletesRef.current);
      if (toDelete.size === 0) {
        return;
      }
      try {
        const token = await getToken();
        if (!token) {
          throw new Error("Authentication token is missing");
        }

        // Fetch fresh administrator emails directly, then subtract pending revocations
        // so concurrent additions by other admins are preserved and queued revocations
        // are never cancelled by prior refetches.
        const adminsRes = await zenaoClient.getCommunityAdministrators(
          { communityId },
          { headers: { Authorization: `Bearer ${token}` } },
        );
        const nextAdministrators = adminsRes.administrators.filter(
          (email) => !toDelete.has(email),
        );

        const liveCommunity =
          queryClient.getQueryData<SafeCommunityInfo>(
            communityInfoQuery(communityId).queryKey,
          ) ?? communityInfo;

        await editCommunity({
          token,
          communityId,
          displayName: liveCommunity.displayName,
          description: liveCommunity.description,
          avatarUri: liveCommunity.avatarUri,
          bannerUri: liveCommunity.bannerUri,
          administrators: nextAdministrators,
        });

        for (const email of toDelete) {
          pendingDeletesRef.current.delete(email);
        }
        queryClient.setQueryData(
          ["communityAdmins", communityId],
          nextAdministrators,
        );
        setAdministrators(applyPendingChanges(nextAdministrators));
        trackEvent("CommunityEdited", {
          props: {
            communityId,
          },
        });
        toast({
          title: t("toast-administrator-management-success"),
        });
      } catch (err) {
        for (const email of toDelete) {
          pendingDeletesRef.current.delete(email);
        }
        const fallback =
          queryClient.getQueryData<string[]>([
            "communityAdmins",
            communityId,
          ]) ?? administrators;
        setAdministrators(applyPendingChanges(fallback));
        captureException(err);
        toast({
          variant: "destructive",
          title: t("toast-administrator-management-error"),
        });
      }
    });
  }, [
    administrators,
    applyPendingChanges,
    communityId,
    communityInfo,
    editCommunity,
    enqueueMutation,
    getToken,
    queryClient,
    t,
    toast,
    trackEvent,
  ]);

  const deleteDebounced = useDebouncedCallback(() => {
    void flushPendingDeletes();
  }, 600);

  useEffect(() => {
    setAdministrators(applyPendingChanges(administrators));
  }, [administrators, applyPendingChanges]);

  const onDelete = (email: string) => {
    pendingAddsRef.current.delete(email);
    pendingDeletesRef.current.add(email);
    setAdministrators((prev) => prev.filter((admin) => admin !== email));
    deleteDebounced();
  };

  const onAdd = async (email: string) => {
    pendingDeletesRef.current.delete(email);
    pendingAddsRef.current.add(email);
    startTransition(async () => {
      setOptimisticAdministrators(
        localAdministrators.includes(email)
          ? localAdministrators
          : [...localAdministrators, email],
      );
      await enqueueMutation(async () => {
        try {
          const token = await getToken();
          if (!token) {
            throw new Error("Authentication token is missing");
          }

          const adminsRes = await zenaoClient.getCommunityAdministrators(
            { communityId },
            { headers: { Authorization: `Bearer ${token}` } },
          );
          const nextAdministrators = adminsRes.administrators.includes(email)
            ? adminsRes.administrators
            : [...adminsRes.administrators, email];

          const liveCommunity =
            queryClient.getQueryData<SafeCommunityInfo>(
              communityInfoQuery(communityId).queryKey,
            ) ?? communityInfo;

          await editCommunity({
            token,
            communityId,
            displayName: liveCommunity.displayName,
            description: liveCommunity.description,
            avatarUri: liveCommunity.avatarUri,
            bannerUri: liveCommunity.bannerUri,
            administrators: nextAdministrators,
          });

          pendingAddsRef.current.delete(email);
          queryClient.setQueryData(
            ["communityAdmins", communityId],
            nextAdministrators,
          );
          setAdministrators(applyPendingChanges(nextAdministrators));
          trackEvent("CommunityEdited", {
            props: {
              communityId,
            },
          });
          toast({
            title: t("toast-administrator-management-success"),
          });
        } catch (err) {
          pendingAddsRef.current.delete(email);
          const fallback =
            queryClient.getQueryData<string[]>([
              "communityAdmins",
              communityId,
            ]) ?? administrators;
          setAdministrators(applyPendingChanges(fallback));
          captureException(err);
          toast({
            variant: "destructive",
            title: t("toast-administrator-management-error"),
          });
        }
      });
    });
  };

  return (
    <CommunityAdministratorsEditionContext.Provider
      value={{
        onAdd,
        onDelete,
        administrators: optimisticAdministrators,
        isActionPending,
      }}
    >
      {children}
    </CommunityAdministratorsEditionContext.Provider>
  );
}

export function useCommunityAdministratorsEditionContext() {
  const context = useContext(CommunityAdministratorsEditionContext);

  if (!context) {
    throw new Error(
      "useCommunityAdministratorsEditionContext must be used within a CommunityAdministratorsEditionContextProvider",
    );
  }
  return context;
}
