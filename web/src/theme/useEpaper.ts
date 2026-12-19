import { useSyncExternalStore } from "react";
import { resolve } from "./apply";
import { useThemePrefs } from "./prefs";

const MORE = "(prefers-contrast: more)";

function subscribeMore(fn: () => void): () => void {
  const q = typeof matchMedia === "function" ? matchMedia(MORE) : null;
  q?.addEventListener("change", fn);
  return () => q?.removeEventListener("change", fn);
}

const snapshotMore = () => (typeof matchMedia === "function" ? matchMedia(MORE).matches : false);

/** True while the resolved contrast is e-paper. */
export function useEpaper(): boolean {
  const prefs = useThemePrefs();
  const more = useSyncExternalStore(subscribeMore, snapshotMore, () => false);
  return resolve(prefs, false, more).contrast === "epaper";
}
