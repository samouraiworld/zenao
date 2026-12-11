"use client";

import { useTranslations } from "next-intl";
import RoutedTabNav from "@/components/widgets/tabs/routed-tab-nav";
import { FromFilter } from "@/lib/search-params";

function EventFromFilterTab({
  from,
  tabLinks,
}: {
  from: FromFilter;
  tabLinks: { upcoming: string; past: string };
}) {
  const t = useTranslations("events-list");

  return (
    <RoutedTabNav
      variant="segmented"
      activeValue={from}
      className="grid w-full grid-cols-2"
      itemClassName="w-full"
      items={[
        {
          value: "upcoming",
          href: tabLinks.upcoming,
          label: t("upcoming"),
        },
        {
          value: "past",
          href: tabLinks.past,
          label: t("past"),
        },
      ]}
    />
  );
}

export default EventFromFilterTab;
