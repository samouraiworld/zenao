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
const URL_HEADER_NAMES = new Set([
  "referer",
  "referrer",
  "x_original_url",
  "x_rewrite_url",
]);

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
    if (!match) {
      continue;
    }
    if (isSensitiveHeader(match[1])) {
      delete data[key];
    } else if (
      URL_HEADER_NAMES.has(match[1].replace(/-/g, "_")) &&
      typeof data[key] === "string"
    ) {
      data[key] = scrubRequestUrl(data[key]);
    }
  }
}

const SENSITIVE_QUERY_PARAM_FRAGMENTS = [
  "__clerk_handshake",
  "__clerk_db_jwt",
  "__clerk_ticket",
  "token",
  "secret",
  "password",
  "apikey",
  "api_key",
  "jwt",
  "session",
];

function isSensitiveQueryParam(key: string): boolean {
  const normalized = key.toLowerCase().replace(/-/g, "_");
  return (
    normalized === "code" ||
    SENSITIVE_QUERY_PARAM_FRAGMENTS.some((fragment) =>
      normalized.includes(fragment),
    )
  );
}

const URL_ATTRIBUTE_KEYS = new Set([
  "url.full",
  "http.url",
  "http.target",
  "url",
  "from",
  "to",
]);

const QUERY_ATTRIBUTE_KEYS = new Set(["url.query", "http.query"]);

function scrubUrlAttributes(data: Record<string, unknown> | undefined) {
  if (!data) {
    return;
  }
  for (const key of Object.keys(data)) {
    const val = data[key];
    if (typeof val !== "string") {
      continue;
    }
    const lowerKey = key.toLowerCase();
    if (URL_ATTRIBUTE_KEYS.has(lowerKey)) {
      data[key] = scrubRequestUrl(val);
    } else if (QUERY_ATTRIBUTE_KEYS.has(lowerKey)) {
      data[key] = scrubQueryStringValue(val);
    }
  }
}

function scrubQueryStringValue(rawQuery: string): string {
  const hasLeadingQuestionMark = rawQuery.startsWith("?");
  const params = new URLSearchParams(
    hasLeadingQuestionMark ? rawQuery.slice(1) : rawQuery,
  );
  let changed = false;
  for (const key of Array.from(params.keys())) {
    if (isSensitiveQueryParam(key)) {
      params.set(key, "[Filtered]");
      changed = true;
    }
  }
  if (!changed) {
    return rawQuery;
  }
  const serialized = params.toString();
  return hasLeadingQuestionMark ? `?${serialized}` : serialized;
}

function scrubRequestUrl(rawUrl: string): string {
  const qIndex = rawUrl.indexOf("?");
  if (qIndex === -1) {
    return rawUrl;
  }
  const hashIndex = rawUrl.indexOf("#", qIndex);
  const queryPart =
    hashIndex === -1
      ? rawUrl.slice(qIndex + 1)
      : rawUrl.slice(qIndex + 1, hashIndex);
  const hashPart = hashIndex === -1 ? "" : rawUrl.slice(hashIndex);
  return `${rawUrl.slice(0, qIndex + 1)}${scrubQueryStringValue(queryPart)}${hashPart}`;
}

type SentryQueryParams = NonNullable<Event["request"]>["query_string"];

function scrubQueryObject(query: SentryQueryParams): SentryQueryParams {
  if (typeof query === "string") {
    return scrubQueryStringValue(query);
  }
  if (Array.isArray(query)) {
    return query.map((entry) => {
      if (Array.isArray(entry) && entry.length >= 2) {
        const key = String(entry[0]);
        return isSensitiveQueryParam(key)
          ? [key, "[Filtered]"]
          : [key, String(entry[1])];
      }
      return entry;
    }) as [string, string][];
  }
  if (query && typeof query === "object") {
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(query)) {
      out[k] = isSensitiveQueryParam(k) ? "[Filtered]" : String(v);
    }
    return out;
  }
  return undefined;
}

// Removes request cookies, credential-bearing headers, sensitive query params,
// and raw request bodies from a Sentry event before it leaves the process:
// from `event.request`, breadcrumbs, `transaction`, and trace/span attributes.
// Shared by the client, server and edge configs for both `beforeSend` and
// `beforeSendTransaction`.
export function scrubRequestData<T extends Event>(event: T): T {
  const request = event.request;
  if (request) {
    delete request.cookies;
    delete request.data;

    if (typeof request.url === "string") {
      request.url = scrubRequestUrl(request.url);
    }
    if (request.query_string !== undefined) {
      request.query_string = scrubQueryObject(request.query_string);
    }

    if (request.headers) {
      for (const name of Object.keys(request.headers)) {
        if (isSensitiveHeader(name)) {
          delete request.headers[name];
        } else if (
          URL_HEADER_NAMES.has(name.toLowerCase().replace(/-/g, "_")) &&
          typeof request.headers[name] === "string"
        ) {
          request.headers[name] = scrubRequestUrl(request.headers[name]);
        }
      }
    }
  }

  scrubHeaderAttributes(event.contexts?.trace?.data);
  scrubUrlAttributes(event.contexts?.trace?.data);
  for (const span of event.spans ?? []) {
    scrubHeaderAttributes(span.data);
    scrubUrlAttributes(span.data);
  }
  for (const breadcrumb of event.breadcrumbs ?? []) {
    if (breadcrumb.data) {
      scrubHeaderAttributes(breadcrumb.data);
      scrubUrlAttributes(breadcrumb.data);
    }
  }
  if (
    typeof event.transaction === "string" &&
    event.transaction.includes("?")
  ) {
    event.transaction = scrubRequestUrl(event.transaction);
  }

  return event;
}
