"use client";

import { useEffect, useRef, useState } from "react";
import { Check, Share2 } from "lucide-react";
import { useTranslations } from "next-intl";
import { Button } from "@/components/shadcn/button";
import { useToast } from "@/hooks/use-toast";

function copyWithExecCommand(text: string): boolean {
  const textarea = document.createElement("textarea");
  textarea.value = text;
  textarea.setAttribute("readonly", "");
  textarea.style.position = "fixed";
  textarea.style.left = "-9999px";
  textarea.style.top = "0";
  textarea.style.opacity = "0";
  document.body.appendChild(textarea);

  try {
    textarea.focus();
    textarea.select();
    textarea.setSelectionRange(0, text.length);
    return document.execCommand("copy");
  } catch {
    return false;
  } finally {
    document.body.removeChild(textarea);
  }
}

export function EventShareButton() {
  const t = useTranslations("event");
  const { toast } = useToast();
  const [copied, setCopied] = useState(false);
  const resetTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (resetTimerRef.current !== null) {
        clearTimeout(resetTimerRef.current);
      }
    };
  }, []);

  const handleCopy = async () => {
    const url = window.location.href;
    let didCopy = false;

    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(url);
        didCopy = true;
      } catch {
        didCopy = copyWithExecCommand(url);
      }
    } else {
      didCopy = copyWithExecCommand(url);
    }

    if (!didCopy) {
      toast({
        variant: "destructive",
        title: t("copy-failed"),
      });
      return;
    }

    setCopied(true);
    toast({ title: t("link-copied") });
    if (resetTimerRef.current !== null) {
      clearTimeout(resetTimerRef.current);
    }
    resetTimerRef.current = setTimeout(() => {
      setCopied(false);
      resetTimerRef.current = null;
    }, 2000);
  };

  const label = copied ? t("link-copied") : t("share-link");

  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={handleCopy}
      aria-label={label}
      className="shrink-0 rounded-full gap-1.5 border-border/80 bg-card/80 backdrop-blur-sm"
    >
      {copied ? (
        <Check className="h-3.5 w-3.5 text-amber-700 dark:text-amber-400" />
      ) : (
        <Share2 className="h-3.5 w-3.5" />
      )}
      <span className="hidden sm:inline text-xs font-medium">{label}</span>
    </Button>
  );
}
