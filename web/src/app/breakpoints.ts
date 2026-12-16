import { useSyncExternalStore } from "react";

/** Material window classes, as widths in CSS px: compact below 600, medium 600, expanded 840, large 1200, extra large 1600. */
export type Breakpoint = "compact" | "medium" | "expanded" | "large" | "xlarge";

export const BREAKPOINT_MIN = { compact: 0, medium: 600, expanded: 840, large: 1200, xlarge: 1600 } as const;

const ORDER: Breakpoint[] = ["compact", "medium", "expanded", "large", "xlarge"];

export function breakpointFor(width: number): Breakpoint {
  let found: Breakpoint = "compact";
  for (const b of ORDER) if (width >= BREAKPOINT_MIN[b]) found = b;
  return found;
}

/** True when the window is at least as wide as `min`. */
export function atLeast(current: Breakpoint, min: Breakpoint): boolean {
  return ORDER.indexOf(current) >= ORDER.indexOf(min);
}

const queries = ORDER.slice(1).map((b) => `(min-width: ${BREAKPOINT_MIN[b]}px)`);

function subscribe(cb: () => void): () => void {
  const lists = queries.map((q) => matchMedia(q));
  lists.forEach((l) => l.addEventListener("change", cb));
  return () => lists.forEach((l) => l.removeEventListener("change", cb));
}

function snapshot(): Breakpoint {
  return breakpointFor(window.innerWidth);
}

export function useBreakpoint(): Breakpoint {
  return useSyncExternalStore(subscribe, snapshot, () => "compact");
}
