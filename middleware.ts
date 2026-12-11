import { NextFetchEvent, NextRequest, NextResponse } from "next/server";
import { clerkMiddleware } from "@clerk/nextjs/server";

const handleClerk = clerkMiddleware();

export default function middleware(req: NextRequest, event: NextFetchEvent) {
  if (/^\/blog(?:\/|$)/.test(req.nextUrl.pathname)) {
    return NextResponse.next();
  }

  return handleClerk(req, event);
}

export const config = {
  matcher: [
    // Skip Next.js internals, the Sentry monitoring tunnel and all static
    // files, unless found in search params
    "/((?!_next|monitoring-tunnel|[^?]*\\.(?:html?|css|js(?!on)|jpe?g|webp|png|gif|svg|ttf|woff2?|ico|csv|docx?|xlsx?|zip|webmanifest)).*)",
    // Always run for API routes
    "/(api|trpc)(.*)",
  ],
};
