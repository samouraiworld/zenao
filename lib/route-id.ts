const UINT64_MAX_STR = "18446744073709551615";

/**
 * Validates that a route parameter is an unsigned 64-bit integer string
 * before sending RPC requests to the Go backend (strconv.ParseUint(..., 10, 64)).
 */
export function isValidUint64Id(id: string | undefined): id is string {
  if (!id || !/^\d+$/.test(id)) {
    return false;
  }
  const canonical = id.replace(/^0+/, "") || "0";
  return (
    canonical.length < UINT64_MAX_STR.length ||
    (canonical.length === UINT64_MAX_STR.length && canonical <= UINT64_MAX_STR)
  );
}
