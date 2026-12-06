"use client";

import React from "react";
import Image, { ImageProps } from "next/image";
import { web2URL } from "@/lib/uris";
import { isAllowedOptimizedImageSrc } from "@/lib/image-allowlist";
import { cn } from "@/lib/tailwind";

export const Web3Image = React.forwardRef<
  HTMLImageElement,
  Omit<ImageProps, "loader">
>(({ alt, src, className, unoptimized, ...props }, ref) => {
  const resolvedSrc =
    typeof src === "string" && src.startsWith("ipfs://") ? web2URL(src) : src;
  const shouldBypassOptimizer =
    unoptimized ??
    (typeof resolvedSrc === "string" &&
      !isAllowedOptimizedImageSrc(resolvedSrc));

  return (
    <Image
      ref={ref}
      src={resolvedSrc}
      alt={alt}
      unoptimized={shouldBypassOptimizer}
      className={cn("bg-primary/10", className)}
      {...props}
    />
  );
});

Web3Image.displayName = "Web3Image";
