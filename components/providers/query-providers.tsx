"use client";

import dynamic from "next/dynamic";
import { useAuth } from "@clerk/nextjs";
import { QueryClientProvider, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import type * as React from "react";
import { getQueryClient } from "@/lib/get-query-client";

const ReactQueryDevtools =
  process.env.NODE_ENV === "development"
    ? dynamic(
        () =>
          import("@tanstack/react-query-devtools").then(
            (mod) => mod.ReactQueryDevtools,
          ),
        { ssr: false },
      )
    : () => null;

function ClerkQueryCacheSync() {
  const { isLoaded, userId } = useAuth();
  const queryClient = useQueryClient();
  const previousUserIdRef = useRef<string | null | undefined>(undefined);

  useEffect(() => {
    if (!isLoaded) {
      return;
    }

    const currentUserId = userId ?? null;
    if (
      previousUserIdRef.current !== undefined &&
      previousUserIdRef.current !== currentUserId
    ) {
      queryClient.clear();
    }
    previousUserIdRef.current = currentUserId;
  }, [isLoaded, userId, queryClient]);

  return null;
}

export default function QueryProviders({
  children,
}: {
  children: React.ReactNode;
}) {
  const queryClient = getQueryClient();

  return (
    <QueryClientProvider client={queryClient}>
      <ClerkQueryCacheSync />
      {children}
      {process.env.NODE_ENV === "development" ? <ReactQueryDevtools /> : null}
    </QueryClientProvider>
  );
}
