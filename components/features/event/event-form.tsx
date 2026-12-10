import Link from "next/link";
import { UseFormReturn, useFieldArray } from "react-hook-form";
import { useTranslations } from "next-intl";
import { useEffect, useMemo, useRef, useState } from "react";
import {
  fromUnixTime,
  getUnixTime,
  hoursToMinutes,
  isSameDay,
  minutesToSeconds,
} from "date-fns";
import { AudioWaveformIcon, Eye, EyeOff, ImageIcon } from "lucide-react";
import { Card } from "../../widgets/cards/card";
import { Tabs, TabsContent } from "../../shadcn/tabs";
import { MarkdownPreview } from "../../widgets/markdown-preview";
import { Switch } from "../../shadcn/switch";
import { Label } from "../../shadcn/label";
import MapCaller from "../../widgets/map/map-lazy-components";
import { Button } from "../../shadcn/button";
import { ButtonWithChildren } from "../../widgets/buttons/button-with-children";
import EventFormCommunitySelector from "./event-form-community-selector";
import { eventImageAspectRatio } from "./event-image";
import { Form, FormDescription } from "@/components/shadcn/form";
import { currentTimezone } from "@/lib/time";
import { cn } from "@/lib/tailwind";
import { useToast } from "@/hooks/use-toast";
import useMarkdownUpload from "@/hooks/use-markdown-upload";
import { FormFieldDatePicker } from "@/components/widgets/form/form-field-date-picker";
import { FormFieldImage } from "@/components/widgets/form/form-field-image";
import { FormFieldInputString } from "@/components/widgets/form/form-field-input-string";
import { FormFieldLocation } from "@/components/widgets/form/form-field-location";
import { FormFieldSwitch } from "@/components/widgets/form/form-field-switch";
import { FormFieldTextArea } from "@/components/widgets/form/form-field-textarea";
import { TimeZonesPopover } from "@/components/widgets/form/time-zones-popover";
import Text from "@/components/widgets/texts/text";
import { EventFormSchemaType } from "@/types/schemas";
import { PriceGroupFieldSet } from "@/components/features/event/price-group-field-set";
import TabsIconsList from "@/components/widgets/tabs/tabs-icons-list";
import { getMarkdownEditorTabs } from "@/lib/markdown-editor";
import Heading from "@/components/widgets/texts/heading";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { locationTimezone } from "@/lib/event-location";
import { captureException } from "@/lib/report";
import {
  AUDIO_FILE_SIZE_LIMIT,
  AUDIO_FILE_SIZE_LIMIT_MB,
  IMAGE_FILE_SIZE_LIMIT,
  IMAGE_FILE_SIZE_LIMIT_MB,
} from "@/components/features/event/constants";
import { useCurrencyOptionsForCommunity } from "@/lib/pricing";

interface EventFormProps {
  form: UseFormReturn<EventFormSchemaType>;
  onSubmit: (values: EventFormSchemaType) => Promise<void>;
  isLoading: boolean;
  defaultExclusive?: boolean;
  isEditing?: boolean;
  minDateRange?: Date;
  maxDateRange?: Date;
}

export const EventForm: React.FC<EventFormProps> = ({
  form,
  onSubmit,
  isLoading,
  defaultExclusive,
  minDateRange,
  maxDateRange,
  isEditing = false,
}) => {
  const { toast } = useToast();
  const { fields: priceGroupFields } = useFieldArray({
    control: form.control,
    name: "pricesGroups",
  });
  const description = form.watch("description");
  const location = form.watch("location");
  const startDate = form.watch("startDate");
  const endDate = form.watch("endDate");
  const imageUri = form.watch("imageUri");
  const exclusive = form.watch("exclusive");
  const discoverable = form.watch("discoverable");
  const communityId = form.watch("communityId");
  const t = useTranslations("eventForm");

  const [isVirtual, setIsVirtual] = useState<boolean>(
    location.kind === "virtual" || false,
  );
  const [marker, setMarker] = useState<{ lat: number; lng: number } | null>(
    null,
  );
  const isCustom = useMemo(() => !isVirtual && !marker, [isVirtual, marker]);
  const eventTimezone = locationTimezone(location);
  const timeZone = useLayoutTimezone(eventTimezone);
  const { options: currencyOptions, isLoading: payoutLoading } =
    useCurrencyOptionsForCommunity(communityId);

  // Upload
  const descriptionRef = useRef<HTMLTextAreaElement>(null);
  const hiddenAudioInputRef = useRef<HTMLInputElement>(null);
  const hiddenImgInputRef = useRef<HTMLInputElement>(null);

  const { uploadMdFile, uploading, setCursor } =
    useMarkdownUpload(descriptionRef);

  const isSubmittable = useMemo(
    () => form.formState.isValid && form.formState.isDirty && !isLoading,
    [form.formState.isValid, form.formState.isDirty, isLoading],
  );

  const handleImageChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    try {
      const file = e.target?.files?.[0];
      if (!file) {
        toast({
          variant: "destructive",
          title: t("no-file-selected-error"),
        });
        return;
      }

      await uploadMdFile(
        file,
        "image",
        (text) => {
          form.setValue("description", text);
        },
        (text) => {
          form.setValue("description", text);
          descriptionRef.current?.focus();
        },
        IMAGE_FILE_SIZE_LIMIT,
      );
    } catch (error) {
      captureException(error);
      console.error("Error uploading image:", error);
      if (
        error instanceof Error &&
        error.message.includes("File size exceeds limit")
      ) {
        toast({
          variant: "destructive",
          title: t("error-filesize-exceeds-limit", {
            size: IMAGE_FILE_SIZE_LIMIT_MB,
          }),
        });
      } else {
        toast({
          variant: "destructive",
          title: t("error-file-uploading-img"),
        });
      }
    } finally {
      if (hiddenImgInputRef.current) {
        hiddenImgInputRef.current.value = "";
      }
    }
  };

  const handleAudioChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    try {
      const file = e.target?.files?.[0];
      if (!file) {
        toast({
          variant: "destructive",
          title: t("no-file-selected-error"),
        });
        return;
      }

      await uploadMdFile(
        file,
        "audio",
        (text) => {
          form.setValue("description", text);
        },
        (text) => {
          form.setValue("description", text);
          descriptionRef.current?.focus();
        },
        AUDIO_FILE_SIZE_LIMIT,
      );
    } catch (error) {
      captureException(error);
      console.error("Error uploading audio:", error);
      if (
        error instanceof Error &&
        error.message.includes("File size exceeds limit")
      ) {
        toast({
          variant: "destructive",
          title: t("error-filesize-exceeds-limit", {
            size: AUDIO_FILE_SIZE_LIMIT_MB,
          }),
        });
      } else {
        toast({
          variant: "destructive",
          title: t("error-file-uploading-audio"),
        });
      }
    } finally {
      if (hiddenAudioInputRef.current) {
        hiddenAudioInputRef.current.value = "";
      }
    }
  };

  useEffect(() => {
    if (location.kind === "geo") {
      setMarker({ lat: location.lat, lng: location.lng });
    }
  }, [location]);

  useEffect(() => {
    if (!exclusive) {
      form.setValue("password", "");
    } else {
      form.setValue("password", undefined);
    }
  }, [exclusive, form]);

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className="grid w-full grid-cols-1 items-start gap-8 lg:grid-cols-12"
      >
        <div className="flex w-full flex-col gap-6 lg:sticky lg:top-20 lg:col-span-5">
          <div className="overflow-hidden rounded-2xl border border-border/70 bg-card/85 p-4 shadow-sm">
            <FormFieldImage
              name="imageUri"
              control={form.control}
              placeholder={t("image-uri-placeholder")}
              aspectRatio={eventImageAspectRatio}
              fileSizeLimitMb={IMAGE_FILE_SIZE_LIMIT}
              tooltip={imageUri ? <Text>{t("change-image")}</Text> : null}
              fit="pad"
            />
          </div>
          <div className="rounded-2xl border border-border/70 bg-card/85 p-4 shadow-sm">
            <EventFormCommunitySelector form={form} />
          </div>
        </div>

        <div className="flex w-full flex-col gap-6 lg:col-span-7">
          <div className="flex flex-col gap-5 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm">
            <FormFieldTextArea
              control={form.control}
              name="title"
              className={cn(
                "w-full overflow-hidden border-0 bg-transparent p-0 text-3xl font-bold tracking-tight",
                "placeholder:text-secondary-color focus-visible:ring-transparent",
              )}
              placeholder={t("title-placeholder")}
              maxLength={140}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  // method to prevent from default behaviour
                  e.preventDefault();
                }
              }}
              wordCounter
            />
            <Card className="rounded-xl border border-border/80 px-4 py-3">
              <div className="relative flex flex-col gap-4">
                <div className="mb-1 flex items-center gap-2">
                  <Heading level={3}>{t("description-label")}</Heading>
                </div>

                <Tabs defaultValue="write" className="w-full">
                  <TabsIconsList
                    tabs={getMarkdownEditorTabs({
                      writeLabel: t("write-tab"),
                      previewLabel: t("preview-tab"),
                    })}
                    className="absolute top-0 right-0 h-fit rounded p-0"
                  />

                  <TabsContent value="write" tabIndex={-1}>
                    <div className="flex w-full flex-col gap-2">
                      <FormFieldTextArea
                        ref={descriptionRef}
                        control={form.control}
                        name="description"
                        placeholder={t("description-placeholder")}
                        className={cn(
                          "w-full border-0 bg-transparent p-0",
                          "placeholder:text-secondary-color focus-visible:ring-transparent",
                        )}
                        maxLength={10000}
                        wordCounter
                      />
                      {/* Upload image buttons */}
                      <div className="flex flex-row gap-2 self-end">
                        <Button
                          variant="ghost"
                          className={cn(
                            "flex w-fit cursor-pointer items-center justify-center",
                            "hover:bg-secondary",
                          )}
                          title={t("add-image-tooltip")}
                          onClick={(e) => {
                            e.preventDefault();
                            if (uploading) return;

                            setCursor(
                              descriptionRef.current?.selectionStart ??
                                descriptionRef.current?.textLength ??
                                0,
                            );
                            hiddenImgInputRef.current?.click();
                          }}
                          aria-label={t("add-image-aria-label")}
                        >
                          <ImageIcon className="!h-4 !w-4" />
                        </Button>
                        <input
                          type="file"
                          onChange={handleImageChange}
                          ref={hiddenImgInputRef}
                          className="hidden"
                          disabled={uploading}
                        />

                        <Button
                          variant="ghost"
                          className={cn(
                            "flex w-fit cursor-pointer items-center justify-center px-4",
                            "hover:bg-secondary",
                          )}
                          title={t("add-audio-tooltip")}
                          onClick={(e) => {
                            e.preventDefault();
                            if (uploading) return;

                            setCursor(
                              descriptionRef.current?.selectionStart ??
                                descriptionRef.current?.textLength ??
                                0,
                            );
                            hiddenAudioInputRef.current?.click();
                          }}
                          aria-label={t("add-audio-aria-label")}
                        >
                          <AudioWaveformIcon className="!h-4 !w-4" />
                        </Button>
                        <input
                          type="file"
                          onChange={handleAudioChange}
                          ref={hiddenAudioInputRef}
                          className="hidden"
                          disabled={uploading}
                        />
                      </div>
                    </div>
                  </TabsContent>
                  <TabsContent value="preview">
                    {description.trim() === "" ? (
                      <div className="flex h-32 w-full items-center justify-center text-sm text-muted-foreground">
                        {t("preview-empty")}
                      </div>
                    ) : null}
                    <MarkdownPreview markdownString={description} />
                  </TabsContent>
                </Tabs>
              </div>
            </Card>
          </div>

          <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm">
            <Heading level={3} className="text-base font-semibold">
              {t("section-schedule-title")}
            </Heading>
            <div className="flex flex-col gap-4">
              <FormFieldDatePicker
                name="startDate"
                label={t("from")}
                control={form.control}
                placeholder={t("pick-a-start-date-placeholder")}
                timeZone={timeZone}
                onChange={(date: Date) => {
                  if (!endDate || date > fromUnixTime(Number(endDate))) {
                    form.setValue(
                      "endDate",
                      BigInt(getUnixTime(date) + minutesToSeconds(15)),
                      { shouldValidate: true },
                    );
                  }
                }}
                disabledDates={[
                  ...(minDateRange
                    ? [
                        {
                          before: minDateRange,
                        },
                      ]
                    : []),
                  ...(maxDateRange
                    ? [
                        {
                          after: maxDateRange,
                        },
                      ]
                    : []),
                ]}
                disabledHours={[
                  ...(minDateRange
                    ? [
                        {
                          before: minDateRange,
                        },
                      ]
                    : []),
                ]}
              />
              <FormFieldDatePicker
                name="endDate"
                label={t("to")}
                control={form.control}
                placeholder={t("pick-a-end-date-placeholder")}
                timeZone={timeZone}
                disabled={!startDate}
                disabledHours={[
                  (date: Date) => {
                    if (startDate) {
                      // We accept events on the same day
                      const currentStartDate = fromUnixTime(Number(startDate));

                      return (
                        isSameDay(currentStartDate, date) &&
                        hoursToMinutes(currentStartDate.getHours()) +
                          currentStartDate.getMinutes() +
                          15 /* Event duration 15 minutes minimum */ >
                          date.getHours() * 60 + date.getMinutes()
                      );
                    }

                    return false;
                  },
                ]}
                disabledDates={[
                  ...(minDateRange
                    ? [
                        {
                          before: minDateRange,
                        },
                      ]
                    : []),
                  ...(maxDateRange
                    ? [
                        {
                          after: maxDateRange,
                        },
                      ]
                    : []),
                  (date: Date) => {
                    if (startDate) {
                      // We accept events on the same day
                      const currentStartDate = fromUnixTime(Number(startDate));

                      return (
                        !isSameDay(currentStartDate, date) &&
                        currentStartDate > date
                      );
                    }

                    return false;
                  },
                ]}
              />
            </div>
            <FormDescription>
              {t("displayed-timezone", { timeZone })}
            </FormDescription>
          </div>

          <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm">
            <div className="flex items-center justify-between gap-2">
              <Heading level={3} className="text-base font-semibold">
                {t("section-location-title")}
              </Heading>
              <div className="flex items-center gap-2">
                <Switch
                  id="virtual"
                  checked={isVirtual}
                  onCheckedChange={(checked: boolean) => {
                    if (checked) {
                      form.setValue("location", {
                        kind: "virtual",
                        location: "",
                      });
                    } else {
                      form.setValue("location", {
                        kind: "custom",
                        address: "",
                        timeZone: currentTimezone(),
                      });
                    }
                    // We have to clear errors between changing location kinds
                    // If we have an error in virtual location and we change to custom, error stay as undefined and can't be clear
                    form.clearErrors("location");
                    setMarker(null);
                    setIsVirtual(checked);
                  }}
                />
                <Label htmlFor="virtual">{t("onlineEvent")}</Label>
              </div>
            </div>
            {isVirtual && location.kind === "virtual" ? (
              <FormFieldInputString
                control={form.control}
                name="location.location"
                placeholder={t("virtual-uri-placeholder")}
              />
            ) : (
              <FormFieldLocation form={form} onRemove={() => setMarker(null)} />
            )}
            {!isVirtual && location && marker && (
              <MapCaller lat={marker.lat} lng={marker.lng} />
            )}
            {isCustom && location.kind === "custom" && location.address && (
              <TimeZonesPopover
                defaultValue={location.timeZone}
                handleSelect={(tz: string) => {
                  form.setValue("location", {
                    ...location,
                    timeZone: tz,
                  });
                }}
              />
            )}
          </div>

          <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm">
            <Heading level={3} className="text-base font-semibold">
              {t("section-tickets-title")}
            </Heading>
            {(priceGroupFields.length > 0
              ? priceGroupFields
              : [{ id: "new" }]
            ).map((group, index) => (
              <PriceGroupFieldSet
                key={group.id ?? index}
                form={form}
                groupIndex={index}
                currencyOptions={currencyOptions}
                disabled={!communityId}
              />
            ))}
            <FormDescription>
              {t("price-helper")}
              {!communityId ? (
                ` ${t("price-community-required")}`
              ) : !payoutLoading && currencyOptions.length < 2 ? (
                <>
                  {" "}
                  {t("price-stripe-not-configured")}{" "}
                  <Link
                    href={`/dashboard/community/${communityId}/payouts`}
                    className="text-main hover:underline"
                  >
                    {t("price-stripe-setup-link")}
                  </Link>
                </>
              ) : null}
            </FormDescription>
          </div>

          <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-5 shadow-sm">
            <Heading level={3} className="text-base font-semibold">
              {t("section-access-title")}
            </Heading>
            {/* Private option */}
            <FormFieldSwitch
              control={form.control}
              name="exclusive"
              label={t("exclusive-label")}
            />

            {exclusive && (
              <FormFieldInputString
                control={form.control}
                name="password"
                inputType="password"
                placeholder={
                  isEditing && defaultExclusive
                    ? t("no-changes-password-placeholder")
                    : t("password-placeholder")
                }
                label={t("password-label")}
              />
            )}

            {/* Includes the event in listEventsInternal (eventreg.gno) if true */}
            <div className="flex items-center gap-2">
              <FormFieldSwitch
                control={form.control}
                name="discoverable"
                label={t("discoverable-label")}
              />
              {discoverable ? (
                <Eye className="size-5" />
              ) : (
                <EyeOff className="size-5" />
              )}
            </div>
          </div>

          <ButtonWithChildren
            loading={isLoading}
            type="submit"
            disabled={!isSubmittable}
            className="h-12 w-full rounded-full text-sm font-semibold shadow-sm"
          >
            {isEditing ? t("edit-event-button") : t("create-event-button")}
          </ButtonWithChildren>
        </div>
      </form>
    </Form>
  );
};
