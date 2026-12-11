import React from "react";
import { getPosterSpec } from "@/lib/generative-poster";
import { cn } from "@/lib/tailwind";

interface GenerativeCommunityBannerProps {
  seed: string;
  label?: string;
  className?: string;
}

export function GenerativeCommunityBanner({
  seed,
  label,
  className,
}: GenerativeCommunityBannerProps) {
  const { palette, variant, code } = getPosterSpec(seed);

  return (
    <div
      role="img"
      aria-label={label || "Banner"}
      className={cn(
        "relative h-full w-full overflow-hidden rounded border border-border bg-secondary text-foreground select-none",
        className,
      )}
    >
      <svg
        viewBox="0 0 1200 300"
        preserveAspectRatio="xMidYMid slice"
        className="h-full w-full block"
        aria-hidden="true"
      >
        <g stroke="currentColor" strokeOpacity="0.1" strokeWidth="1">
          <line x1="200" y1="0" x2="200" y2="300" />
          <line x1="400" y1="0" x2="400" y2="300" />
          <line x1="600" y1="0" x2="600" y2="300" />
          <line x1="800" y1="0" x2="800" y2="300" />
          <line x1="1000" y1="0" x2="1000" y2="300" />
          <line x1="0" y1="150" x2="1200" y2="150" />
        </g>

        {variant === 0 && (
          <>
            <circle
              cx="940"
              cy="150"
              r="98"
              fill="none"
              stroke={palette.accent}
              strokeWidth="4"
            />
            <circle cx="940" cy="150" r="28" fill={palette.accent} />
            <line
              x1="120"
              y1="230"
              x2="760"
              y2="70"
              stroke={palette.secondaryAccent}
              strokeWidth="2.5"
            />
          </>
        )}

        {variant === 1 && (
          <>
            <rect
              x="860"
              y="54"
              width="192"
              height="192"
              fill="none"
              stroke={palette.accent}
              strokeWidth="3.5"
            />
            <rect
              x="932"
              y="126"
              width="48"
              height="48"
              fill={palette.accent}
            />
            <line
              x1="140"
              y1="150"
              x2="860"
              y2="150"
              stroke={palette.secondaryAccent}
              strokeWidth="2"
            />
          </>
        )}

        {variant === 2 && (
          <>
            <line
              x1="0"
              y1="260"
              x2="1200"
              y2="40"
              stroke={palette.accent}
              strokeWidth="4"
            />
            <circle
              cx="840"
              cy="150"
              r="76"
              fill="none"
              stroke={palette.secondaryAccent}
              strokeWidth="3"
            />
          </>
        )}
      </svg>

      <div className="pointer-events-none absolute right-4 top-3 font-mono text-xs uppercase tracking-widest text-muted-foreground">
        {code}
      </div>
    </div>
  );
}
