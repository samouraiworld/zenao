import { ColumnDef } from "@tanstack/react-table";
import { EllipsisVertical } from "lucide-react";
import Link from "next/link";
import { useMemo } from "react";
import { useLocale, useTranslations } from "next-intl";
import { Button } from "@/components/shadcn/button";
import { DataTableColumnHeader } from "@/components/widgets/data-table/data-table-column-header";
import Text from "@/components/widgets/texts/text";
import { SafeEventUser } from "@/types/schemas";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/shadcn/dropdown-menu";
import { useLayoutTimezone } from "@/hooks/use-layout-timezone";
import { resolveEventTimezone } from "@/lib/event-location";
import { makeLocationFromEvent } from "@/lib/location";
import { formatEventDateInTimeZone } from "@/lib/event-time";

function DashboardEventDateCell({
  startDate,
  eventTimezone,
}: {
  startDate: bigint | number;
  eventTimezone?: string;
}) {
  const locale = useLocale();
  const timezone = useLayoutTimezone(eventTimezone);

  return (
    <Text
      size="xs"
      variant="secondary"
      className="font-mono"
      suppressHydrationWarning
    >
      {formatEventDateInTimeZone(startDate, timezone, "PPp O", locale)}
    </Text>
  );
}

export const useEventsTableColumns: () => ColumnDef<SafeEventUser>[] = () => {
  const t = useTranslations("dashboard.eventsTable");

  return useMemo(
    () => [
      {
        id: "startDate",
        accessorFn: (row) => Number(row.event.startDate),
        enableSorting: true,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t("date-column")} />
        ),
        cell: ({ row }) => (
          <DashboardEventDateCell
            startDate={row.original.event.startDate}
            eventTimezone={resolveEventTimezone(
              makeLocationFromEvent(row.original.event.location),
              row.original.event.timezone,
            )}
          />
        ),
        enableHiding: false,
      },
      {
        id: "title",
        accessorFn: (row) => row.event.title,
        header: ({ column }) => (
          <DataTableColumnHeader
            className="w-full text-left"
            column={column}
            title={t("name-column")}
          />
        ),
        cell: ({ row }) => (
          <Link
            href={`/dashboard/event/${row.original.event.id}`}
            onClick={(e) => e.stopPropagation()}
            className="text-sm font-medium hover:underline focus-visible:underline"
          >
            {row.original.event.title}
          </Link>
        ),
        enableSorting: false,
        sortDescFirst: true,
      },
      {
        id: "participants",
        accessorFn: (row) => row.event.participants,
        enableSorting: false,
        header: ({ column }) => (
          <DataTableColumnHeader
            column={column}
            title={t("participants-column")}
          />
        ),
        cell: ({ row }) => (
          <Text size="xs" variant="secondary" className="font-mono">
            {row.original.event.participants}
          </Text>
        ),
      },
      {
        id: "roles",
        accessorFn: (row) => row.roles.join(", "),
        enableSorting: false,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t("roles-column")} />
        ),
        cell: ({ row }) => (
          <Text size="sm" variant="secondary">
            {row.original.roles.map((role) => role).join(", ")}
          </Text>
        ),
      },
      {
        id: "actions",
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t("actions-column")} />
        ),
        cell: ({ row }) => (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                onClick={(e) => e.stopPropagation()}
                className="data-[state=open]:bg-muted text-muted-foreground flex size-8"
                size="icon"
              >
                <EllipsisVertical />
                <span className="sr-only">{t("view-event")}</span>
              </Button>
            </DropdownMenuTrigger>

            <DropdownMenuContent
              align="end"
              onClick={(e) => e.stopPropagation()}
            >
              <DropdownMenuItem asChild>
                <Link href={`/dashboard/event/${row.original.event.id}`}>
                  {t("actions-menu.dashboard-view")}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem asChild>
                <Link href={`/event/${row.original.event.id}`} target="_blank">
                  {t("actions-menu.customer-view")}
                </Link>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ),
        enableSorting: false,
        meta: {
          className: "flex justify-end items-center px-4",
        },
      },
    ],
    [t],
  );
};
