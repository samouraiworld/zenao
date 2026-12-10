"use client";

import { useState } from "react";
import { Check, Share2 } from "lucide-react";
import { useTranslations } from "next-intl";
import { Button } from "@/components/shadcn/button";
import { useToast } from "@/hooks/use-toast";

export function EventShareButton() {
  const t = useTranslations("event");
  const { toast } = useToast();
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(window.location.href);
      setCopied(true);
      toast({ title: t("link-copied") });
      setTimeout(() => setCopied(false), 2000);
    } catch {
      toast({
        variant: "destructive",
        title: t("link-copied"),
      });
    }
  };

  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={handleCopy}
      aria-label={t("share-link")}
      className="shrink-0 rounded-full gap-1.5 border-border/80 bg-card/80 backdrop-blur-sm"
    >
      {copied ? (
        <Check className="h-3.5 w-3.5 text-main" />
      ) : (
        <Share2 className="h-3.5 w-3.5" />
      )}
      <span className="hidden sm:inline text-xs font-medium">
        {copied ? t("link-copied") : t("share-link")}
      </span>
    </Button>
  );
}
