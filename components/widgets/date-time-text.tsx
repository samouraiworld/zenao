"use client";

import { fromUnixTime, formatDistanceStrict } from "date-fns";
import React, { useState } from "react";
import { useLocale } from "next-intl";
import Text, { type TextProps } from "@/components/widgets/texts/text";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { useLayoutNow } from "@/hooks/use-layout-now";
import { formatEventDateInTimeZone } from "@/lib/event-time";

interface DateTimeTextProps extends Omit<TextProps, "children"> {
  datetime: number | bigint;
}

// A datetime Text that can toggles the display between the full datetime or distance from now
export function DateTimeText({ datetime, ...textProps }: DateTimeTextProps) {
  const [isFullDatetime, setIsFullDatetime] = useState(false);
  const locale = useLocale();
  const timeZone = useLayoutTimezone();
  const now = useLayoutNow();
  return (
    <div
      className="cursor-pointer hover:opacity-50"
      onClick={() => setIsFullDatetime((isFullDatetime) => !isFullDatetime)}
    >
      <Text {...textProps} suppressHydrationWarning>
        {isFullDatetime
          ? formatEventDateInTimeZone(datetime, timeZone, "Pp", locale)
          : formatDistanceStrict(now, fromUnixTime(Number(datetime)))}
      </Text>
    </div>
  );
}
