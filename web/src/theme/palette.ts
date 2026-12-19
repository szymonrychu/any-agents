import type { DynamicScheme } from "@material/material-color-utilities";
import {
  Blend,
  Hct,
  MaterialDynamicColors,
  SchemeTonalSpot,
  TonalPalette,
  argbFromHex,
  hexFromArgb,
} from "@material/material-color-utilities";

export type ContrastLevel = "standard" | "epaper";

export const DEFAULT_SEED = "#1F6F78";

/** Extended colors, each harmonised toward the seed. Source values come from the UX design. */
export const EXTENDED_SOURCES = {
  "needs-you": "#B5541C",
  added: "#2E7D4F",
  removed: "#B3404A",
} as const;

export type TokenMap = Record<string, string>;

const HEX = /^#[0-9a-fA-F]{6}$/;

export function isHex(value: string): boolean {
  return HEX.test(value);
}

const kebab = (s: string) => s.replace(/[A-Z]/g, (m) => `-${m.toLowerCase()}`);

const ROLES = [
  "background", "onBackground", "surface", "surfaceDim", "surfaceBright",
  "surfaceContainerLowest", "surfaceContainerLow", "surfaceContainer", "surfaceContainerHigh",
  "surfaceContainerHighest", "onSurface", "surfaceVariant", "onSurfaceVariant", "inverseSurface",
  "inverseOnSurface", "outline", "outlineVariant", "shadow", "scrim", "surfaceTint",
  "primary", "onPrimary", "primaryContainer", "onPrimaryContainer", "inversePrimary",
  "secondary", "onSecondary", "secondaryContainer", "onSecondaryContainer",
  "tertiary", "onTertiary", "tertiaryContainer", "onTertiaryContainer",
  "error", "onError", "errorContainer", "onErrorContainer",
  "primaryFixed", "primaryFixedDim", "onPrimaryFixed", "onPrimaryFixedVariant",
  "secondaryFixed", "secondaryFixedDim", "onSecondaryFixed", "onSecondaryFixedVariant",
  "tertiaryFixed", "tertiaryFixedDim", "onTertiaryFixed", "onTertiaryFixedVariant",
] as const;

/** Tones of the extended roles: [light, dark] for color, on-color, container, on-container. */
const EXTENDED_TONES = { color: [40, 80], on: [100, 20], container: [90, 30], onContainer: [10, 90] } as const;

const EPAPER = {
  white: "#FFFFFF",
  black: "#000000",
  primary: "#1F4FBF",
  secondary: "#7A2FA0",
  tertiary: "#1A7F2E",
  error: "#C41E1E",
  "needs-you": "#C04A0C",
  added: "#1A7F2E",
  removed: "#C41E1E",
} as const;

export function buildScheme(seed: string, dark: boolean): DynamicScheme {
  const source = Hct.fromInt(argbFromHex(isHex(seed) ? seed : DEFAULT_SEED));
  return new SchemeTonalSpot(source, dark, 0, "2025");
}

const onColor = (bg: string) =>
  contrastRatio(EPAPER.black, bg) >= contrastRatio(EPAPER.white, bg) ? EPAPER.black : EPAPER.white;

function epaperTokens(): TokenMap {
  const { white, black } = EPAPER;
  const out: TokenMap = {};
  const set = (role: string, value: string) => {
    out[`--md-sys-color-${kebab(role)}`] = value;
  };
  for (const role of ROLES) {
    const isOn = /^on[A-Z]/.test(role);
    set(role, isOn || role === "outline" || role === "outlineVariant" || role === "inverseSurface" || role === "shadow" ? black : white);
  }
  for (const accent of ["primary", "secondary", "tertiary", "error"] as const) {
    const cap = accent[0]!.toUpperCase() + accent.slice(1);
    set(accent, EPAPER[accent]);
    set(`on${cap}`, onColor(EPAPER[accent]));
  }
  set("surfaceTint", EPAPER.primary);
  for (const name of ["needs-you", "added", "removed"] as const) {
    out[`--app-color-${name}`] = EPAPER[name];
    out[`--app-color-on-${name}`] = onColor(EPAPER[name]);
    out[`--app-color-${name}-container`] = white;
    out[`--app-color-on-${name}-container`] = black;
  }
  return out;
}

/** All CSS custom properties that depend on the seed, mode and contrast, as "#rrggbb" values. */
export function buildTokens(opts: { seed: string; dark: boolean; contrast: ContrastLevel }): TokenMap {
  if (opts.contrast === "epaper") return epaperTokens();
  const seed = isHex(opts.seed) ? opts.seed : DEFAULT_SEED;
  const scheme = buildScheme(seed, opts.dark);
  const out: TokenMap = {};
  for (const role of ROLES) {
    const color = MaterialDynamicColors[role];
    out[`--md-sys-color-${kebab(role)}`] = hexFromArgb(color.getArgb(scheme));
  }
  const seedArgb = argbFromHex(seed);
  const tones = EXTENDED_TONES;
  const i = opts.dark ? 1 : 0;
  for (const [name, source] of Object.entries(EXTENDED_SOURCES)) {
    const harmonised = Blend.harmonize(argbFromHex(source), seedArgb);
    const palette = TonalPalette.fromInt(harmonised);
    out[`--app-color-${name}`] = hexFromArgb(palette.tone(tones.color[i]!));
    out[`--app-color-on-${name}`] = hexFromArgb(palette.tone(tones.on[i]!));
    out[`--app-color-${name}-container`] = hexFromArgb(palette.tone(tones.container[i]!));
    out[`--app-color-on-${name}-container`] = hexFromArgb(palette.tone(tones.onContainer[i]!));
  }
  return out;
}

function channel(v: number): number {
  const s = v / 255;
  return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
}

function luminance(hex: string): number {
  const n = parseInt(hex.slice(1), 16);
  return 0.2126 * channel((n >> 16) & 255) + 0.7152 * channel((n >> 8) & 255) + 0.0722 * channel(n & 255);
}

/** WCAG contrast ratio of two "#rrggbb" colors. */
export function contrastRatio(a: string, b: string): number {
  const la = luminance(a);
  const lb = luminance(b);
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05);
}
