import { useSyncExternalStore } from "react";
import { resolve } from "./apply";
import { getPrefs, useThemePrefs } from "./prefs";

const MORE = "(prefers-contrast: more)";

function subscribeMore(fn: () => void): () => void {
  const q = typeof matchMedia === "function" ? matchMedia(MORE) : null;
  q?.addEventListener("change", fn);
  return () => q?.removeEventListener("change", fn);
}

const snapshotMore = () => (typeof matchMedia === "function" ? matchMedia(MORE).matches : false);

/** True while the resolved contrast is e-paper. */
export function isEpaper(): boolean {
  return resolve(getPrefs(), false, snapshotMore()).contrast === "epaper";
}

export function useEpaper(): boolean {
  useThemePrefs();
  useSyncExternalStore(subscribeMore, snapshotMore, () => false);
  return isEpaper();
}

/** "at 19 Dec, 14:05": what a relative time becomes where nothing ticks. */
export function epaperTime(ms: number): string {
  const d = new Date(ms);
  const date = d.toLocaleDateString("en-GB", { day: "numeric", month: "short" });
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `at ${date}, ${hh}:${mm}`;
}
