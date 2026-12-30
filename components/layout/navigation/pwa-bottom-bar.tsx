"use client";

import { BoxesIcon, CompassIcon, FileText, Tickets } from "lucide-react";
import { useTranslations } from "next-intl";
import { usePathname } from "next/navigation";
import { useMemo } from "react";
import Link from "next/link";
import { SignedIn } from "@clerk/nextjs";
import { NavItem } from "./header";
import { usePwaContext } from "@/components/providers/pwa-state-provider";
import { cn } from "@/lib/tailwind";
import { isPublicDiscoveryEnabled } from "@/lib/features";

function PwaBottomBar() {
  const t = useTranslations("navigation");
  const pathname = usePathname();
  const { displayBottomBar } = usePwaContext();

  const navItems: NavItem[] = useMemo(
    () => [
      ...(isPublicDiscoveryEnabled
        ? [
            {
              key: "discover",
              to: "/discover",
              icon: CompassIcon,
              needsAuth: false,
              children: t("discover"),
            },
            {
              key: "communities",
              to: "/communities",
              icon: BoxesIcon,
              needsAuth: false,
              children: t("communities"),
            },
          ]
        : []),

      {
        key: "tickets",
        to: "/tickets",
        icon: Tickets,
        needsAuth: false,
        children: t("your-tickets"),
      },
      {
        key: "orders",
        to: "/orders",
        icon: FileText,
        needsAuth: true,
        children: t("orders"),
      },
    ],
    [t],
  );

  if (!displayBottomBar) {
    return null;
  }

  return (
    <div
      className={cn(
        "hidden standalone:flex w-full h-bottom-bar fixed bottom-0 left-0 right-0 z-[100] items-center justify-between bg-background/95 backdrop-blur-md border-t border-border px-6 sm:px-8 gap-2 pointer-events-auto md:hidden",
      )}
    >
      {navItems.map((item) => {
        if (item.needsAuth) {
          return (
            <SignedIn key={item.key}>
              <PwaNavLink item={item} pathname={pathname} />
            </SignedIn>
          );
        }
        return <PwaNavLink key={item.key} item={item} pathname={pathname} />;
      })}
    </div>
  );
}

const PwaNavLink = ({
  item,
  pathname,
}: {
  item: NavItem;
  pathname: string;
}) => {
  const isActive =
    pathname === item.to ||
    (typeof item.to === "string" && pathname.startsWith(`${item.to}/`));

  return (
    <Link href={item.to}>
      <div
        className={`flex flex-col gap-1 items-center font-mono text-xs transition-colors ${
          isActive
            ? "text-foreground font-medium"
            : "text-muted-foreground hover:text-foreground"
        }`}
      >
        <item.icon className="h-4 w-4" />
        <span className="text-inherit">{item.children}</span>
      </div>
    </Link>
  );
};

export default PwaBottomBar;
