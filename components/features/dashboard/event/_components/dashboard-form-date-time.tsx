import { useTranslations } from "next-intl";
import { useFormContext } from "react-hook-form";
import { fromUnixTime, getUnixTime, minutesToSeconds } from "date-fns";
import { EventFormSchemaType } from "@/types/schemas";
import { calendarDateToWallYMD, getEventDayKey } from "@/lib/event-time";
import { FormFieldDatePicker } from "@/components/widgets/form/form-field-date-picker";
import { resolveDraftEventTimezone } from "@/lib/event-location";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { useDashboardEventContext } from "@/components/providers/dashboard-event-context-provider";
import { FormDescription } from "@/components/shadcn/form";

interface DashboardFormDateTimeProps {
  minDateRange?: Date;
  maxDateRange?: Date;
}

export default function DashboardFormDateTime({
  minDateRange,
  maxDateRange,
}: DashboardFormDateTimeProps) {
  const form = useFormContext<EventFormSchemaType>();
  const { eventInfo } = useDashboardEventContext();
  const t = useTranslations("eventForm");

  const startDate = form.watch("startDate");
  const endDate = form.watch("endDate");
  const location = form.watch("location");
  const eventTimezone = resolveDraftEventTimezone(location, eventInfo.timezone);
  const timeZone = useLayoutTimezone(eventTimezone);

  return (
    <>
      <div className="grid grid-cols-1 gap-6">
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
          {t("displayed-timezone", { timeZone })}
        </FormDescription>
      </div>
    </>
  );
}
