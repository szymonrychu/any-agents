import { useEffect, useMemo, useState } from "react";
import { isEpaper } from "@/theme/useEpaper";

/** The fixed time of the mock world under ?clock=frozen. Ages stay put so screenshots and tests are steady. */
const FROZEN = Date.parse("2026-12-16T12:00:00Z");

/** Read once at load: client-side navigation drops the query string, the world stays frozen. */
const IS_FROZEN = typeof window !== "undefined" && new URLSearchParams(window.location.search).get("clock") === "frozen";

/** `now`, moved forward to `expiry` by one timer when that moment arrives, so it holds on e-paper and under a frozen clock. */
export function useNowReaching(base: number, expiryAfter: (now: number) => number | null): number {
  const [reached, setReached] = useState(0);
  const now = Math.max(base, reached);
  const expiry = useMemo(() => expiryAfter(now), [expiryAfter, now]);
  useEffect(() => {
    if (expiry === null) return;
    const t = setTimeout(() => setReached(expiry), Math.max(0, expiry - clockNow()));
    return () => clearTimeout(t);
  }, [expiry]);
  return now;
}

function clockNow(): number {
  return IS_FROZEN ? FROZEN : Date.now();
}

/** Current time in ms, refreshed every `everyMs`. Frozen under ?clock=frozen. */
export function useNow(everyMs = 30_000): number {
  const [now, setNow] = useState(clockNow);
  useEffect(() => {
    if (IS_FROZEN || isEpaper()) return;
    const t = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(t);
  }, [everyMs]);
  return now;
}
