import { useSyncExternalStore } from "react";

/** Rail state on expanded windows and up. Stored per device. */
export type RailMode = "expanded" | "collapsed" | "hidden";

export const RAIL_KEY = "console.rail.v1";
export const RAIL_MODES: readonly RailMode[] = ["expanded", "collapsed", "hidden"];

export function parseRailMode(raw: string | null): RailMode {
  return raw === "collapsed" || raw === "hidden" || raw === "expanded" ? raw : "expanded";
}

/** Order used by the "[" shortcut. */
export function nextRailMode(mode: RailMode): RailMode {
  return RAIL_MODES[(RAIL_MODES.indexOf(mode) + 1) % RAIL_MODES.length] ?? "expanded";
}

let current: RailMode | null = null;
const listeners = new Set<() => void>();

export function getRailMode(): RailMode {
  if (current === null) {
    try {
      current = parseRailMode(localStorage.getItem(RAIL_KEY));
    } catch {
      current = "expanded";
    }
  }
  return current;
}

export function setRailMode(mode: RailMode): void {
  current = mode;
  try {
    localStorage.setItem(RAIL_KEY, mode);
  } catch {
    /* kept in memory */
  }
  listeners.forEach((l) => l());
}

export function resetRailModeCache(): void {
  current = null;
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  return () => listeners.delete(cb);
}

export function useRailMode(): [RailMode, (m: RailMode) => void] {
  const mode = useSyncExternalStore(subscribe, getRailMode, () => "expanded" as RailMode);
  return [mode, setRailMode];
}
