import { useSyncExternalStore } from "react";
import { DEFAULT_SEED, isHex, type ContrastLevel } from "./palette";

export type SchemePref = "system" | "light" | "dark";
export type ContrastPref = "system" | ContrastLevel;

export interface ThemePrefs {
  scheme: SchemePref;
  seed: string;
  contrast: ContrastPref;
}

export const DEFAULT_PREFS: ThemePrefs = { scheme: "system", seed: DEFAULT_SEED, contrast: "system" };

export const THEME_KEY = "console.theme.v1";

/** Named seeds offered in Appearance. */
export const NAMED_SEEDS = [
  { name: "Lagoon", value: "#1F6F78" },
  { name: "Indigo", value: "#4A5BAE" },
  { name: "Forest", value: "#3B7A3E" },
  { name: "Plum", value: "#8A4F7D" },
  { name: "Clay", value: "#A4553A" },
  { name: "Slate", value: "#52667A" },
] as const;

export function parsePrefs(raw: string | null): ThemePrefs {
  if (!raw) return DEFAULT_PREFS;
  try {
    const v = JSON.parse(raw) as Partial<ThemePrefs>;
    return {
      scheme: v.scheme === "light" || v.scheme === "dark" ? v.scheme : "system",
      seed: typeof v.seed === "string" && isHex(v.seed) ? v.seed.toUpperCase() : DEFAULT_SEED,
      contrast: v.contrast === "standard" || v.contrast === "epaper" ? v.contrast : "system",
    };
  } catch {
    return DEFAULT_PREFS;
  }
}

let current: ThemePrefs | null = null;
const listeners = new Set<() => void>();

function read(): ThemePrefs {
  try {
    return parsePrefs(localStorage.getItem(THEME_KEY));
  } catch {
    return DEFAULT_PREFS;
  }
}

export function getPrefs(): ThemePrefs {
  current ??= read();
  return current;
}

export function setPrefs(patch: Partial<ThemePrefs>): void {
  current = parsePrefs(JSON.stringify({ ...getPrefs(), ...patch }));
  try {
    localStorage.setItem(THEME_KEY, JSON.stringify(current));
  } catch {
    /* private mode: keep it in memory */
  }
  listeners.forEach((l) => l());
}

export function subscribePrefs(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

if (typeof window !== "undefined") {
  window.addEventListener("storage", (e) => {
    if (e.key === THEME_KEY) {
      current = read();
      listeners.forEach((l) => l());
    }
  });
}

export function useThemePrefs(): ThemePrefs {
  return useSyncExternalStore(subscribePrefs, getPrefs, () => DEFAULT_PREFS);
}

/** Test hook. */
export function resetPrefsCache(): void {
  current = null;
}
