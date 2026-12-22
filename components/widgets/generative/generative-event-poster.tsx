import React from "react";
import { getPosterSpec } from "@/lib/generative-poster";
import { cn } from "@/lib/tailwind";

interface GenerativeEventPosterProps {
  seed: string;
  label?: string;
  className?: string;
}

export function GenerativeEventPoster({
  seed,
  label,
  className,
}: GenerativeEventPosterProps) {
  const { palette, variant, code } = getPosterSpec(seed);

  return (
    <div
      role="img"
      aria-label={label || "Event poster"}
      className={cn(
        "relative h-full w-full overflow-hidden border border-border bg-secondary text-foreground select-none",
        className,
      )}
    >
      <svg
        viewBox="0 0 640 360"
        preserveAspectRatio="xMidYMid slice"
        className="h-full w-full block"
        aria-hidden="true"
      >
        <g stroke="currentColor" strokeOpacity="0.1" strokeWidth="1">
          <line x1="160" y1="0" x2="160" y2="360" />
          <line x1="320" y1="0" x2="320" y2="360" />
          <line x1="480" y1="0" x2="480" y2="360" />
          <line x1="0" y1="120" x2="640" y2="120" />
          <line x1="0" y1="240" x2="640" y2="240" />
        </g>

        {variant === 0 && (
          <>
            <circle
              cx="450"
              cy="180"
              r="116"
              fill="none"
              stroke={palette.accent}
              strokeWidth="4"
            />
            <circle cx="450" cy="180" r="44" fill={palette.accent} />
            <rect
              x="72"
              y="72"
              width="216"
              height="216"
              fill="none"
              stroke="currentColor"
              strokeOpacity="0.35"
              strokeWidth="1.5"
            />
            <line
              x1="72"
              y1="288"
              x2="288"
              y2="72"
              stroke={palette.secondaryAccent}
              strokeWidth="2.5"
            />
          </>
        )}

        {variant === 1 && (
          <>
            <rect
              x="88"
              y="68"
              width="160"
              height="224"
              fill={palette.accent}
            />
            <rect
              x="284"
              y="68"
              width="268"
              height="224"
              fill="none"
              stroke="currentColor"
              strokeOpacity="0.35"
              strokeWidth="1.5"
            />
            <circle
              cx="418"
              cy="180"
              r="76"
              fill="none"
              stroke={palette.secondaryAccent}
              strokeWidth="3.5"
            />
            <line
              x1="284"
              y1="180"
              x2="552"
              y2="180"
              stroke="currentColor"
              strokeOpacity="0.25"
              strokeWidth="1"
            />
          </>
        )}

        {variant === 2 && (
          <>
            <line
              x1="0"
              y1="300"
              x2="640"
              y2="60"
              stroke={palette.accent}
              strokeWidth="4"
            />
            <circle
              cx="210"
              cy="180"
              r="96"
              fill="none"
              stroke="currentColor"
              strokeOpacity="0.35"
              strokeWidth="1.5"
            />
            <rect
              x="396"
              y="96"
              width="148"
              height="148"
              fill="none"
              stroke={palette.secondaryAccent}
              strokeWidth="3"
            />
            <circle cx="470" cy="170" r="18" fill={palette.accent} />
          </>
        )}
      </svg>

      <div className="pointer-events-none absolute inset-x-4 bottom-3 flex items-center justify-between font-mono text-xs uppercase tracking-widest text-muted-foreground">
        <span>{code}</span>
        {label ? <span className="truncate max-w-[70%]">{label}</span> : null}
      </div>
    </div>
  );
}
