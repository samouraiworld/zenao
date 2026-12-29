/* eslint-disable local/kebab-case-filename */

import { withSentryConfig } from "@sentry/nextjs";
import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";
import { getGatewayHostname } from "./lib/image-allowlist";
import packageJson from "./package.json";

const withNextIntl = createNextIntlPlugin("./app/i18n/request.ts");
const gatewayHostname = getGatewayHostname();
const isDevelopment = process.env.NODE_ENV === "development";

// Public IPFS gateway that serves ipfs:// URIs (see lib/uris.ts).
const ipfsGateway = new URL(
  process.env.NEXT_PUBLIC_IPFS_GATEWAY_URL || "https://ipfs.samourai.live",
);

const nextConfig: NextConfig = {
  env: {
    NEXT_APP_VERSION: packageJson.version,
    NEXT_PUBLIC_STRIPE_DASHBOARD_URL:
      process.env.NEXT_PUBLIC_STRIPE_DASHBOARD_URL ||
      "https://dashboard.stripe.com",
  },
  /* config options here */
  images: {
    remotePatterns: [
      {
        protocol: "https",
        hostname: "zenao.io",
      },
      {
        protocol: "https",
        hostname: "*.zenao.io",
      },
      {
        protocol: "https",
        hostname: "upload.wikimedia.org",
      },
      {
        protocol: "https",
        hostname: "img.clerk.com",
      },
      {
        // Kura IPFS gateway, the production file store. Other Kura accounts
        // share the host: only /ipfs/ paths, which Zenao URIs use.
        protocol: "https",
        hostname: "ipfs.samourai.live",
        pathname: "/ipfs/**",
      },
      ...(ipfsGateway.protocol === "https:" &&
      ipfsGateway.hostname !== "zenao.io" &&
      !ipfsGateway.hostname.endsWith(".zenao.io")
        ? [
            {
              protocol: "https" as const,
              hostname: ipfsGateway.hostname,
              port: ipfsGateway.port,
              pathname: "/ipfs/**",
            },
          ]
        : gatewayHostname &&
            gatewayHostname !== "zenao.io" &&
            !gatewayHostname.endsWith(".zenao.io")
          ? [
              {
                protocol: "https" as const,
                hostname: gatewayHostname,
              },
            ]
          : []),
      // Local development only
      ...(isDevelopment
        ? [
            {
              protocol: "http" as const,
              hostname: "localhost",
            },
            {
              protocol: "http" as const,
              hostname: "127.0.0.1",
            },
            ...(ipfsGateway.protocol === "http:"
              ? [
                  {
                    protocol: "http" as const,
                    hostname: ipfsGateway.hostname,
                    port: ipfsGateway.port,
                  },
                ]
              : []),
          ]
        : []),
    ],
  },
  experimental: {
    serverComponentsHmrCache: false, // defaults to true
  },
  async rewrites() {
    return [
      {
        source: "/tickets",
        destination: "/tickets/upcoming",
      },
      {
        source: "/community/:id",
        destination: "/community/:id/chat",
      },
      {
        source: "/profile/:userId",
        destination: "/profile/:userId/events",
      },
    ];
  },
  async headers() {
    // Build CSP directives — permissive enough for all integrations
    // (Clerk, Sentry, IPFS gateway, Stripe, Plausible, Leaflet) while blocking XSS vectors
    // Dynamically include backend endpoint so CSP works across all environments
    const backendEndpoint =
      process.env.NEXT_PUBLIC_ZENAO_BACKEND_ENDPOINT || "http://localhost:4242";
    const backendCspOrigin = backendEndpoint
      ? (() => {
          try {
            return new URL(backendEndpoint).origin;
          } catch {
            return "";
          }
        })()
      : "";

    const cspDirectives = [
      "default-src 'self'",
      `script-src 'self' 'unsafe-inline'${isDevelopment ? " 'unsafe-eval'" : ""} https://js.stripe.com https://*.clerk.accounts.dev https://clerk.zenao.io https://challenges.cloudflare.com https://plausible.io`,
      "style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
      "img-src 'self' data: blob: https: http:",
      "font-src 'self' https://fonts.gstatic.com",
      `connect-src 'self'${backendCspOrigin ? ` ${backendCspOrigin}` : ""} https://*.clerk.accounts.dev https://clerk.zenao.io https://*.clerk.com https://*.sentry.io https://*.ingest.sentry.io https://sentry.samourai.pro ${ipfsGateway.origin} https://api.stripe.com https://plausible.io wss://*.clerk.accounts.dev wss://clerk.zenao.io https://tile.openstreetmap.org https://nominatim.openstreetmap.org`,
      "frame-src 'self' https://js.stripe.com https://*.clerk.accounts.dev https://challenges.cloudflare.com https://www.youtube.com https://www.youtube-nocookie.com https://player.vimeo.com",
      "worker-src 'self' blob:",
      `media-src 'self' blob: ${ipfsGateway.origin}`,
      "object-src 'none'",
      "base-uri 'self'",
      "form-action 'self'",
      "frame-ancestors 'none'",
    ].join("; ");

    return [
      {
        source: "/_next/image",
        headers: [
          {
            key: "Content-Disposition",
            value: "inline",
          },
        ],
      },
      {
        source: "/(.*)",
        headers: [
          {
            key: "X-Content-Type-Options",
            value: "nosniff",
          },
          {
            key: "X-Frame-Options",
            value: "DENY",
          },
          {
            key: "Referrer-Policy",
            value: "strict-origin-when-cross-origin",
          },
          {
            key: "Content-Security-Policy",
            value: cspDirectives,
          },
          {
            key: "Strict-Transport-Security",
            value: "max-age=31536000; includeSubDomains; preload",
          },
          {
            key: "Permissions-Policy",
            value:
              "camera=(self), microphone=(), geolocation=(self), payment=(self)",
          },
        ],
      },
    ];
  },
};

export default withSentryConfig(withNextIntl(nextConfig), {
  // For all available options, see:
  // https://www.npmjs.com/package/@sentry/webpack-plugin#options

  org: process.env.SENTRY_ORG_SLUG ?? "sentry",
  project: process.env.SENTRY_PROJECT_SLUG ?? "zenao",
  sentryUrl: process.env.SENTRY_URL,

  // Only print logs for uploading source maps in CI
  silent: !process.env.CI,

  // For all available options, see:
  // https://docs.sentry.io/platforms/javascript/guides/nextjs/manual-setup/

  // Upload a larger set of source maps for prettier stack traces (increases build time)
  widenClientFileUpload: true,

  // Route browser requests to Sentry through a Next.js rewrite to circumvent ad-blockers
  tunnelRoute: "/monitoring-tunnel",

  sourcemaps: {
    deleteSourcemapsAfterUpload: true,
    disable: (process.env.NEXT_PUBLIC_ENV ?? "development") === "development",
  },
  bundleSizeOptimizations: {
    excludeReplayIframe: true,
    excludeReplayWorker: true,
    excludeDebugStatements: true,
    excludeReplayShadowDom: true,
  },
  webpack: {
    treeshake: { removeDebugLogging: true },
    automaticVercelMonitors: true,
  },
});
