"use client";

import { ImageProps } from "next/image";
import { AspectRatio } from "@/components/shadcn/aspect-ratio";
import { Web3Image } from "@/components/widgets/images/web3-image";
import { GenerativeEventPoster } from "@/components/widgets/generative/generative-event-poster";
import { cn } from "@/lib/tailwind";
import { Skeleton } from "@/components/shadcn/skeleton";

export const eventImageAspectRatio = [16, 9] as const;

export function EventImage(
  props: ImageProps & { seed?: string; posterLabel?: string },
) {
  const {
    className,
    src,
    alt,
    seed,
    posterLabel,
    priority,
    fetchPriority,
    ...imageProps
  } = props;
  const srcStr = typeof src === "string" ? src.trim() : "";
  const resolvedPosterLabel = posterLabel ?? alt;

  return (
    <AspectRatio
      ratio={eventImageAspectRatio[0] / eventImageAspectRatio[1]}
      className={cn("overflow-hidden rounded", className)}
    >
      {srcStr ? (
        <>
          <Web3Image
            src={srcStr}
            alt=""
            aria-hidden="true"
            {...imageProps}
            className="flex w-full rounded self-center object-cover blur"
          />
          <Web3Image
            src={srcStr}
            alt={alt}
            priority={priority}
            fetchPriority={fetchPriority}
            {...imageProps}
            className="flex w-full rounded self-center object-contain"
          />
        </>
      ) : (
        <GenerativeEventPoster
          seed={String(seed || posterLabel || alt || "zenao")}
          label={resolvedPosterLabel}
        />
      )}
    </AspectRatio>
  );
}

export function EventImageSkeleton(props: Pick<ImageProps, "className">) {
  const { className } = props;
  return (
    <AspectRatio
      ratio={eventImageAspectRatio[0] / eventImageAspectRatio[1]}
      className={className}
    >
      <Skeleton style={{ width: "100%", height: "100%" }} />
    </AspectRatio>
  );
}
