import { Table } from "@tanstack/react-table";
import {
  ChevronRight,
  ChevronLeft,
  ChevronsLeft,
  ChevronsRight,
} from "lucide-react";

import { useTranslations } from "next-intl";
import { Button } from "@/components/shadcn/button";
import { Label } from "@/components/shadcn/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/shadcn/select";

interface DataTablePaginationProps<TData> {
  table: Table<TData>;
  pagination?: {
    page: number;
    setPage: (page: number) => void;
    limit: number;
    setLimit: (limit: number) => void;
  };
  manuelPagination?: {
    isFetchingNext: boolean;
    isFetchingPrevious: boolean;
    hasNextPage: boolean;
    hasPreviousPage: boolean;
    fetchNextPage: () => void;
    fetchPreviousPage: () => void;
  };
}

export function DataTablePaginationSync<TData>({
  table,
  pagination,
}: DataTablePaginationProps<TData>) {
  const t = useTranslations("dashboard.data-table.pagination");

  return (
    <div className="flex items-center justify-between">
      <div className="flex w-full items-center gap-8 lg:w-fit">
        <div className="hidden items-center gap-2 lg:flex">
          <Label htmlFor="rows-per-page" className="text-sm font-medium">
            {t("rows-per-page")}
          </Label>
          <Select
            value={`${table.getState().pagination.pageSize}`}
            onValueChange={(value) => {
              const nextSize = Number(value);
              table.setPageSize(nextSize);
              table.setPageIndex(0);
              pagination?.setLimit(nextSize);
              pagination?.setPage(1);
            }}
          >
            <SelectTrigger className="w-20 text-sm" id="rows-per-page">
              <SelectValue placeholder={table.getState().pagination.pageSize} />
            </SelectTrigger>
            <SelectContent side="top">
              {[10, 20, 30, 40, 50].map((pageSize) => (
                <SelectItem key={pageSize} value={`${pageSize}`}>
                  {pageSize}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        {table.getPageCount() > 0 && (
          <div className="flex w-fit items-center justify-center text-sm font-medium">
            {t("page-of", {
              page: table.getState().pagination.pageIndex + 1,
              pages: table.getPageCount(),
            })}
          </div>
        )}
        <div className="ml-auto flex items-center gap-2 lg:ml-0">
          <Button
            variant="outline"
            className="hidden h-8 w-8 p-0 lg:flex"
            onClick={() => {
              table.setPageIndex(0);
              pagination?.setPage(1);
            }}
            disabled={!table.getCanPreviousPage()}
          >
            <span className="sr-only">{t("first-page")}</span>
            <ChevronsLeft />
          </Button>
          <Button
            variant="outline"
            className="size-8"
            size="icon"
            onClick={() => {
              const prevPageIndex = Math.max(
                table.getState().pagination.pageIndex - 1,
                0,
              );
              table.setPageIndex(prevPageIndex);
              pagination?.setPage(prevPageIndex + 1);
            }}
            disabled={!table.getCanPreviousPage()}
          >
            <span className="sr-only">{t("previous-page")}</span>
            <ChevronLeft />
          </Button>
          <Button
            variant="outline"
            className="size-8"
            size="icon"
            onClick={() => {
              const lastPageIndex = Math.max(table.getPageCount() - 1, 0);
              const nextPageIndex = Math.min(
                table.getState().pagination.pageIndex + 1,
                lastPageIndex,
              );
              table.setPageIndex(nextPageIndex);
              pagination?.setPage(nextPageIndex + 1);
            }}
            disabled={!table.getCanNextPage()}
          >
            <span className="sr-only">{t("next-page")}</span>
            <ChevronRight />
          </Button>
          <Button
            variant="outline"
            className="hidden size-8 lg:flex"
            size="icon"
            onClick={() => {
              const lastPageIndex = Math.max(table.getPageCount() - 1, 0);
              table.setPageIndex(lastPageIndex);
              pagination?.setPage(lastPageIndex + 1);
            }}
            disabled={!table.getCanNextPage()}
          >
            <span className="sr-only">{t("last-page")}</span>
            <ChevronsRight />
          </Button>
        </div>
      </div>
    </div>
  );
}

export function DataTablePagination<TData>({
  table,
  manuelPagination = undefined,
  pagination = undefined,
}: DataTablePaginationProps<TData>) {
  const t = useTranslations("dashboard.data-table.pagination");

  if (!manuelPagination) {
    return <DataTablePaginationSync table={table} pagination={pagination} />;
  }

  return (
    <div className="flex items-center justify-between mt-2">
      <div className="flex w-full items-center gap-8 lg:w-fit">
        <div className="ml-auto flex items-center gap-2 lg:ml-0">
          <Button
            variant="outline"
            className="size-8"
            size="icon"
            onClick={manuelPagination.fetchPreviousPage}
            disabled={
              !manuelPagination.hasPreviousPage ||
              manuelPagination.isFetchingPrevious
            }
          >
            <span className="sr-only">{t("previous-page")}</span>
            <ChevronLeft />
          </Button>
          <Button
            variant="outline"
            className="size-8"
            size="icon"
            onClick={manuelPagination.fetchNextPage}
            disabled={
              !manuelPagination.hasNextPage || manuelPagination.isFetchingNext
            }
          >
            <span className="sr-only">{t("next-page")}</span>
            <ChevronRight />
          </Button>
        </div>
      </div>
    </div>
  );
}
