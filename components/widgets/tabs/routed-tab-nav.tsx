"use client";

import React from "react";
import Link from "next/link";
import { Lock } from "lucide-react";
import { cn } from "@/lib/tailwind";

export interface RoutedTabItem {
  value: string;
  href: string;
  label: React.ReactNode;
  scroll?: boolean;
  visible?: boolean;
  locked?: boolean;
}

interface RoutedTabNavProps {
  items: RoutedTabItem[];
  activeValue: string;
  ariaLabel?: string;
  variant?: "default" | "segmented";
  className?: string;
  itemClassName?: string;
}

export default function RoutedTabNav({
  items,
  activeValue,
  ariaLabel = "Section navigation",
  variant = "default",
  className,
  itemClassName,
}: RoutedTabNavProps) {
  const isSegmented = variant === "segmented";

  return (
    <nav
      aria-label={ariaLabel}
      className={cn(
        isSegmented
          ? "inline-flex h-9 items-center justify-center rounded-lg bg-muted p-1 text-muted-foreground"
          : "flex w-full bg-transparent p-0 m-0 overflow-auto justify-start",
        className,
      )}
    >
      {items
        .filter((item) => item.visible !== false)
        .map((item) => {
          const isActive = item.value === activeValue;

          if (item.locked) {
            return (
              <span
                key={item.value}
                aria-disabled="true"
                data-state="locked"
                className={cn(
                  "inline-flex items-center justify-center whitespace-nowrap rounded-sm p-2 text-sm text-muted-foreground opacity-50 cursor-not-allowed select-none",
                  itemClassName,
                )}
              >
                <Lock className="mr-2 h-4 w-4" aria-hidden="true" />
                {item.label}
              </span>
            );
          }

          return (
            <Link
              key={item.value}
              href={item.href}
              scroll={item.scroll ?? false}
              aria-current={isActive ? "page" : undefined}
              data-state={isActive ? "active" : "inactive"}
              className={cn(
                isSegmented
                  ? "inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-md px-3 py-1 text-sm font-medium ring-offset-background transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 data-[state=active]:bg-background data-[state=active]:text-foreground data-[state=active]:shadow"
                  : "inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-sm p-2 text-sm text-muted-foreground ring-offset-background transition-all focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 hover:bg-secondary/80 data-[state=active]:font-semibold data-[state=active]:text-foreground",
                itemClassName,
              )}
            >
              {item.label}
            </Link>
          );
        })}
    </nav>
  );
}
