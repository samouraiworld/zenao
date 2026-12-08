import type { Event } from "@sentry/nextjs";

// A header is dropped when its name, lower-cased with "-" turned into "_",
// contains one of these fragments. This covers cookie, set-cookie,
// authorization, proxy-authorization, the Clerk headers that the middleware
// forwards to route handlers (x-clerk-auth-token holds the session JWT,
// x-clerk-auth-signature its HMAC, x-clerk-request-data encrypted keys) and
// platform tokens such as x-vercel-oidc-token. Non-secret diagnostics such as
// x-clerk-auth-status and x-clerk-auth-reason are kept.
const SENSITIVE_HEADER_FRAGMENTS = [
  "api_key",
  "apikey",
  "authorization",
  "clerk_request_data",
  "cookie",
  "jwt",
  "oidc",
  "secret",
  "session",
  "signature",
  "token",
];

// Sentry copies headers into span attributes named
// `http.<request|response>.header.<name>[.<cookie name>]`, with "-" in the
// header name turned into "_". The whole rest of the key is checked, because a
// header name may itself contain dots.
const HEADER_ATTRIBUTE = /^http\.(?:request|response)\.header\.(.+)$/;

function isSensitiveHeader(name: string): boolean {
  const normalized = name.toLowerCase().replace(/-/g, "_");
  return SENSITIVE_HEADER_FRAGMENTS.some((fragment) =>
    normalized.includes(fragment),
  );
}

function scrubHeaderAttributes(data: Record<string, unknown> | undefined) {
  if (!data) {
    return;
  }
  for (const key of Object.keys(data)) {
    const match = HEADER_ATTRIBUTE.exec(key.toLowerCase());
    if (match && isSensitiveHeader(match[1])) {
      delete data[key];
    }
  }
}

// Removes request cookies and credential-bearing headers from a Sentry event
// before it leaves the process: from `event.request`, and from the header
// attributes of the trace context and spans that transactions carry. Shared by
// the client, server and edge configs for both `beforeSend` and
// `beforeSendTransaction`.
export function scrubRequestData<T extends Event>(event: T): T {
  const request = event.request;
  if (request) {
    delete request.cookies;

    if (request.headers) {
      for (const name of Object.keys(request.headers)) {
        if (isSensitiveHeader(name)) {
          delete request.headers[name];
        }
      }
    }
  }

  scrubHeaderAttributes(event.contexts?.trace?.data);
  for (const span of event.spans ?? []) {
    scrubHeaderAttributes(span.data);
  }

  return event;
}
