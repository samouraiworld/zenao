"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { useAuth } from "@clerk/nextjs";
import { useQueryClient, useSuspenseQuery } from "@tanstack/react-query";
import { useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { IMAGE_FILE_SIZE_LIMIT } from "../../../components/features/event/constants";
import { useToast } from "@/hooks/use-toast";
import { Form } from "@/components/shadcn/form";
import { userInfoOptions } from "@/lib/queries/user";
import { profileOptions } from "@/lib/queries/profile";
import Text from "@/components/widgets/texts/text";
import { useEditUserProfile } from "@/lib/mutations/profile";
import { captureException } from "@/lib/report";
import { zenaoClient } from "@/lib/zenao-client";
import { ButtonWithChildren } from "@/components/widgets/buttons/button-with-children";
import { FormFieldImage } from "@/components/widgets/form/form-field-image";
import { FormFieldInputString } from "@/components/widgets/form/form-field-input-string";
import { FormFieldTextArea } from "@/components/widgets/form/form-field-textarea";
import {
  ProfileDetails,
  UserFormSchemaType,
  profileDetailsSchema,
  userFormSchema,
} from "@/types/schemas";
import SocialMediaLinks from "@/components/features/user/settings/social-media-links";
import SkillsList from "@/components/features/user/settings/skills-list";
import {
  serializeWithFrontMatter,
  tryDeserializeWithFrontMatter,
} from "@/lib/serialization";
import {
  areFormValuesEqual,
  buildProfileRevision,
  canCommitEditorSave,
  getRevisionSyncAction,
  runSingleFlight,
} from "@/lib/editor-revision";
import { Card } from "@/components/widgets/cards/card";
import { Tabs, TabsContent } from "@/components/shadcn/tabs";
import { MarkdownPreview } from "@/components/widgets/markdown-preview";
import { cn } from "@/lib/tailwind";
import Heading from "@/components/widgets/texts/heading";
import UserExperiences from "@/components/features/user/settings/user-experiences";
import { getMarkdownEditorTabs } from "@/lib/markdown-editor";
import TabsIconsList from "@/components/widgets/tabs/tabs-icons-list";
import { useAnalyticsEvents } from "@/hooks/use-analytics-events";

export const EditUserForm: React.FC<{ userId: string }> = ({ userId }) => {
  const router = useRouter();
  const queryClient = useQueryClient();

  const { getToken } = useAuth();
  const { trackEvent } = useAnalyticsEvents();

  const { data: userInfo } = useSuspenseQuery(
    userInfoOptions(getToken, userId),
  );
  const userProfileId = userInfo?.userId || "";
  const { data: user } = useSuspenseQuery(profileOptions(userProfileId));
  const rawSerialized = user?.bio ?? "";
  const { data: profileDetails, ok: decodedOk } = useMemo(
    () =>
      tryDeserializeWithFrontMatter({
        serialized: rawSerialized,
        schema: profileDetailsSchema,
        defaultValue: {
          bio: "",
          socialMediaLinks: [],
          location: "",
          shortBio: "",
          bannerUri: "",
          experiences: [],
          skills: [],
          portfolio: [],
        },
        contentFieldName: "bio",
      }),
    [rawSerialized],
  );

  const recordRevision = useMemo(
    () =>
      buildProfileRevision({
        displayName: user?.displayName,
        avatarUri: user?.avatarUri,
        serializedBio: rawSerialized,
      }),
    [user?.displayName, user?.avatarUri, rawSerialized],
  );

  const defaultValues = useMemo<UserFormSchemaType>(
    () => ({
      avatarUri: user?.avatarUri || "",
      bannerUri: profileDetails.bannerUri || "",
      displayName: user?.displayName || "",
      bio: profileDetails.bio || "",
      socialMediaLinks: profileDetails.socialMediaLinks,
      location: profileDetails.location || "",
      shortBio: profileDetails.shortBio || "",
      experiences: profileDetails.experiences || [],
      skills: profileDetails.skills,
      portfolio: profileDetails.portfolio,
    }),
    [user?.avatarUri, user?.displayName, profileDetails],
  );

  const { editUser, isPending } = useEditUserProfile();
  const form = useForm<UserFormSchemaType>({
    mode: "all",
    resolver: zodResolver(userFormSchema),
    defaultValues,
  });

  // Subscribe to isDirty during render so react-hook-form tracks draft edits.
  const { isDirty } = form.formState;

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

  const { toast } = useToast();
  const t = useTranslations("settings");

  const bio = form.watch("bio");

  const onSubmit = async (values: UserFormSchemaType) => {
    await runSingleFlight(isSavingRef, async () => {
      const submittedRawValues = structuredClone(form.getValues());
      setIsSaving(true);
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
            "Refusing to overwrite profile bio because editor state is out of sync with the decoded record.",
          );
        }
        if (!user) {
          throw new Error("no user");
        }
        const token = await getToken();
        if (!token) {
          throw new Error("invalid clerk token");
        }
        if (!userProfileId) {
          throw new Error("no user profile id");
        }

        const freshProfileRes = await zenaoClient.getUsersProfile({
          ids: [userProfileId],
        });
        const liveServerProfile =
          freshProfileRes?.profiles?.find((p) => p.userId === userProfileId) ??
          freshProfileRes?.profiles?.[0];
        const cachedProfile = queryClient.getQueryData(
          profileOptions(userProfileId).queryKey,
        );
        const liveProfile = liveServerProfile ?? cachedProfile;
        const liveDecodedOk = liveProfile
          ? tryDeserializeWithFrontMatter({
              serialized: liveProfile.bio ?? "",
              schema: profileDetailsSchema,
              contentFieldName: "bio",
            }).ok
          : latestRecordStateRef.current.decodedOk;
        const liveRevision = liveProfile
          ? buildProfileRevision({
              displayName: liveProfile.displayName,
              avatarUri: liveProfile.avatarUri,
              serializedBio: liveProfile.bio ?? "",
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
            "Refusing to overwrite profile bio because a newer record revision arrived while saving.",
          );
        }

        const bio = serializeWithFrontMatter<Omit<ProfileDetails, "bio">>(
          values.bio,
          {
            socialMediaLinks: values.socialMediaLinks,
            location: values.location,
            shortBio: values.shortBio,
            bannerUri: values.bannerUri,
            experiences: values.experiences,
            skills: values.skills,
            portfolio: values.portfolio,
          },
        );

        await editUser({
          userId: userProfileId,
          token,
          avatarUri: values.avatarUri,
          displayName: values.displayName,
          bio,
        });

        trackEvent("UserProfileEdited");

        const ownSavedRevision = buildProfileRevision({
          displayName: values.displayName,
          avatarUri: values.avatarUri,
          serializedBio: bio,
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
          form.reset(values, { keepValues: true, keepIsValid: true });
          for (const key of Object.keys(
            draftSnapshot,
          ) as (keyof UserFormSchemaType)[]) {
            const changed = !areFormValuesEqual(
              draftSnapshot[key],
              submittedRawValues[key],
            );
            form.setValue(
              key,
              (changed ? draftSnapshot[key] : values[key]) as never,
              {
                shouldDirty: true,
                shouldValidate: true,
              },
            );
          }
        } else {
          expectedPostSaveRevisionRef.current = null;
          router.push(`/profile/${userProfileId}`);
        }
        toast({
          title: t("toast-success"),
        });
      } catch (err) {
        captureException(err);
        toast({
          variant: "destructive",
          title: t("toast-error"),
        });
      } finally {
        setIsSaving(false);
        setSaveCycle((c) => c + 1);
      }
    });
  };

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="flex flex-col gap-8 w-full"
      >
        <div className="relative w-full flex flex-col gap-4">
          <FormFieldImage
            control={form.control}
            name="bannerUri"
            placeholder={t("banner-placeholder")}
            aspectRatio={[4, 1]}
            fileSizeLimitMb={IMAGE_FILE_SIZE_LIMIT}
            className="w-full rounded-xl overflow-hidden"
            tooltip={<Text size="sm">{t("change-banner")}</Text>}
          />
          <div className="w-[96px] md:w-[128px] absolute -bottom-20 left-6">
            <FormFieldImage
              control={form.control}
              name="avatarUri"
              placeholder={t("avatar-placeholder")}
              aspectRatio={[4, 4]}
              fileSizeLimitMb={IMAGE_FILE_SIZE_LIMIT}
              className="w-full rounded-xl overflow-hidden"
              tooltip={<Text size="sm">{t("change-avatar")}</Text>}
            />
          </div>
        </div>

        <div className="grid grid-cols-1 lg:grid-cols-2 gap-6 mt-20 w-full">
          <div className="flex flex-col gap-4 w-full">
            <FormFieldInputString
              control={form.control}
              name="displayName"
              label={t("name-label")}
              placeholder={t("name-placeholder")}
            />

            <Card className="rounded px-3 border-custom-input-border p-4 w-full">
              <div className="mb-4 flex items-center gap-2">
                <Heading level={3}>{t("shortbio-label")}</Heading>
              </div>
              <FormFieldInputString
                control={form.control}
                name="shortBio"
                placeholder={t("shortbio-placeholder")}
                className="mb-4"
              />

              <div className="flex flex-col gap-4 relative">
                <div className="flex items-center gap-2">
                  <Heading level={3}>{t("bio-label")}</Heading>
                </div>

                <Tabs defaultValue="write" className="w-full">
                  <TabsIconsList
                    tabs={getMarkdownEditorTabs({
                      writeLabel: t("write-tab"),
                      previewLabel: t("preview-tab"),
                    })}
                    className="absolute top-0 right-0 rounded p-0 h-fit"
                  />
                  <TabsContent value="write" tabIndex={-1}>
                    <FormFieldTextArea
                      control={form.control}
                      name="bio"
                      placeholder={t("bio-placeholder")}
                      className={cn("w-full placeholder:text-secondary-color")}
                      maxLength={1000}
                      wordCounter
                    />
                  </TabsContent>
                  <TabsContent value="preview">
                    <MarkdownPreview markdownString={bio} />
                  </TabsContent>
                </Tabs>
              </div>
            </Card>
          </div>
          <div className="flex flex-col gap-4 w-full">
            <FormFieldInputString
              control={form.control}
              name="location"
              label={t("location-label")}
              placeholder={t("location-placeholder")}
            />

            <SocialMediaLinks control={form.control} name="socialMediaLinks" />
            <SkillsList form={form} />
          </div>

          <div className="flex flex-coll gap-4 w-full lg:col-span-2">
            <UserExperiences form={form} />
          </div>

          <ButtonWithChildren
            loading={isPending || isSaving}
            disabled={
              isPending ||
              isSaving ||
              !decodedOk ||
              syncedRevision !== recordRevision
            }
            type="submit"
            className="w-full"
          >
            {t("save-button")}
          </ButtonWithChildren>
        </div>
      </form>
    </Form>
  );
};
