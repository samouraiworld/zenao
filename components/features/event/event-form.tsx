import Link from "next/link";
import { UseFormReturn, useFieldArray } from "react-hook-form";
import { useTranslations } from "next-intl";
import { useEffect, useMemo, useRef, useState } from "react";
import { fromUnixTime, getUnixTime, minutesToSeconds } from "date-fns";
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
import { calendarDateToWallYMD, getEventDayKey } from "@/lib/event-time";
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
import { GenerativeEventPoster } from "@/components/widgets/generative/generative-event-poster";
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
  const title = form.watch("title");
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
  const {
    options: currencyOptions,
    isLoading: payoutLoading,
    isError: payoutError,
    isStripeUnconfigured,
    canEditPaidPrices,
  } = useCurrencyOptionsForCommunity(communityId);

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
        className="flex w-full flex-col sm:flex-row sm:h-full gap-10"
      >
        <div className="flex flex-col w-full gap-10 md:gap-4">
          <FormFieldImage
            name="imageUri"
            control={form.control}
            placeholder={t("image-uri-placeholder")}
            aspectRatio={eventImageAspectRatio}
            fileSizeLimitMb={IMAGE_FILE_SIZE_LIMIT}
            tooltip={imageUri ? <Text>{t("change-image")}</Text> : null}
            removeLabel={t("remove-cover")}
            emptyFallback={
              <GenerativeEventPoster
                seed={title || "zenao-event-draft"}
                label={title || undefined}
                className="border-0 rounded-none"
              />
            }
            fit="pad"
          />
          <EventFormCommunitySelector form={form} />
        </div>

        <div className="flex flex-col gap-6 w-full">
          <FormFieldTextArea
            control={form.control}
            name="title"
            className={cn(
              "font-semibold text-3xl overflow-hidden bg-transparent",
              "border-0 rounded-sm focus-visible:ring-2 focus-visible:ring-ring p-0 w-full placeholder:text-secondary-color",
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
          <Card className="rounded px-3 border-custom-input-border focus-within:ring-2 focus-within:ring-ring">
            <div className="flex flex-col gap-4 relative">
              <div className="mb-2 flex items-center gap-2">
                <Heading level={3}>{t("description-label")}</Heading>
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
                  <div className="flex flex-col gap-2 w-full">
                    <FormFieldTextArea
                      ref={descriptionRef}
                      control={form.control}
                      name="description"
                      placeholder={t("description-placeholder")}
                      className={cn(
                        "bg-transparent",
                        "border-0 rounded-sm focus-visible:ring-2 focus-visible:ring-ring p-0 w-full placeholder:text-secondary-color",
                      )}
                      maxLength={10000}
                      wordCounter
                    />
                    {/* Upload image buttons */}
                    <div className="flex flex-row gap-2 self-end">
                      <Button
                        variant="ghost"
                        className={cn(
                          "w-fit flex items-center justify-center cursor-pointer",
                          "hover:bg-neutral-700",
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
                          "w-fit flex px-4 items-center justify-center cursor-pointer",
                          "hover:bg-neutral-700",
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
                    <div className="w-full h-32 flex items-center justify-center text-sm text-muted-foreground">
                      {t("preview-empty")}
                    </div>
                  ) : null}
                  <MarkdownPreview markdownString={description} />
                </TabsContent>
              </Tabs>
            </div>
          </Card>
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
            <Label htmlFor="virtual">Online event</Label>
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
              handleSelect={(timeZone: string) => {
                form.setValue("location", {
                  ...location,
                  timeZone,
                });
              }}
            />
          )}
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
              isPayoutLoading={payoutLoading}
              isPayoutError={payoutError}
              canEditPaidPrices={canEditPaidPrices}
            />
          ))}
          <FormDescription>
            {t("price-helper")}
            {!communityId ? (
              ` ${t("price-community-required")}`
            ) : isStripeUnconfigured ? (
              <>
                {" "}
                {t("price-stripe-not-configured")}{" "}
                <Link
                  href={`/dashboard/community/${communityId}/payouts`}
                  className="text-[var(--vermilion-text)] hover:underline"
                >
                  {t("price-stripe-setup-link")}
                </Link>
              </>
            ) : null}
          </FormDescription>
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
                if (!startDate) return false;
                return (
                  getUnixTime(date) < Number(startDate) + minutesToSeconds(15)
                );
              },
            ]}
            disabledDates={[
              ...(minDateRange
                ? [
                    (date: Date) => {
                      const ymd = calendarDateToWallYMD(date);
                      const dayKey = `${ymd.year}-${String(ymd.month).padStart(2, "0")}-${String(ymd.day).padStart(2, "0")}`;
                      return (
                        dayKey <
                        getEventDayKey(getUnixTime(minDateRange), timeZone)
                      );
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
                if (!startDate) return false;
                const ymd = calendarDateToWallYMD(date);
                const dayKey = `${ymd.year}-${String(ymd.month).padStart(2, "0")}-${String(ymd.day).padStart(2, "0")}`;
                return dayKey < getEventDayKey(Number(startDate), timeZone);
              },
            ]}
          />
          <FormDescription>
            Displayed time corresponds to {timeZone}
          </FormDescription>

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

          <ButtonWithChildren
            loading={isLoading}
            type="submit"
            disabled={!isSubmittable}
          >
            {isEditing ? t("edit-event-button") : t("create-event-button")}
          </ButtonWithChildren>
        </div>
      </form>
    </Form>
  );
};
