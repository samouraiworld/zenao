"use client";

import { cn } from "@/lib/tailwind";

export function Gauge({
  percent,
  className,
}: {
  percent: number;
  className?: string;
}) {
  const clampedPercent = Math.max(0, Math.min(100, percent));

  return (
    <div className={cn("flex w-full h-10 rounded-lg", className)}>
      <div
        className="rounded-lg h-full bg-vermilion/30"
        style={{ width: `${clampedPercent}%` }}
      />
    </div>
  );
}
