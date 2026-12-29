import { useFormContext } from "react-hook-form";
import { useTranslations } from "next-intl";
import { EventFormSchemaType } from "@/types/schemas";
import { FormFieldImage } from "@/components/widgets/form/form-field-image";
import { eventImageAspectRatio } from "@/components/features/event/event-image";
import { IMAGE_FILE_SIZE_LIMIT } from "@/components/features/event/constants";
import { GenerativeEventPoster } from "@/components/widgets/generative/generative-event-poster";
import { useDashboardEventContext } from "@/components/providers/dashboard-event-context-provider";
import Text from "@/components/widgets/texts/text";

export default function DashboardFormImage() {
  const form = useFormContext<EventFormSchemaType>();
  const { eventId } = useDashboardEventContext();
  const t = useTranslations("eventForm");

  const imageUri = form.watch("imageUri");
  const title = form.watch("title");

  return (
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
          seed={eventId || title || "zenao-event-draft"}
          label={title || undefined}
          className="border-0 rounded-none"
        />
      }
      fit="pad"
    />
  );
}
