// Kura IPFS gateway, the production file store. Written as a URL: the i18n
// check reads a bare "ipfs.<...>" string as a translation key.
const KURA_GATEWAY_HOSTNAME = new URL("https://ipfs.samourai.live").hostname;

const STATIC_ALLOWED_HOSTNAMES = new Set([
  "zenao.io",
  "upload.wikimedia.org",
  "img.clerk.com",
  KURA_GATEWAY_HOSTNAME,
]);

export function getGatewayHostname(
  gatewayValue = process.env.NEXT_PUBLIC_IPFS_GATEWAY_URL ||
    process.env.NEXT_PUBLIC_GATEWAY_URL,
): string | null {
  const trimmed = gatewayValue?.trim();
  if (!trimmed) {
    return null;
  }

  try {
    const withProtocol = trimmed.includes("://")
      ? trimmed
      : `https://${trimmed}`;
    const parsed = new URL(withProtocol);
    return parsed.hostname ? parsed.hostname.toLowerCase() : null;
  } catch {
    return null;
  }
}

export function isAllowedOptimizedImageSrc(src: string): boolean {
  if (!src) {
    return false;
  }
  if (src.startsWith("/")) {
    if (
      src.startsWith("//") ||
      src.includes("\\") ||
      /[\x00-\x1f\x7f]/.test(src)
    ) {
      return false;
    }
    try {
      const resolved = new URL(src, "https://allowlist.invalid");
      return resolved.origin === "https://allowlist.invalid";
    } catch {
      return false;
    }
  }

  try {
    const url = new URL(src);
    const hostname = url.hostname.toLowerCase();

    if (
      process.env.NODE_ENV === "development" &&
      url.protocol === "http:" &&
      (hostname === "localhost" || hostname === "127.0.0.1")
    ) {
      return true;
    }

    if (url.protocol !== "https:") {
      return false;
    }

    if (
      STATIC_ALLOWED_HOSTNAMES.has(hostname) ||
      hostname.endsWith(".zenao.io")
    ) {
      return true;
    }

    const gatewayHostname = getGatewayHostname();
    return gatewayHostname !== null && hostname === gatewayHostname;
  } catch {
    return false;
  }
}
