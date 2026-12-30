"use client";

import Link from "next/link";
import {
  motion,
  useMotionValue,
  useReducedMotion,
  useSpring,
  useTransform,
} from "framer-motion";
import { useQRCode } from "next-qrcode";
import { useLocale, useTranslations } from "next-intl";
import { useMediaQuery } from "@/hooks/use-media-query";
import { cn } from "@/lib/tailwind";
import { formatEventDateInTimeZone } from "@/lib/event-time";
import { AspectRatio } from "@/components/shadcn/aspect-ratio";
import { Web3Image } from "@/components/widgets/images/web3-image";
import { GenerativeEventPoster } from "@/components/widgets/generative/generative-event-poster";
import Heading from "@/components/widgets/texts/heading";
import { SafeEventInfo } from "@/types/schemas";

type TicketCardProps = {
  eventId: string;
  event: SafeEventInfo;
  timezone: string;
  ticketInfo: {
    ticketSecret: string;
    userEmail: string;
  };
};

export function TicketCard({
  eventId,
  event,
  timezone,
  ticketInfo,
}: TicketCardProps) {
  const locale = useLocale();
  const tImages = useTranslations("images");
  const t = useTranslations("tickets");
  const { Canvas: QRCode } = useQRCode();

  const shouldReduceMotion = useReducedMotion();
  const isFineHoverPointer = useMediaQuery(
    "(hover: hover) and (pointer: fine)",
  );
  const enableTilt = !shouldReduceMotion && isFineHoverPointer;

  const pointerX = useMotionValue(0);
  const pointerY = useMotionValue(0);
  const rawRotateX = useTransform(pointerY, [-1, 1], [6, -6]);
  const rawRotateY = useTransform(pointerX, [-1, 1], [-6, 6]);
  const rotateX = useSpring(rawRotateX, {
    stiffness: 220,
    damping: 24,
    mass: 0.5,
  });
  const rotateY = useSpring(rawRotateY, {
    stiffness: 220,
    damping: 24,
    mass: 0.5,
  });

  const locationSummary =
    event.location?.address?.case === "geo"
      ? event.location.address.value.address
      : event.location?.address?.case === "custom"
        ? event.location.address.value.address
        : t("online-venue");

  return (
    <div className="card-3d">
      <motion.div
        style={enableTilt ? { rotateX, rotateY } : undefined}
        className={cn(
          "max-w-[540px] flex flex-col w-full mx-auto bg-card text-foreground border border-border rounded-2xl shadow-sm overflow-hidden",
        )}
        onPointerMove={(e) => {
          if (!enableTilt || e.pointerType !== "mouse") {
            return;
          }
          const rect = e.currentTarget.getBoundingClientRect();
          if (rect.width === 0 || rect.height === 0) {
            return;
          }
          const nx = Math.max(
            -1,
            Math.min(1, ((e.clientX - rect.left) / rect.width) * 2 - 1),
          );
          const ny = Math.max(
            -1,
            Math.min(1, ((e.clientY - rect.top) / rect.height) * 2 - 1),
          );
          pointerX.set(nx);
          pointerY.set(ny);
        }}
        onPointerLeave={() => {
          pointerX.set(0);
          pointerY.set(0);
        }}
      >
        <div className="relative w-full border-b border-border overflow-hidden">
          <AspectRatio ratio={16 / 9}>
            {event.imageUri ? (
              <Web3Image
                src={event.imageUri}
                sizes="(max-width: 768px) 100vw, 540px"
                fill
                alt={tImages("event")}
                className="w-full h-full object-cover"
              />
            ) : (
              <GenerativeEventPoster
                seed={eventId || event.title}
                label={event.title}
                className="w-full h-full"
              />
            )}
          </AspectRatio>
          <span className="absolute top-3 left-3 inline-flex items-center gap-1.5 rounded-full border border-border bg-background/90 backdrop-blur-sm px-2.5 py-1 font-mono text-xs text-foreground">
            <span
              aria-hidden="true"
              className="h-1.5 w-1.5 rounded-full bg-[#E8451C]"
            />
            {t("pass-label")}
          </span>
        </div>

        <div className="flex flex-col gap-3 px-6 py-5">
          <Heading level={2} size="xl" className="font-semibold tracking-tight">
            {event.title}
          </Heading>
          <p className="font-mono text-xs text-muted-foreground">
            {formatEventDateInTimeZone(
              event.startDate,
              timezone,
              "PPp",
              locale,
            )}{" "}
            · {timezone}
          </p>
          {locationSummary && (
            <div className="flex items-baseline gap-2">
              <span className="font-mono text-xs uppercase tracking-wider text-muted-foreground">
                {t("venue-label")}
              </span>
              <span className="text-sm text-foreground truncate">
                {locationSummary}
              </span>
            </div>
          )}
        </div>

        {/* Perforated ticket tear line */}
        <div className="relative flex items-center px-6">
          <span
            aria-hidden="true"
            className="absolute -left-2.5 h-5 w-5 rounded-full bg-background border border-border"
          />
          <div className="w-full border-t border-dashed border-border" />
          <span
            aria-hidden="true"
            className="absolute -right-2.5 h-5 w-5 rounded-full bg-background border border-border"
          />
        </div>

        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-6 px-6 py-6">
          <div className="flex flex-col gap-3 min-w-0">
            <div className="flex flex-col gap-0.5">
              <span className="font-mono text-xs uppercase tracking-wider text-muted-foreground">
                {t("holder-label")}
              </span>
              <span className="font-mono text-xs text-foreground break-all">
                {ticketInfo.userEmail}
              </span>
            </div>
            <Link
              href={`/event/${eventId}`}
              className="text-sm font-medium text-foreground underline underline-offset-4 hover:text-[var(--vermilion-text)] w-fit"
            >
              {t("see-event-details")}
            </Link>
            <span className="font-mono text-xs uppercase tracking-wider text-muted-foreground">
              {t("scan-hint")}
            </span>
          </div>

          <div
            role="img"
            aria-label={t("qr-code-aria-label", { title: event.title })}
            className="shrink-0 self-center sm:self-auto rounded-xl border border-border bg-white p-2.5 shadow-sm qrcode"
          >
            <QRCode
              text={ticketInfo.ticketSecret}
              options={{
                errorCorrectionLevel: "M",
                margin: 2,
                scale: 5,
                width: 124,
                color: {
                  dark: "#090A0C",
                  light: "#FFFFFF",
                },
              }}
            />
          </div>
        </div>
      </motion.div>
    </div>
  );
}
