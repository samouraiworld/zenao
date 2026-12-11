import { ColumnDef } from "@tanstack/react-table";
import { useMemo } from "react";
import Link from "next/link";
import { EllipsisVertical } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { UserAvatarWithName } from "@/components/features/user/user";
import { SafeEventInfo } from "@/types/schemas";
import { DataTableColumnHeader } from "@/components/widgets/data-table/data-table-column-header";
import Text from "@/components/widgets/texts/text";
import { Button } from "@/components/shadcn/button";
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

function CommunityEventDateCell({
  startDate,
  eventTimezone,
}: {
  startDate: bigint | number;
  eventTimezone?: string;
}) {
  const locale = useLocale();
  const timezone = useLayoutTimezone(eventTimezone);

  return (
    <Text size="sm" variant="secondary" suppressHydrationWarning>
      {formatEventDateInTimeZone(startDate, timezone, "PPp O", locale)}
    </Text>
  );
}

export const useCommunityEventsColumns = (): ColumnDef<SafeEventInfo>[] => {
  const t = useTranslations("dashboard.eventsTable");

  return useMemo(
    () => [
      {
        id: "startDate",
        accessorFn: (row) => Number(row.startDate),
        enableSorting: true,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t("date-column")} />
        ),
        cell: ({ row }) => (
          <CommunityEventDateCell
            startDate={row.original.startDate}
            eventTimezone={resolveEventTimezone(
              makeLocationFromEvent(row.original.location),
              row.original.timezone,
            )}
          />
        ),
        enableHiding: false,
      },
      {
        id: "title",
        accessorFn: (row) => row.title,
        header: ({ column }) => (
          <DataTableColumnHeader
            className="w-full text-left"
            column={column}
            title={t("name-column")}
          />
        ),
        cell: ({ row }) => (
          <Link
            href={`/dashboard/event/${row.original.id}`}
            onClick={(e) => e.stopPropagation()}
            className="text-sm font-medium hover:underline focus-visible:underline"
          >
            {row.original.title}
          </Link>
        ),
        enableSorting: false,
        sortDescFirst: true,
      },
      {
        id: "participants",
        accessorFn: (row) => row.participants,
        enableSorting: false,
        header: ({ column }) => (
          <DataTableColumnHeader
            column={column}
            title={t("participants-column")}
          />
        ),
        cell: ({ row }) => (
          <Text size="sm" variant="secondary">
            {row.original.participants}
          </Text>
        ),
      },
      {
        id: "organizers",
        accessorFn: (row) => row.organizers,
        enableSorting: false,
        header: ({ column }) => (
          <DataTableColumnHeader
            column={column}
            title={t("organizers-column")}
          />
        ),
        cell: ({ row }) => (
          <div className="flex h-full items-center">
            <UserAvatarWithName userId={row.original.organizers[0]} />
          </div>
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
                <Link href={`/dashboard/event/${row.original.id}`}>
                  {t("actions-menu.dashboard-view")}
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem asChild>
                <Link href={`/event/${row.original.id}`} target="_blank">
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
