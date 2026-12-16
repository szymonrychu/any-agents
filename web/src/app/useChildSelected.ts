import { useLocation } from "@tanstack/react-router";

/** True when the URL is below `base`, for example /agents/abc below /agents. */
export function isBelow(pathname: string, base: string): boolean {
  const p = pathname.replace(/\/+$/, "");
  return p !== base && p.startsWith(`${base}/`);
}

export function useChildSelected(base: string): boolean {
  return isBelow(useLocation().pathname, base);
}
