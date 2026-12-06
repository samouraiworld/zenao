export function normalizeReturnPath(value: string | null): string {
  if (
    !value ||
    !value.startsWith("/") ||
    value.startsWith("//") ||
    value.includes("\\") ||
    value.includes("..")
  ) {
    return "/";
  }

  try {
    const parsed = new URL(value, "http://zenao.invalid");
    const normalized = `${parsed.pathname}${parsed.search}${parsed.hash}`;
    if (
      parsed.origin !== "http://zenao.invalid" ||
      !normalized.startsWith("/") ||
      normalized.startsWith("//") ||
      normalized.startsWith("/\\")
    ) {
      return "/";
    }
    return normalized;
  } catch {
    return "/";
  }
}
