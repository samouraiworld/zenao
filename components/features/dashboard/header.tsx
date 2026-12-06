"use client";

import { Suspense, useEffect, useState } from "react";
import { ClerkLoaded, ClerkLoading, SignedIn } from "@clerk/nextjs";
import { UserAvatarSignedButton } from "../user/user";
import { UserMenu } from "../user/user-menu";
import { Separator } from "@/components/shadcn/separator";
import { SidebarTrigger } from "@/components/shadcn/sidebar";
import { ToggleThemeButton } from "@/components/widgets/buttons/toggle-theme-button";
import { LocaleSwitcher } from "@/components/layout/navigation/locale-switcher";
import QuickCreateMenu from "@/components/layout/navigation/header/quick-create-menu";
import { cn } from "@/lib/tailwind";
import { NavbarStyle } from "@/lib/preferences/preferences";
import { Skeleton } from "@/components/shadcn/skeleton";
import { useActiveAccount } from "@/components/providers/active-account-provider";

type DashboardHeaderProps = {
  readonly navbarStyle: NavbarStyle;
};

export default function DashboardHeader({ navbarStyle }: DashboardHeaderProps) {
  return (
    <header
      data-navbar-style={navbarStyle}
      className={cn(
        "flex py-4 md:py-2 shrink-0 items-center gap-2 md:border-b transition-[width,height] ease-linear md:group-has-data-[collapsible=icon]/sidebar-wrapper:py-2",
        // Handle sticky navbar style with conditional classes so blur, background, z-index, and rounded corners remain consistent across all SidebarVariant layouts.
        "data-[navbar-style=sticky]:bg-background/50 data-[navbar-style=sticky]:sticky data-[navbar-style=sticky]:top-0 data-[navbar-style=sticky]:z-50 data-[navbar-style=sticky]:overflow-hidden data-[navbar-style=sticky]:rounded-t-[inherit] data-[navbar-style=sticky]:backdrop-blur-md",
      )}
    >
      <div className="flex w-full items-center justify-between px-4 lg:px-4">
        <div className="flex items-center gap-1 lg:gap-2">
          <SidebarTrigger />
          <Separator
            orientation="vertical"
            className="mx-2 data-[orientation=vertical]:h-4"
          />
        </div>
        <div className="flex items-center gap-4">
          <QuickCreateMenu />
          <LocaleSwitcher />
          <ToggleThemeButton />
          <Suspense fallback={<Skeleton className="h-8 w-8 rounded-full" />}>
            <DashboardUserMenu />
          </Suspense>
        </div>
      </div>
    </header>
  );
}

function DashboardUserMenu() {
  const { activeAccount } = useActiveAccount();
  const [mounted, setMounted] = useState(false);

  useEffect(() => {
    setMounted(true);
  }, []);

  if (!mounted) {
    return <Skeleton className="h-8 w-8 rounded-full" />;
  }

  return (
    <>
      <ClerkLoading>
        <Skeleton className="h-8 w-8 rounded-full" />
      </ClerkLoading>
      <ClerkLoaded>
        <SignedIn>
          <UserMenu variant="dashboard">
            <UserAvatarSignedButton userId={activeAccount?.id} />
          </UserMenu>
        </SignedIn>
      </ClerkLoaded>
    </>
  );
}
