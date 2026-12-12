"use client";

import { useEffect } from "react";
import { ClerkProvider } from "@clerk/nextjs";
import { NuqsAdapter } from "nuqs/adapters/next/app";
import PlausibleProvider from "next-plausible";
import { ThemeProvider } from "next-themes";
import NextTopLoader from "nextjs-toploader";
import { Plus_Jakarta_Sans, IBM_Plex_Mono } from "next/font/google";
import { NextIntlClientProvider, useTranslations } from "next-intl";
import "./globals.css";
import enMessages from "@/app/i18n/messages/en.json";
import PwaStateProvider from "@/components/providers/pwa-state-provider";
import ActiveAccountProvider from "@/components/providers/active-account-provider";
import QueryProviders from "@/components/providers/query-providers";
import { TooltipProvider } from "@/components/shadcn/tooltip";
import { Header } from "@/components/layout/navigation/header";
import { Footer } from "@/components/layout/navigation/footer";
import PwaBottomBar from "@/components/layout/navigation/pwa-bottom-bar";
import { ScreenContainerCentered } from "@/components/layout/screen-container";
import { Button } from "@/components/shadcn/button";
import { captureException } from "@/lib/report";

const plusJakartaSans = Plus_Jakarta_Sans({
  variable: "--font-sans",
  subsets: ["latin"],
  weight: ["400", "500", "600", "700", "800"],
});

const ibmPlexMono = IBM_Plex_Mono({
  variable: "--font-mono",
  subsets: ["latin"],
  weight: ["400", "500", "600"],
});

export default function GlobalError({
  error,
}: {
  error: Error & { digest?: string };
}) {
  const contextNow = new Date();

  useEffect(() => {
    captureException(error);
  }, [error]);

  return (
    <html suppressHydrationWarning lang="en">
      <body
        suppressHydrationWarning
        className={`${plusJakartaSans.variable} ${ibmPlexMono.variable} font-sans antialiased`}
      >
        <ClerkProvider>
          <QueryProviders>
            <NuqsAdapter>
              <PlausibleProvider domain="zenao.io">
                <PwaStateProvider>
                  <ActiveAccountProvider>
                    <ThemeProvider
                      attribute="class"
                      defaultTheme="system"
                      enableSystem
                      disableTransitionOnChange
                    >
                      <TooltipProvider>
                        <NextIntlClientProvider
                          locale="en"
                          messages={enMessages}
                          now={contextNow}
                        >
                          <NextTopLoader showSpinner={false} color="#E8451C" />
                          <div className="standalone:bottom-bar-padding min-h-screen flex flex-col">
                            <Header />

                            <ScreenContainerCentered>
                              <MainErrorContent />
                            </ScreenContainerCentered>
                            <Footer />
                            <PwaBottomBar />
                          </div>
                        </NextIntlClientProvider>
                      </TooltipProvider>
                    </ThemeProvider>
                  </ActiveAccountProvider>
                </PwaStateProvider>
              </PlausibleProvider>
            </NuqsAdapter>
          </QueryProviders>
        </ClerkProvider>
      </body>
    </html>
  );
}

function MainErrorContent() {
  const t = useTranslations("error");

  return (
    <div className="flex-grow h-full flex items-center justify-center p-4">
      <div className="max-w-md w-full text-center">
        <h1 className="text-2xl font-bold mb-4">
          {t("oops-something-went-wrong")}
        </h1>
        <p className="mb-6">{t("unexpected-error-occurred")}</p>
        <Button onClick={() => window.location.reload()}>
          {t("refresh-page")}
        </Button>
      </div>
    </div>
  );
}
