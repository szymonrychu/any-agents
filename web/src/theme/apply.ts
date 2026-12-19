import { buildTokens, type ContrastLevel, type TokenMap } from "./palette";
import { getPrefs, subscribePrefs, type ThemePrefs } from "./prefs";

export const CACHE_KEY = "console.theme.cache.v1";

export interface Resolved {
  dark: boolean;
  contrast: ContrastLevel;
}

export function resolve(prefs: ThemePrefs, systemDark: boolean, systemMoreContrast: boolean): Resolved {
  const contrast = prefs.contrast === "system" ? (systemMoreContrast ? "epaper" : "standard") : prefs.contrast;
  return {
    dark: contrast !== "epaper" && (prefs.scheme === "system" ? systemDark : prefs.scheme === "dark"),
    contrast,
  };
}

const q = (s: string) => (typeof matchMedia === "function" ? matchMedia(s) : null);

function writeCache(prefs: ThemePrefs, contrast: ContrastLevel): void {
  try {
    const light = buildTokens({ seed: prefs.seed, dark: false, contrast });
    const dark = buildTokens({ seed: prefs.seed, dark: true, contrast });
    localStorage.setItem(CACHE_KEY, JSON.stringify({ scheme: prefs.scheme, contrast, light, dark }));
  } catch {
    /* no storage, no cache */
  }
}

/** Writes the tokens to :root through the CSSOM, so a strict style-src needs no inline style. */
export function applyTokens(tokens: TokenMap, dark: boolean, contrast: ContrastLevel, root: HTMLElement = document.documentElement): void {
  for (const [name, value] of Object.entries(tokens)) root.style.setProperty(name, value);
  root.style.colorScheme = dark ? "dark" : "light";
  root.dataset.theme = dark ? "dark" : "light";
  root.dataset.contrast = contrast;
  const meta = document.querySelector('meta[name="theme-color"]');
  const surface = tokens["--md-sys-color-surface"];
  if (meta && surface) meta.setAttribute("content", surface);
}

export function applyTheme(prefs: ThemePrefs = getPrefs()): Resolved {
  const r = resolve(prefs, q("(prefers-color-scheme: dark)")?.matches ?? false, q("(prefers-contrast: more)")?.matches ?? false);
  applyTokens(buildTokens({ seed: prefs.seed, dark: r.dark, contrast: r.contrast }), r.dark, r.contrast);
  writeCache(prefs, r.contrast);
  return r;
}

/** Applies the theme now and again whenever the preference or the system setting changes. */
export function startTheme(): () => void {
  applyTheme();
  const off = subscribePrefs(() => applyTheme());
  const dark = q("(prefers-color-scheme: dark)");
  const more = q("(prefers-contrast: more)");
  const again = () => applyTheme();
  dark?.addEventListener("change", again);
  more?.addEventListener("change", again);
  return () => {
    off();
    dark?.removeEventListener("change", again);
    more?.removeEventListener("change", again);
  };
}
