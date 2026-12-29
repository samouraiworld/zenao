"use client";

import { useSuspenseQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { Download, ScanQrCode } from "lucide-react";
import { useAuth } from "@clerk/nextjs";
import { useTransition, useMemo, useCallback, useState } from "react";
import { parseAsInteger, useQueryStates } from "nuqs";
import { useTranslations } from "next-intl";
import Link from "next/link";
import {
  DEFAULT_EVENT_PARTICIPANTS_LIMIT,
  eventUsersWithRole,
} from "@/lib/queries/event-users";
import { DataTable as DataTableNew } from "@/components/widgets/data-table/data-table";
import Text from "@/components/widgets/texts/text";
import { useParticipantsColumns } from "@/components/features/dashboard/event-details/columns";
import { useDataTableInstance } from "@/hooks/use-data-table-instance";
import { DataTablePagination } from "@/components/widgets/data-table/data-table-pagination";
import { Button } from "@/components/shadcn/button";
import { zenaoClient } from "@/lib/zenao-client";
import { useDashboardEventContext } from "@/components/providers/dashboard-event-context-provider";
import { useActiveAccount } from "@/components/providers/active-account-provider";
import { useRemoveParticipant } from "@/lib/mutations/event-remove-participant";
import { useToast } from "@/hooks/use-toast";
import { useHeaderBuilder } from "@/hooks/use-header-builder";
import { captureException } from "@/lib/report";
import ConfirmationDialog from "@/components/dialogs/confirmation-dialog";

interface ParticipantsTableProps {
  eventId: string;
}

export default function ParticipantsTable({ eventId }: ParticipantsTableProps) {
  const t = useTranslations("dashboard.eventDetails.participants");
  const router = useRouter();
  const { getToken } = useAuth();
  const { toast } = useToast();
  const { buildHeaders } = useHeaderBuilder();

  const { roles, eventInfo } = useDashboardEventContext();
  const { activeAccount } = useActiveAccount();
  const teamId = activeAccount?.type === "team" ? activeAccount.id : undefined;
  const isOrganizer = roles.includes("organizer");

  const isEventPaid = useMemo(
    () =>
      eventInfo.pricesGroups.some((group) =>
        group.prices.some((price) => price.amountMinor > 0),
      ),
    [eventInfo.pricesGroups],
  );

  const hasEventStarted = useMemo(
    () => Date.now() / 1000 > eventInfo.startDate,
    [eventInfo.startDate],
  );

  const canDelete = isOrganizer && !isEventPaid && !hasEventStarted;

  const { data: participants } = useSuspenseQuery(
    eventUsersWithRole(eventId, "participant", { getToken, teamId }),
  );

  const { removeParticipant } = useRemoveParticipant();
  const [pendingDeleteUserId, setPendingDeleteUserId] = useState<string | null>(
    null,
  );

  const onDelete = useCallback((userId: string) => {
    setPendingDeleteUserId(userId);
  }, []);

  const handleConfirmDelete = useCallback(async () => {
    if (!pendingDeleteUserId) return;
    try {
      await removeParticipant({
        eventId,
        userId: pendingDeleteUserId,
        getToken,
      });
      toast({ title: t("toast-remove-participant-success") });
    } catch (err) {
      captureException(err);
      toast({
        variant: "destructive",
        title: t("toast-remove-participant-error"),
      });
    } finally {
      setPendingDeleteUserId(null);
    }
  }, [eventId, getToken, pendingDeleteUserId, removeParticipant, t, toast]);

  const [tablePagination, setTablePagination] = useQueryStates(
    {
      page: parseAsInteger.withDefault(1),
      limit: parseAsInteger.withDefault(DEFAULT_EVENT_PARTICIPANTS_LIMIT),
    },
    {
      scroll: false,
      clearOnDefault: true,
    },
  );

  const columns = useParticipantsColumns(canDelete ? { onDelete } : undefined);
  const table = useDataTableInstance({
    data: participants,
    columns,
    enableRowSelection: false,
    defaultPageSize:
      tablePagination.limit < 10
        ? tablePagination.limit
        : DEFAULT_EVENT_PARTICIPANTS_LIMIT,
    defaultPageIndex:
      tablePagination.page - 1 >= 0 ? tablePagination.page - 1 : 0,
    getRowId: (row) => row,
  });

  const [isPending, startTransition] = useTransition();
  const onDownloadParticipantList = () => {
    startTransition(async () => {
      try {
        const token = await getToken();
        if (!token) {
          throw new Error("not authenticated");
        }
        const response = await zenaoClient.exportParticipants(
          { eventId },
          { headers: buildHeaders(token) },
        );
        const blob = new Blob([response.content], { type: response.mimeType });
        const url = URL.createObjectURL(blob);
        const link = document.createElement("a");
        link.href = url;
        link.download = response.filename;
        document.body.appendChild(link);
        link.click();
        document.body.removeChild(link);
        URL.revokeObjectURL(url);
      } catch (err) {
        captureException(err);
        toast({
          variant: "destructive",
          title: t("toast-export-participants-error"),
        });
      }
    });
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="ml-auto flex items-center gap-4">
        <Link href={`/dashboard/event/${eventId}/scanner`}>
          <Button size="sm" className="h-8">
            <ScanQrCode />
            {t("openQrCodeScanner")}
          </Button>
        </Link>
        <Button
          variant="outline"
          size="sm"
          className="h-8"
          disabled={isPending}
          onClick={onDownloadParticipantList}
        >
          <Download />
          {t("exportCSV")}
        </Button>
      </div>
      <div className="mt-2 relative flex flex-col gap-4 overflow-hidden rounded-lg border">
        <div className="w-full">
          <DataTableNew
            table={table}
            columns={columns}
            dndEnabled={false}
            nothingFn={() => (
              <div className="flex h-48 flex-col justify-center items-center gap-4">
                <Text className="text-center">{t("no-participants")}</Text>
              </div>
            )}
            onClickRow={(row) => {
              router.push(`/profile/${row.original}`);
            }}
          />
        </div>
      </div>
      <DataTablePagination
        table={table}
        pagination={{
          page: tablePagination.page,
          limit: tablePagination.limit,
          setPage: (page: number) => {
            setTablePagination((prev) => ({ ...prev, page }));
          },
          setLimit: (limit: number) => {
            setTablePagination((prev) => ({ ...prev, limit }));
          },
        }}
      />
      <ConfirmationDialog
        open={!!pendingDeleteUserId}
        onOpenChange={(open) => !open && setPendingDeleteUserId(null)}
        title={t("confirm-remove-participant-title")}
        description={t("confirm-remove-participant-description")}
        confirmText={t("confirm-remove-participant-confirm")}
        onConfirm={handleConfirmDelete}
      />
    </div>
  );
}
