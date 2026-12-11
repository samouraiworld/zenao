"use client";

import { useQueryState } from "nuqs";
import React, { Suspense } from "react";
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { Label } from "@/components/shadcn/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/shadcn/select";
import EventsTable from "@/components/features/dashboard/home/events-table";
import Heading from "@/components/widgets/texts/heading";
import EventsTableViewLoading from "@/components/features/dashboard/home/events-table/events-table-view-loading";

interface EventsTableProps {
  now: number;
}

export default function EventsPageLayout({ now }: EventsTableProps) {
  const router = useRouter();
  const tForms = useTranslations("forms");
  const t = useTranslations("dashboard.eventsTable");
  const [tab] = useQueryState<"upcoming" | "past">("tab", {
    defaultValue: "upcoming",
    parse: (value) =>
      value === "upcoming" || value === "past" ? value : "upcoming",
  });

  return (
    <div className="flex flex-col gap-6">
      <Heading level={1} className="text-2xl">
        {t("events")}
      </Heading>

      <div className="flex flex-col gap-4">
        <div className="w-full flex flex-col justify-start gap-6">
          <div className="flex items-center justify-between">
            <Label htmlFor="view-selector" className="sr-only">
              View
            </Label>
            <Select
              defaultValue="upcoming"
              value={tab}
              onValueChange={(value) => {
                router.push(`/dashboard?tab=${value}`);
              }}
            >
              <SelectTrigger
                className="flex w-fit xl:hidden"
                id="view-selector"
              >
                <SelectValue placeholder={tForms("select-view")} />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="upcoming">{t("upcoming")}</SelectItem>
                <SelectItem value="past">{t("past")}</SelectItem>
              </SelectContent>
            </Select>
            <RoutedTabNav
              variant="segmented"
              activeValue={tab}
              className="hidden xl:flex"
              items={[
                {
                  value: "upcoming",
                  href: "/dashboard?tab=upcoming",
                  label: t("upcoming"),
                },
                {
                  value: "past",
                  href: "/dashboard?tab=past",
                  label: t("past"),
                },
              ]}
            />
          </div>

          <Suspense fallback={<EventsTableViewLoading />}>
            <EventsTable now={now} tab={tab} />
          </Suspense>
        </div>
      </div>
    </div>
  );
}
