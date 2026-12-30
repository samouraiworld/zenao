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
import { useAuth } from "@clerk/nextjs";
import { useSuspenseQuery } from "@tanstack/react-query";
import { useTranslations } from "next-intl";
import { Form } from "@/components/shadcn/form";
import {
  CommunityDetails,
  communityDetailsSchema,
  communityFormSchema,
  CommunityFormSchemaType,
} from "@/types/schemas";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import { useAnalyticsEvents } from "@/hooks/use-analytics-events";
import { useToast } from "@/hooks/use-toast";
import { communityAdministrators } from "@/lib/queries/community";
import { useEditCommunity } from "@/lib/mutations/community-edit";
import { captureException } from "@/lib/report";
import { useDashboardCommunityContext } from "@/components/providers/dashboard-community-context-provider";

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
      JSON.stringify([
        communityInfo.displayName ?? "",
        communityInfo.avatarUri ?? "",
        communityInfo.bannerUri ?? "",
        adminEmails ?? [],
        rawSerialized,
      ]),
    [
      communityInfo.displayName,
      communityInfo.avatarUri,
      communityInfo.bannerUri,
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
    resolver: zodResolver(communityFormSchema),
    defaultValues,
  });

  const initialRevision = decodedOk ? recordRevision : null;
  const syncedRevisionRef = useRef<string | null>(initialRevision);
  const [syncedRevision, setSyncedRevision] = useState<string | null>(
    initialRevision,
  );

  useEffect(() => {
    if (!decodedOk) {
      syncedRevisionRef.current = null;
      setSyncedRevision(null);
      return;
    }
    if (syncedRevisionRef.current === recordRevision) {
      return;
    }
    if (syncedRevisionRef.current === null || !form.formState.isDirty) {
      form.reset(defaultValues);
      syncedRevisionRef.current = recordRevision;
      setSyncedRevision(recordRevision);
    }
  }, [decodedOk, recordRevision, defaultValues, form]);

  const isSubmittable = useMemo(
    () =>
      decodedOk &&
      syncedRevision === recordRevision &&
      form.formState.isValid &&
      form.formState.isDirty,
    [
      decodedOk,
      syncedRevision,
      recordRevision,
      form.formState.isValid,
      form.formState.isDirty,
    ],
  );

  const [isUpdating, startTransition] = useTransition();
  const { mutateAsync: editCommunity } = useEditCommunity();
  const t = useTranslations("community-edit-form");

  const save = (values: CommunityFormSchemaType) => {
    startTransition(async () => {
      try {
        if (
          !decodedOk ||
          syncedRevision !== recordRevision ||
          syncedRevisionRef.current !== recordRevision
        ) {
          throw new Error(
            "Refusing to overwrite community description because editor state is out of sync with the decoded record.",
          );
        }
        const token = await getToken();
        if (!token) throw new Error("invalid clerk token");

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
          administrators: values.administrators.map((a) => a.email),
        });
        trackEvent("CommunityEdited", {
          props: {
            communityId,
          },
        });
        const savedRevision = JSON.stringify([
          values.displayName,
          values.avatarUri,
          values.bannerUri,
          values.administrators.map((a) => a.email),
          description,
        ]);
        syncedRevisionRef.current = savedRevision;
        setSyncedRevision(savedRevision);
        form.reset(values, { keepDirty: false });
        toast({ title: t("update-success") });
      } catch (err) {
        captureException(err);
        toast({
          variant: "destructive",
          title: t("update-failure"),
        });
      }
    });
  };

  return (
    <DashboarCommunityEditionContext.Provider
      value={{
        isUpdating,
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
