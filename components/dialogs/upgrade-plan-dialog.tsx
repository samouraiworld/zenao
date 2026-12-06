"use client";

import { useTranslations } from "next-intl";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "../shadcn/dialog";
import {
  Drawer,
  DrawerContent,
  DrawerDescription,
  DrawerHeader,
  DrawerTitle,
} from "../shadcn/drawer";
import UpgradePlan from "@/components/features/dashboard/upgrade-plan";
import { useMediaQuery } from "@/hooks/use-media-query";

type UpgradePlanDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  currentPlan: string;
};

export function UpgradePlanDialog({
  open,
  onOpenChange,
  currentPlan,
}: UpgradePlanDialogProps) {
  const isDesktop = useMediaQuery("(min-width: 768px)");
  const t = useTranslations("dashboard.upgradePlan");

  const content = <UpgradePlan currentPlan={currentPlan} />;

  if (isDesktop) {
    return (
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("dialog-title")}</DialogTitle>
            <DialogDescription>{t("dialog-subtitle")}</DialogDescription>
          </DialogHeader>
          {content}
        </DialogContent>
      </Dialog>
    );
  }

  return (
    <Drawer open={open} onOpenChange={onOpenChange}>
      <DrawerContent className="pb-6">
        <DrawerHeader className="text-left">
          <DrawerTitle>{t("dialog-title")}</DrawerTitle>
          <DrawerDescription>{t("dialog-subtitle")}</DrawerDescription>
        </DrawerHeader>
        <div className="px-4">{content}</div>
      </DrawerContent>
    </Drawer>
  );
}
