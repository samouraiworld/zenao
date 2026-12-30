"use client";

import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useTransition,
} from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useAuth } from "@clerk/nextjs";
import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { useTranslations } from "next-intl";
import { Form } from "@/components/shadcn/form";
import {
  CommunityDetails,
  communityDetailsSchema,
  communityFormSchema,
  CommunityFormSchemaType,
  SafeCommunityInfo,
} from "@/types/schemas";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import {
  areFormValuesEqual,
  buildCommunityRevision,
  canCommitEditorSave,
  getRevisionSyncAction,
} from "@/lib/editor-revision";
import { useAnalyticsEvents } from "@/hooks/use-analytics-events";
import { useToast } from "@/hooks/use-toast";
import {
  communityAdministrators,
  communityInfo as communityInfoQuery,
} from "@/lib/queries/community";
import { buildQueryHeaders } from "@/lib/queries/build-query-headers";
import { useEditCommunity } from "@/lib/mutations/community-edit";
import { useHeaderBuilder } from "@/hooks/use-header-builder";
import { captureException } from "@/lib/report";
import { zenaoClient } from "@/lib/zenao-client";
import { useDashboardCommunityContext } from "@/components/providers/dashboard-community-context-provider";

// Team-only communities have zero human admin emails; the dashboard Info form
// does not edit administrators and preserves team admins server-side.
const dashboardCommunityFormSchema = communityFormSchema.extend({
  administrators: z.array(
    z.object({
      email: z.string().email("Administrator must be a valid email address"),
    }),
  ),
});

interface DashboardEventEditionContextProps {
  isUpdating: boolean;
  isSubmittable?: boolean;
  formRef?: React.RefObject<HTMLFormElement | null>;
  save: (values: CommunityFormSchemaType) => void;
}

const DashboarCommunityEditionContext =
  createContext<DashboardEventEditionContextProps>({} as never);

interface DashboardCommunityEditionContextProps {
  children: React.ReactNode;
}

export default function DashboardCommunityEditionContextProvider({
  children,
}: DashboardCommunityEditionContextProps) {
  const { getToken } = useAuth();
  const { isTeamContext, activeAccount } = useHeaderBuilder();
  const queryClient = useQueryClient();
  const formRef = useRef<HTMLFormElement>(null);
  const { communityId, communityInfo } = useDashboardCommunityContext();
  const { trackEvent } = useAnalyticsEvents();
  const { toast } = useToast();

  const { data: adminEmails } = useSuspenseQuery(
    communityAdministrators(communityId, getToken),
  );

  const rawSerialized = communityInfo.description || "";
  const { data: communityDetails, ok: decodedOk } = useMemo(
    () =>
      tryDeserializeWithFrontMatter({
        serialized: rawSerialized,
        schema: communityDetailsSchema,
        defaultValue: {
          description: rawSerialized,
          shortDescription: "",
          portfolio: [],
          socialMediaLinks: [],
        },
        contentFieldName: "description",
      }),
    [rawSerialized],
  );

  const recordRevision = useMemo(
    () =>
      buildCommunityRevision({
        displayName: communityInfo.displayName,
        avatarUri: communityInfo.avatarUri,
        bannerUri: communityInfo.bannerUri,
        administrators: adminEmails,
        administratorIds: communityInfo.administrators,
        serializedDescription: rawSerialized,
      }),
    [
      communityInfo.displayName,
      communityInfo.avatarUri,
      communityInfo.bannerUri,
      communityInfo.administrators,
      adminEmails,
      rawSerialized,
    ],
  );

  const defaultValues = useMemo<CommunityFormSchemaType>(
    () => ({
      displayName: communityInfo.displayName ?? "",
      description: communityDetails.description,
      shortDescription: communityDetails.shortDescription,
      avatarUri: communityInfo.avatarUri ?? "",
      bannerUri: communityInfo.bannerUri ?? "",
      administrators: (adminEmails ?? []).map((email) => ({ email })),
      socialMediaLinks: communityDetails.socialMediaLinks,
    }),
    [
      communityInfo.displayName,
      communityInfo.avatarUri,
      communityInfo.bannerUri,
      adminEmails,
      communityDetails,
    ],
  );

  const form = useForm<CommunityFormSchemaType>({
    mode: "all",
    resolver: zodResolver(dashboardCommunityFormSchema),
    defaultValues,
  });

  const { isDirty, isValid } = form.formState;

  const latestRecordStateRef = useRef({ decodedOk, recordRevision });
  latestRecordStateRef.current = { decodedOk, recordRevision };

  const initialRevision = decodedOk ? recordRevision : null;
  const syncedRevisionRef = useRef<string | null>(initialRevision);
  const [syncedRevision, setSyncedRevision] = useState<string | null>(
    initialRevision,
  );
  const expectedPostSaveRevisionRef = useRef<string | null>(null);
  const isSavingRef = useRef(false);
  const [isSaving, setIsSaving] = useState(false);
  const [saveCycle, setSaveCycle] = useState(0);

  useEffect(() => {
    if (isSavingRef.current) {
      return;
    }
    if (
      decodedOk &&
      expectedPostSaveRevisionRef.current !== null &&
      expectedPostSaveRevisionRef.current === recordRevision
    ) {
      expectedPostSaveRevisionRef.current = null;
      syncedRevisionRef.current = recordRevision;
      setSyncedRevision(recordRevision);
      return;
    }

    const action = getRevisionSyncAction({
      decodedOk,
      syncedRevision: syncedRevisionRef.current,
      recordRevision,
      isDirty,
    });
    if (action === "invalidate") {
      syncedRevisionRef.current = null;
      setSyncedRevision(null);
      return;
    }
    if (action === "reset") {
      form.reset(defaultValues);
      syncedRevisionRef.current = recordRevision;
      setSyncedRevision(recordRevision);
    }
  }, [decodedOk, recordRevision, defaultValues, form, isDirty, saveCycle]);

  const isSubmittable = useMemo(
    () =>
      !isSaving &&
      decodedOk &&
      syncedRevision === recordRevision &&
      isValid &&
      isDirty,
    [isSaving, decodedOk, syncedRevision, recordRevision, isValid, isDirty],
  );

  const [isUpdating, startTransition] = useTransition();
  const { mutateAsync: editCommunity } = useEditCommunity();
  const t = useTranslations("community-edit-form");

  const save = (values: CommunityFormSchemaType) => {
    if (isSavingRef.current) {
      return;
    }
    const submittedRawValues = structuredClone(form.getValues());
    isSavingRef.current = true;
    setIsSaving(true);
    startTransition(async () => {
      try {
        const expectedRevision = recordRevision;
        if (
          !canCommitEditorSave({
            decodedOk,
            syncedRevision,
            syncedRevisionRef: syncedRevisionRef.current,
            expectedRevision,
            latestDecodedOk: latestRecordStateRef.current.decodedOk,
            latestRevision: latestRecordStateRef.current.recordRevision,
          })
        ) {
          throw new Error(
            "Refusing to overwrite community description because editor state is out of sync with the decoded record.",
          );
        }
        const token = await getToken();
        if (!token) throw new Error("invalid clerk token");

        // Fetch fresh administrator emails and live community metadata directly
        // so team-run communities succeed and remote server edits are never overwritten.
        const teamHeaderId =
          isTeamContext && activeAccount?.id
            ? activeAccount.id
            : activeAccount
              ? null
              : undefined;
        const [freshAdminsRes, freshCommunityRes] = await Promise.all([
          zenaoClient.getCommunityAdministrators(
            { communityId },
            { headers: buildQueryHeaders(token, teamHeaderId) },
          ),
          zenaoClient.getCommunity({ communityId }),
        ]);
        const freshAdministrators = freshAdminsRes.administrators;

        const cachedCommunity = queryClient.getQueryData<SafeCommunityInfo>(
          communityInfoQuery(communityId).queryKey,
        );
        const liveServerCommunity = freshCommunityRes?.community;
        const liveCommunity =
          liveServerCommunity ?? cachedCommunity ?? communityInfo;
        const hasLiveCommunity =
          liveServerCommunity !== undefined || cachedCommunity !== undefined;
        const liveDecodedOk = hasLiveCommunity
          ? tryDeserializeWithFrontMatter({
              serialized: liveCommunity.description || "",
              schema: communityDetailsSchema,
              contentFieldName: "description",
            }).ok
          : latestRecordStateRef.current.decodedOk;
        const liveRevision = hasLiveCommunity
          ? buildCommunityRevision({
              displayName: liveCommunity.displayName,
              avatarUri: liveCommunity.avatarUri,
              bannerUri: liveCommunity.bannerUri,
              administrators: adminEmails,
              administratorIds: liveCommunity.administrators,
              serializedDescription: liveCommunity.description || "",
            })
          : latestRecordStateRef.current.recordRevision;

        if (
          !canCommitEditorSave({
            decodedOk,
            syncedRevision,
            syncedRevisionRef: syncedRevisionRef.current,
            expectedRevision,
            latestDecodedOk:
              latestRecordStateRef.current.decodedOk && liveDecodedOk,
            latestRevision:
              latestRecordStateRef.current.recordRevision === expectedRevision
                ? liveRevision
                : latestRecordStateRef.current.recordRevision,
          })
        ) {
          throw new Error(
            "Refusing to overwrite community description because a newer record revision arrived while saving.",
          );
        }

        const description = serializeWithFrontMatter<
          Omit<CommunityDetails, "description">
        >(values.description, {
          shortDescription: values.shortDescription,
          portfolio: communityDetails.portfolio,
          socialMediaLinks: values.socialMediaLinks,
        });

        await editCommunity({
          token,
          communityId,
          displayName: values.displayName,
          description: description,
          avatarUri: values.avatarUri,
          bannerUri: values.bannerUri,
          administrators: freshAdministrators,
        });
        trackEvent("CommunityEdited", {
          props: {
            communityId,
          },
        });
        const canonicalAdmins =
          queryClient.getQueryData<string[]>([
            "communityAdmins",
            communityId,
          ]) ?? freshAdministrators;
        const savedValues: CommunityFormSchemaType = {
          ...values,
          administrators: canonicalAdmins.map((email) => ({ email })),
        };
        const ownSavedRevision = buildCommunityRevision({
          displayName: savedValues.displayName,
          avatarUri: savedValues.avatarUri,
          bannerUri: savedValues.bannerUri,
          administrators: canonicalAdmins,
          administratorIds: communityInfo.administrators,
          serializedDescription: description,
        });
        const currentRawValues = form.getValues();
        const hasInFlightEdits = !areFormValuesEqual(
          currentRawValues,
          submittedRawValues,
        );
        if (hasInFlightEdits) {
          if (
            latestRecordStateRef.current.decodedOk &&
            latestRecordStateRef.current.recordRevision === ownSavedRevision
          ) {
            syncedRevisionRef.current = ownSavedRevision;
            setSyncedRevision(ownSavedRevision);
          } else {
            expectedPostSaveRevisionRef.current = ownSavedRevision;
          }
          const draftSnapshot = structuredClone(currentRawValues);
          form.reset(savedValues, { keepValues: true, keepIsValid: true });
          for (const key of Object.keys(
            draftSnapshot,
          ) as (keyof CommunityFormSchemaType)[]) {
            const changed = !areFormValuesEqual(
              draftSnapshot[key],
              submittedRawValues[key],
            );
            form.setValue(
              key,
              (changed ? draftSnapshot[key] : savedValues[key]) as never,
              {
                shouldDirty: true,
                shouldValidate: true,
              },
            );
          }
        } else {
          expectedPostSaveRevisionRef.current = null;
          form.reset(savedValues, { keepDirty: false });
        }
        toast({ title: t("update-success") });
      } catch (err) {
        captureException(err);
        toast({
          variant: "destructive",
          title: t("update-failure"),
        });
      } finally {
        isSavingRef.current = false;
        setIsSaving(false);
        setSaveCycle((c) => c + 1);
      }
    });
  };

  return (
    <DashboarCommunityEditionContext.Provider
      value={{
        isUpdating: isUpdating || isSaving,
        save,
        formRef,
        isSubmittable,
      }}
    >
      <Form {...form}>{children}</Form>
    </DashboarCommunityEditionContext.Provider>
  );
}

export function useDashboardCommunityEditionContext() {
  const context = useContext(DashboarCommunityEditionContext);
  if (!context) {
    throw new Error(
      "useDashboardCommunityEditionContext must be used within a DashboardCommunityEditionContextProvider",
    );
  }
  return context;
}
