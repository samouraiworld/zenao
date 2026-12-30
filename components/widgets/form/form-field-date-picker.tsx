"use client";

import { FieldValues, useController } from "react-hook-form";
import React, { useMemo, useState } from "react";
import { CalendarIcon } from "lucide-react";
import { fromUnixTime } from "date-fns";
import { DateInterval, DateRange, Matcher } from "react-day-picker";
import { useLocale, useTranslations } from "next-intl";
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/shadcn/form";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/shadcn/popover";
import { Button } from "@/components/shadcn/button";
import { cn } from "@/lib/tailwind";
import { Calendar } from "@/components/shadcn/calendar";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/shadcn/select";
import { ScrollArea } from "@/components/shadcn/scroll-area";
import Text from "@/components/widgets/texts/text";
import { FormFieldProps } from "@/types/schemas";
import {
  calendarDateToWallYMD,
  formatEventDateInTimeZone,
  getDefaultZonedTimeString,
  getZonedTimeString,
  getZonedWallParts,
  resolveWallDateTimeToUnix,
  unixToZonedCalendarDate,
} from "@/lib/event-time";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";

function isDateDisabled(date: Date, matcher: Matcher): boolean {
  if (!matcher) return false;

  if (typeof matcher === "boolean") return matcher;

  if (matcher instanceof Date) {
    return date.getTime() === matcher.getTime();
  }

  if (Array.isArray(matcher)) {
    return matcher.some((m) => isDateDisabled(date, m));
  }

  if (typeof matcher === "function") {
    return matcher(date);
  }

  if ("from" in matcher && "to" in matcher) {
    const { from, to } = matcher as DateRange;
    return from && to ? date >= from && date <= to : false;
  }

  if ("before" in matcher || "after" in matcher) {
    const { before, after } = matcher as DateInterval;
    return (before ? date < before : true) && (after ? date > after : true);
  }

  return false;
}

export function FormFieldDatePicker<T extends FieldValues>(
  props: FormFieldProps<T, bigint> & {
    timeZone: string;
    disabled?: boolean;
    disabledDates?: Matcher | Matcher[];
    disabledHours?: Matcher | Matcher[];
    onChange?: (date: Date) => void;
    label?: string;
  },
) {
  const locale = useLocale();
  const tA11y = useTranslations("a11y");
  const tEventForm = useTranslations("eventForm");
  const resolvedTimeZone = useLayoutTimezone(
    props.timeZone.length > 0 ? props.timeZone : undefined,
  );

  const { field } = useController({
    name: props.name,
    control: props.control,
  });
  const [isOpen, setIsOpen] = useState(false);
  const [isTimeOpen, setIsTimeOpen] = useState(false);
  const [dstError, setDstError] = useState<string | null>(null);

  const defaultTime = useMemo(() => {
    if (field.value) {
      return getZonedTimeString(Number(field.value), resolvedTimeZone);
    }
    return getDefaultZonedTimeString(resolvedTimeZone);
  }, [field.value, resolvedTimeZone]);

  const isTimeDisabled = React.useCallback(
    (unixValue: bigint | undefined, hours: number, minutes: number) => {
      if (!unixValue) return true;

      const dayParts = getZonedWallParts(Number(unixValue), resolvedTimeZone);
      const resolved = resolveWallDateTimeToUnix(
        {
          year: dayParts.year,
          month: dayParts.month,
          day: dayParts.day,
          hour: hours,
          minute: minutes,
          second: 0,
        },
        resolvedTimeZone,
      );

      // Nonexistent spring-forward DST wall time is unselectable
      if (!resolved.ok) {
        return true;
      }

      if (!props.disabledHours) {
        return false;
      }

      const instantDate = fromUnixTime(resolved.unixSec);
      return Array.isArray(props.disabledHours)
        ? props.disabledHours.some((matcher) =>
            isDateDisabled(instantDate, matcher),
          )
        : isDateDisabled(instantDate, props.disabledHours);
    },
    [props.disabledHours, resolvedTimeZone],
  );

  return (
    <FormField
      control={props.control}
      name={props.name}
      render={({ field: renderField }) => {
        const currentUnix = renderField.value
          ? Number(renderField.value)
          : undefined;
        const selectedCalendarDate =
          currentUnix !== undefined && Number.isFinite(currentUnix)
            ? unixToZonedCalendarDate(currentUnix, resolvedTimeZone)
            : undefined;

        return (
          <FormItem className="flex flex-col w-full gap-2">
            {props.label && <FormLabel>{props.label}</FormLabel>}
            <div className="flex w-full gap-4">
              <div className="flex w-full">
                <Popover open={isOpen} onOpenChange={setIsOpen}>
                  <PopoverTrigger asChild>
                    <FormControl>
                      <Button
                        variant="input"
                        aria-label={tA11y("pick-date")}
                        disabled={props.disabled}
                        className={cn(
                          "w-full",
                          !renderField.value && "text-muted-foreground",
                        )}
                      >
                        {currentUnix !== undefined ? (
                          formatEventDateInTimeZone(
                            currentUnix,
                            resolvedTimeZone,
                            "P",
                            locale,
                          )
                        ) : (
                          <Text variant="secondary">{props.placeholder}</Text>
                        )}
                        <CalendarIcon className="ml-auto h-4 w-4 opacity-50" />
                      </Button>
                    </FormControl>
                  </PopoverTrigger>
                  <PopoverContent className="w-auto max-auto p-0" align="start">
                    <Calendar
                      mode="single"
                      captionLayout="dropdown"
                      selected={selectedCalendarDate}
                      onSelect={(selectedDate) => {
                        if (!selectedDate) return;
                        const ymd = calendarDateToWallYMD(selectedDate);
                        const existing =
                          currentUnix !== undefined
                            ? getZonedWallParts(currentUnix, resolvedTimeZone)
                            : null;
                        const [fallbackH, fallbackM] = defaultTime
                          .split(":")
                          .map(Number);

                        const resolved = resolveWallDateTimeToUnix(
                          {
                            year: ymd.year,
                            month: ymd.month,
                            day: ymd.day,
                            hour: existing ? existing.hour : fallbackH,
                            minute: existing ? existing.minute : fallbackM,
                            second: existing ? (existing.second ?? 0) : 0,
                          },
                          resolvedTimeZone,
                          currentUnix,
                        );

                        if (!resolved.ok) {
                          setDstError(tEventForm("invalid-dst-time"));
                          return;
                        }

                        setDstError(null);
                        const nextUnix = BigInt(resolved.unixSec);
                        renderField.onChange(nextUnix);
                        if (props.onChange) {
                          props.onChange(fromUnixTime(resolved.unixSec));
                        }
                      }}
                      fromYear={new Date().getFullYear()}
                      toYear={new Date().getFullYear() + 10}
                      onDayClick={() => setIsOpen(false)}
                      disabled={props.disabledDates}
                      defaultMonth={selectedCalendarDate}
                    />
                  </PopoverContent>
                </Popover>
              </div>

              <div className="flex flex-col">
                <Select
                  open={isTimeOpen}
                  onOpenChange={setIsTimeOpen}
                  disabled={props.disabled || !renderField.value}
                  defaultValue={defaultTime}
                  value={defaultTime}
                  onValueChange={(e) => {
                    if (currentUnix === undefined) return;
                    const [hours, minutes] = e.split(":").map(Number);
                    const existing = getZonedWallParts(
                      currentUnix,
                      resolvedTimeZone,
                    );
                    const resolved = resolveWallDateTimeToUnix(
                      {
                        year: existing.year,
                        month: existing.month,
                        day: existing.day,
                        hour: hours,
                        minute: minutes,
                        second: 0,
                      },
                      resolvedTimeZone,
                    );

                    if (!resolved.ok) {
                      setDstError(tEventForm("invalid-dst-time"));
                      return;
                    }

                    setDstError(null);
                    renderField.onChange(BigInt(resolved.unixSec));
                    if (props.onChange) {
                      props.onChange(fromUnixTime(resolved.unixSec));
                    }
                  }}
                >
                  <SelectTrigger
                    aria-label={tA11y("pick-time")}
                    className="font-normal w-[120px] focus-visible:ring-2 focus-visible:ring-ring"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <ScrollArea className="h-[15rem]">
                      {Array.from({ length: 96 }).map((_, i) => {
                        const hourNum = Math.floor(i / 4);
                        const minNum = (i % 4) * 15;
                        const hour = hourNum.toString().padStart(2, "0");
                        const minute = minNum.toString().padStart(2, "0");

                        return (
                          <SelectItem
                            key={i}
                            value={`${hour}:${minute}`}
                            disabled={
                              isTimeOpen
                                ? isTimeDisabled(
                                    renderField.value,
                                    hourNum,
                                    minNum,
                                  )
                                : false
                            }
                          >
                            {hour}:{minute}
                          </SelectItem>
                        );
                      })}
                    </ScrollArea>
                  </SelectContent>
                </Select>
              </div>
            </div>
            {dstError && (
              <p className="text-[0.8rem] font-medium text-destructive">
                {dstError}
              </p>
            )}
            <FormMessage />
          </FormItem>
        );
      }}
    />
  );
}
