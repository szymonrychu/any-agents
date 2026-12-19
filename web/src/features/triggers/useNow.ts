import { useEffect, useState } from "react";
import { isEpaper } from "@/theme/useEpaper";

/** The fixed time of the mock world under ?clock=frozen. Ages and next runs stay put so screenshots and tests are steady. */
const FROZEN = Date.parse("2026-12-16T12:00:00Z");

// Read once: the address loses its query when the router navigates, the mock world does not move on.
let frozenAtLoad: boolean | null = null;
function frozen(): boolean {
  frozenAtLoad ??= typeof window !== "undefined" && new URLSearchParams(window.location.search).get("clock") === "frozen";
  return frozenAtLoad;
}

/** Current time in ms, refreshed every `everyMs`. Frozen under ?clock=frozen. */
export function useNow(everyMs = 30_000): number {
  const [now, setNow] = useState(() => (frozen() ? FROZEN : Date.now()));
  useEffect(() => {
    if (frozen() || isEpaper()) return;
    const t = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(t);
  }, [everyMs]);
  return now;
}
