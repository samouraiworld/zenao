import type { Event } from "@sentry/nextjs";

// Request headers that carry credentials. Compared lower-cased.
// `x-clerk-auth-token` holds the session JWT that the Clerk middleware forwards
// to route handlers; `x-clerk-auth-signature` is its HMAC.
const SENSITIVE_HEADERS = new Set([
  "authorization",
  "cookie",
  "set-cookie",
  "x-clerk-auth-signature",
  "x-clerk-auth-token",
]);

// Removes request cookies and credential-bearing headers from a Sentry event
// before it leaves the process. Shared by the client, server and edge configs
// for both `beforeSend` and `beforeSendTransaction`.
export function scrubRequestData<T extends Event>(event: T): T {
  const request = event.request;
  if (!request) {
    return event;
  }

  delete request.cookies;

  if (request.headers) {
    for (const name of Object.keys(request.headers)) {
      if (SENSITIVE_HEADERS.has(name.toLowerCase())) {
        delete request.headers[name];
      }
    }
  }

  return event;
}
