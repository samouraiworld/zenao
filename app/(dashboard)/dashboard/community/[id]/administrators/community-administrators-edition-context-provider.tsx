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
import { useHeaderBuilder } from "@/hooks/use-header-builder";
import { useEditCommunity } from "@/lib/mutations/community-edit";
import {
  communityAdministrators,
  communityInfo as communityInfoQuery,
} from "@/lib/queries/community";
import { buildQueryHeaders } from "@/lib/queries/build-query-headers";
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

function normalizeEmailKey(email: string): string {
  return email.trim().toLowerCase();
}

export function CommunityAdministratorsEditionContextProvider({
  children,
}: CommunityAdministratorsEditionContextProviderProps) {
  const t = useTranslations("dashboard.communityDetails.administrators");
  const { communityId, communityInfo } = useDashboardCommunityContext();
  const { toast } = useToast();
  const { trackEvent } = useAnalyticsEvents();
  const { getToken } = useAuth();
  const { isTeamContext, activeAccount } = useHeaderBuilder();
  const queryClient = useQueryClient();
  const { mutateAsync: editCommunity } = useEditCommunity();

  const { data: administrators } = useSuspenseQuery(
    communityAdministrators(communityId, getToken),
  );

  const intentSeqRef = useRef(0);
  const lastConfirmedAdminsRef = useRef<string[]>(administrators);
  const pendingDeletesRef = useRef<Map<string, number>>(new Map());
  const pendingAddsRef = useRef<Map<string, { email: string; seq: number }>>(
    new Map(),
  );
  const mutationChainRef = useRef<Promise<void>>(Promise.resolve());

  const applyPendingChanges = useCallback((base: readonly string[]) => {
    const filtered = base.filter(
      (email) => !pendingDeletesRef.current.has(normalizeEmailKey(email)),
    );
    const existingKeys = new Set(filtered.map(normalizeEmailKey));
    for (const [key, entry] of pendingAddsRef.current.entries()) {
      if (!existingKeys.has(key)) {
        filtered.push(entry.email);
        existingKeys.add(key);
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

  const fetchLiveCommunity = useCallback(async () => {
    const res = await zenaoClient.getCommunity({ communityId });
    if (res?.community) {
      return res.community;
    }
    return (
      queryClient.getQueryData<SafeCommunityInfo>(
        communityInfoQuery(communityId).queryKey,
      ) ?? communityInfo
    );
  }, [communityId, communityInfo, queryClient]);

  const flushPendingDeletes = useCallback(() => {
    // Capture immutable intent snapshot at enqueue time so an earlier queued
    // flush cannot consume a newer delete scheduled after an intervening add.
    const snapshot = Array.from(pendingDeletesRef.current.entries());
    if (snapshot.length === 0) {
      return Promise.resolve();
    }
    return enqueueMutation(async () => {
      const activeSnapshot = snapshot.filter(
        ([key, seq]) => pendingDeletesRef.current.get(key) === seq,
      );
      if (activeSnapshot.length === 0) {
        return;
      }
      const deleteKeys = new Set(activeSnapshot.map(([key]) => key));
      try {
        const token = await getToken();
        if (!token) {
          throw new Error("Authentication token is missing");
        }

        const teamHeaderId =
          isTeamContext && activeAccount?.id
            ? activeAccount.id
            : activeAccount
              ? null
              : undefined;
        const [adminsRes, liveCommunity] = await Promise.all([
          zenaoClient.getCommunityAdministrators(
            { communityId },
            { headers: buildQueryHeaders(token, teamHeaderId) },
          ),
          fetchLiveCommunity(),
        ]);

        const nextAdministrators = adminsRes.administrators.filter(
          (email) => !deleteKeys.has(normalizeEmailKey(email)),
        );

        await editCommunity({
          token,
          communityId,
          displayName: liveCommunity.displayName,
          description: liveCommunity.description,
          avatarUri: liveCommunity.avatarUri,
          bannerUri: liveCommunity.bannerUri,
          administrators: nextAdministrators,
        });

        for (const [key, seq] of activeSnapshot) {
          if (pendingDeletesRef.current.get(key) === seq) {
            pendingDeletesRef.current.delete(key);
          }
        }
        const adminsQueryState = queryClient.getQueryState<string[]>([
          "communityAdmins",
          communityId,
        ]);
        const canonicalAdmins =
          adminsQueryState?.status === "success" && adminsQueryState.data
            ? adminsQueryState.data
            : nextAdministrators;
        lastConfirmedAdminsRef.current = canonicalAdmins;
        setAdministrators(applyPendingChanges(canonicalAdmins));
        trackEvent("CommunityEdited", {
          props: {
            communityId,
          },
        });
        toast({
          title: t("toast-administrator-management-success"),
        });
      } catch (err) {
        for (const [key, seq] of activeSnapshot) {
          if (pendingDeletesRef.current.get(key) === seq) {
            pendingDeletesRef.current.delete(key);
          }
        }
        const adminsQueryState = queryClient.getQueryState<string[]>([
          "communityAdmins",
          communityId,
        ]);
        const fallback =
          adminsQueryState?.status === "success" && adminsQueryState.data
            ? adminsQueryState.data
            : lastConfirmedAdminsRef.current;
        setAdministrators(applyPendingChanges(fallback));
        captureException(err);
        toast({
          variant: "destructive",
          title: t("toast-administrator-management-error"),
        });
      }
    });
  }, [
    activeAccount,
    applyPendingChanges,
    communityId,
    editCommunity,
    enqueueMutation,
    fetchLiveCommunity,
    getToken,
    isTeamContext,
    queryClient,
    t,
    toast,
    trackEvent,
  ]);

  const deleteDebounced = useDebouncedCallback(() => {
    void flushPendingDeletes();
  }, 600);

  useEffect(() => {
    lastConfirmedAdminsRef.current = administrators;
    setAdministrators(applyPendingChanges(administrators));
  }, [administrators, applyPendingChanges]);

  useEffect(() => {
    const pendingDeletes = pendingDeletesRef.current;
    return () => {
      if (pendingDeletes.size > 0) {
        void deleteDebounced.flush();
      }
    };
  }, [deleteDebounced]);

  const onDelete = (email: string) => {
    const key = normalizeEmailKey(email);
    const seq = ++intentSeqRef.current;
    pendingAddsRef.current.delete(key);
    pendingDeletesRef.current.set(key, seq);
    setAdministrators((prev) =>
      prev.filter((admin) => normalizeEmailKey(admin) !== key),
    );
    deleteDebounced();
  };

  const onAdd = async (email: string) => {
    const key = normalizeEmailKey(email);
    const seq = ++intentSeqRef.current;
    pendingDeletesRef.current.delete(key);
    pendingAddsRef.current.set(key, { email, seq });
    startTransition(async () => {
      setOptimisticAdministrators(
        localAdministrators.some((admin) => normalizeEmailKey(admin) === key)
          ? localAdministrators
          : [...localAdministrators, email],
      );
      await enqueueMutation(async () => {
        if (pendingAddsRef.current.get(key)?.seq !== seq) {
          return;
        }
        try {
          const token = await getToken();
          if (!token) {
            throw new Error("Authentication token is missing");
          }

          const teamHeaderId =
            isTeamContext && activeAccount?.id
              ? activeAccount.id
              : activeAccount
                ? null
                : undefined;
          const [adminsRes, liveCommunity] = await Promise.all([
            zenaoClient.getCommunityAdministrators(
              { communityId },
              { headers: buildQueryHeaders(token, teamHeaderId) },
            ),
            fetchLiveCommunity(),
          ]);

          const nextAdministrators = adminsRes.administrators.some(
            (admin) => normalizeEmailKey(admin) === key,
          )
            ? adminsRes.administrators
            : [...adminsRes.administrators, email];

          await editCommunity({
            token,
            communityId,
            displayName: liveCommunity.displayName,
            description: liveCommunity.description,
            avatarUri: liveCommunity.avatarUri,
            bannerUri: liveCommunity.bannerUri,
            administrators: nextAdministrators,
          });

          if (pendingAddsRef.current.get(key)?.seq === seq) {
            pendingAddsRef.current.delete(key);
          }
          const adminsQueryState = queryClient.getQueryState<string[]>([
            "communityAdmins",
            communityId,
          ]);
          const canonicalAdmins =
            adminsQueryState?.status === "success" && adminsQueryState.data
              ? adminsQueryState.data
              : nextAdministrators;
          lastConfirmedAdminsRef.current = canonicalAdmins;
          setAdministrators(applyPendingChanges(canonicalAdmins));
          trackEvent("CommunityEdited", {
            props: {
              communityId,
            },
          });
          toast({
            title: t("toast-administrator-management-success"),
          });
        } catch (err) {
          if (pendingAddsRef.current.get(key)?.seq === seq) {
            pendingAddsRef.current.delete(key);
          }
          const adminsQueryState = queryClient.getQueryState<string[]>([
            "communityAdmins",
            communityId,
          ]);
          const fallback =
            adminsQueryState?.status === "success" && adminsQueryState.data
              ? adminsQueryState.data
              : lastConfirmedAdminsRef.current;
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
