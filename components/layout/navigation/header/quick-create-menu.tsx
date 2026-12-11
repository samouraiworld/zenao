"use client";

import { Calendar, PlusIcon, Users } from "lucide-react";
import Link from "next/link";
import { useTranslations } from "next-intl";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/shadcn/dropdown-menu";
import { Button } from "@/components/shadcn/button";

export default function QuickCreateMenu() {
  const t = useTranslations("components.widgets.quick-create-menu");
  const tA11y = useTranslations("a11y");

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="outline"
          size="icon"
          aria-label={tA11y("quick-menu")}
          className="border-border text-foreground hover:bg-accent hover:text-accent-foreground"
        >
          <PlusIcon className="h-[1.2rem] w-[1.2rem] rotate-0 scale-100 transition-all" />
          <span className="sr-only">Create</span>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <Link href="/dashboard/event/create">
          <DropdownMenuItem>
            <div className="flex">
              <Calendar className="mr-2 h-5 w-5" />
              <span className="mr-2">{t("create-event")}</span>
            </div>
          </DropdownMenuItem>
        </Link>
        <Link href="/dashboard/community/create">
          <DropdownMenuItem asChild>
            <div className="flex">
              <Users className="h-5 w-5" />
              <span className="mr-2">{t("create-community")}</span>
            </div>
          </DropdownMenuItem>
        </Link>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
