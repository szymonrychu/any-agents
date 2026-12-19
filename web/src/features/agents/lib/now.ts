import { useEffect, useState } from "react";
import { isEpaper } from "@/theme/useEpaper";

/** The fixed time of the mock world under ?clock=frozen. Ages stay put so screenshots and tests are steady. */
const FROZEN = Date.parse("2026-12-16T12:00:00Z");

/** Read once at load: client-side navigation drops the query string, the world stays frozen. */
const IS_FROZEN = typeof window !== "undefined" && new URLSearchParams(window.location.search).get("clock") === "frozen";

/** Current time in ms, refreshed every `everyMs`. Frozen under ?clock=frozen. */
export function useNow(everyMs = 30_000): number {
  const [now, setNow] = useState(() => (IS_FROZEN ? FROZEN : Date.now()));
  useEffect(() => {
    if (IS_FROZEN || isEpaper()) return;
    const t = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(t);
  }, [everyMs]);
  return now;
}
