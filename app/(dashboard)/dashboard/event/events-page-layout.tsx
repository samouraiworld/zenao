"use client";

import { useQueryState } from "nuqs";
import React, { Suspense } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import { Plus } from "lucide-react";
import { Button } from "@/components/shadcn/button";
import { Tabs, TabsList, TabsTrigger } from "@/components/shadcn/tabs";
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
import Text from "@/components/widgets/texts/text";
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
      <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex flex-col gap-1">
          <Heading
            level={1}
            className="text-2xl sm:text-3xl font-bold tracking-tight"
          >
            {t("events")}
          </Heading>
          <Text size="sm" variant="secondary">
            {t("subtitle")}
          </Text>
        </div>

        <Button
          asChild
          className="w-fit rounded-full bg-primary px-5 text-primary-foreground shadow-sm"
        >
          <Link href="/dashboard/event/create">
            <Plus className="h-4 w-4" />
            {t("create-event-btn")}
          </Link>
        </Button>
      </div>

      <div className="flex flex-col gap-4 rounded-2xl border border-border/70 bg-card/85 p-4 sm:p-6 shadow-sm">
        <Tabs
          defaultValue="upcoming"
          value={tab}
          className="w-full flex-col justify-start gap-6"
        >
          <div className="flex items-center justify-between">
            <Label htmlFor="view-selector" className="sr-only">
              {tForms("select-view")}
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
            <TabsList className="**:data-[slot=badge]:bg-muted-foreground/30 hidden **:data-[slot=badge]:size-5 **:data-[slot=badge]:rounded-full **:data-[slot=badge]:px-1 xl:flex">
              <Link href="/dashboard?tab=upcoming">
                <TabsTrigger value="upcoming" className="gap-2">
                  {t("upcoming")}
                </TabsTrigger>
              </Link>
              <Link href="/dashboard?tab=past">
                <TabsTrigger value="past" className="gap-2">
                  {t("past")}
                </TabsTrigger>
              </Link>
            </TabsList>
          </div>

          <Suspense fallback={<EventsTableViewLoading />}>
            <EventsTable now={now} tab={tab} />
          </Suspense>
        </Tabs>
      </div>
    </div>
  );
}
