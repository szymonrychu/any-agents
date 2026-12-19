import { beforeEach, describe, expect, it } from "vitest";
import { CACHE_KEY, applyTheme, applyTokens, resolve } from "./apply";
import { buildTokens } from "./palette";
import { DEFAULT_PREFS, THEME_KEY, parsePrefs, prefsFromUrl, resetPrefsCache, setPrefs } from "./prefs";

describe("theme preferences", () => {
  beforeEach(() => {
    localStorage.clear();
    resetPrefsCache();
    document.documentElement.removeAttribute("style");
  });

  it("parses stored values and falls back for junk", () => {
    expect(parsePrefs(null)).toEqual(DEFAULT_PREFS);
    expect(parsePrefs("{oops")).toEqual(DEFAULT_PREFS);
    expect(parsePrefs(JSON.stringify({ scheme: "dark", seed: "#aabbcc", contrast: "epaper" }))).toEqual({
      scheme: "dark",
      seed: "#AABBCC",
      contrast: "epaper",
    });
    expect(parsePrefs(JSON.stringify({ contrast: "high" })).contrast).toBe("system");
    expect(parsePrefs(JSON.stringify({ scheme: "pink", seed: "red", contrast: 3 }))).toEqual(DEFAULT_PREFS);
  });

  it("takes the contrast from the theme address parameter", () => {
    expect(prefsFromUrl("?theme=epaper", DEFAULT_PREFS).contrast).toBe("epaper");
    expect(prefsFromUrl("?x=1&theme=standard", { ...DEFAULT_PREFS, contrast: "epaper" }).contrast).toBe("standard");
    expect(prefsFromUrl("?x=1", { ...DEFAULT_PREFS, contrast: "epaper" })).toEqual({ ...DEFAULT_PREFS, contrast: "epaper" });
  });

  it("stores per device", () => {
    setPrefs({ scheme: "dark" });
    expect(JSON.parse(localStorage.getItem(THEME_KEY)!).scheme).toBe("dark");
  });

  it("resolves system settings", () => {
    expect(resolve(DEFAULT_PREFS, true, true)).toEqual({ dark: false, contrast: "epaper" });
    expect(resolve(DEFAULT_PREFS, true, false)).toEqual({ dark: true, contrast: "standard" });
    expect(resolve({ ...DEFAULT_PREFS, scheme: "dark", contrast: "epaper" }, true, false)).toEqual({
      dark: false,
      contrast: "epaper",
    });
    expect(resolve({ ...DEFAULT_PREFS, scheme: "light", contrast: "standard" }, true, true)).toEqual({
      dark: false,
      contrast: "standard",
    });
  });

  it("writes tokens to :root through the CSSOM and caches both modes", () => {
    applyTheme({ ...DEFAULT_PREFS, scheme: "dark" });
    const root = document.documentElement;
    const expected = buildTokens({ seed: DEFAULT_PREFS.seed, dark: true, contrast: "standard" });
    expect(root.style.getPropertyValue("--md-sys-color-primary")).toBe(expected["--md-sys-color-primary"]);
    expect(root.dataset.theme).toBe("dark");
    const cache = JSON.parse(localStorage.getItem(CACHE_KEY)!);
    expect(cache.scheme).toBe("dark");
    expect(Object.keys(cache.light).length).toBe(Object.keys(cache.dark).length);
  });

  it("applyTokens sets the color scheme and the contrast level", () => {
    applyTokens({ "--x": "#000000" }, false, "standard");
    expect(document.documentElement.style.colorScheme).toBe("light");
    expect(document.documentElement.dataset.contrast).toBe("standard");
    applyTokens({ "--x": "#000000" }, false, "epaper");
    expect(document.documentElement.dataset.contrast).toBe("epaper");
  });

  it("caches the resolved contrast", () => {
    applyTheme({ ...DEFAULT_PREFS, contrast: "epaper" });
    expect(JSON.parse(localStorage.getItem(CACHE_KEY)!).contrast).toBe("epaper");
  });
});
