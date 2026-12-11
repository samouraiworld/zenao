import { CircleX, Eye, Save } from "lucide-react";
import { useTranslations } from "next-intl";
import { useFormContext } from "react-hook-form";
import { useMemo, useState } from "react";
import Link from "next/link";
import { Button } from "@/components/shadcn/button";
import { useDashboardEventEditionContext } from "@/components/providers/dashboard-event-edition-context-provider";
import { useIsMobile } from "@/hooks/use-mobile";
import { EventFormSchemaType } from "@/types/schemas";
import { CancelEventDialog } from "@/components/dialogs/cancel-event";
import { useDashboardEventContext } from "@/components/providers/dashboard-event-context-provider";

export default function DashboardFormActions() {
  const {
    eventId,
    eventInfo: { startDate },
  } = useDashboardEventContext();
  const { isSubmittable, isUpdating, save } = useDashboardEventEditionContext();
  const form = useFormContext<EventFormSchemaType>();
  const t = useTranslations("dashboard.eventDetails.header");
  const [isCancelDialogOpen, setIsCancelDialogOpen] = useState<boolean>(false);
  const isMobile = useIsMobile();

  const hasStarted = useMemo(() => {
    return Date.now() / 1000 >= Number(startDate);
  }, [startDate]);

  const cancelDisabled = isUpdating || hasStarted;

  return (
    <>
      <CancelEventDialog
        eventId={eventId}
        onOpenChange={setIsCancelDialogOpen}
        open={isCancelDialogOpen}
      />

      {isMobile ? (
        <>
          <div className="flex gap-4 justify-end">
            <Button
              type="button"
              variant="outline"
              disabled={cancelDisabled}
              onClick={() => setIsCancelDialogOpen(true)}
            >
              <CircleX />
              {t("cancel")}
            </Button>

            <Button type="button" variant="outline" asChild>
              <Link href={`/event/${eventId}`} target="_blank">
                <Eye />
                {t("seeAsCustomer")}
              </Link>
            </Button>
          </div>

          <div className="w-full fixed bottom-0 left-0 right-0 flex flex-col pt-4 pb-[calc(1rem+env(safe-area-inset-bottom))] bg-muted border-t z-50">
            <div className="flex mx-auto">
              <Button
                type="button"
                disabled={!isSubmittable || isUpdating}
                onClick={() => form.handleSubmit(save)()}
                className="w-fit"
              >
                <Save />
                {t("saveChanges")}
              </Button>
            </div>
          </div>
        </>
      ) : (
        <div className="flex flex-wrap-reverse h-fit gap-4 justify-end">
          <Button
            type="button"
            variant="outline"
            disabled={cancelDisabled}
            onClick={() => setIsCancelDialogOpen(true)}
          >
            <CircleX />
            {t("cancel")}
          </Button>

          <Button type="button" variant="outline" asChild>
            <Link href={`/event/${eventId}`} target="_blank">
              <Eye />
              {t("seeAsCustomer")}
            </Link>
          </Button>
        </div>
      )}
    </>
  );
}
