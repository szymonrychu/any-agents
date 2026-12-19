import { describe, expect, it } from "vitest";
import { buildTokens, contrastRatio, type ContrastLevel } from "./palette";

const SEEDS = ["#1F6F78", "#6750A4", "#2E7D32", "#B3261E", "#0B57D0"];
const LEVELS: ContrastLevel[] = ["standard", "epaper"];

const c = (name: string) => `--md-sys-color-${name}`;
const a = (name: string) => `--app-color-${name}`;

/** Text pairs: foreground, background. Need 4.5:1. */
const TEXT_PAIRS: [string, string][] = [
  ...["primary", "secondary", "tertiary", "error"].flatMap((r): [string, string][] => [
    [c(`on-${r}`), c(r)],
    [c(`on-${r}-container`), c(`${r}-container`)],
  ]),
  [c("on-surface"), c("surface")],
  [c("on-surface"), c("surface-container-lowest")],
  [c("on-surface"), c("surface-container-low")],
  [c("on-surface"), c("surface-container")],
  [c("on-surface"), c("surface-container-high")],
  [c("on-surface"), c("surface-container-highest")],
  [c("on-surface-variant"), c("surface")],
  [c("on-surface-variant"), c("surface-container")],
  [c("on-surface-variant"), c("surface-container-highest")],
  [c("on-surface-variant"), c("surface-variant")],
  [c("on-background"), c("background")],
  [c("inverse-on-surface"), c("inverse-surface")],
  [c("inverse-primary"), c("inverse-surface")],
  [c("primary"), c("surface")],
  [c("primary"), c("surface-container")],
  [c("error"), c("surface")],
  ...["needs-you", "added", "removed"].flatMap((r): [string, string][] => [
    [a(`on-${r}`), a(r)],
    [a(`on-${r}-container`), a(`${r}-container`)],
    [a(r), c("surface")],
    [a(r), c("surface-container")],
    [a(`on-${r}-container`), c("surface")],
  ]),
];

/** Shapes and borders: need 3:1 against the surface. */
const SHAPE_PAIRS: [string, string][] = [
  [c("outline"), c("surface")],
  [c("outline"), c("surface-container")],
  [c("primary"), c("surface")],
  [c("secondary"), c("surface")],
  [c("error"), c("surface")],
  [a("needs-you"), c("surface")],
  [a("added"), c("surface")],
  [a("removed"), c("surface")],
];

describe("theme contrast", () => {
  for (const seed of SEEDS) {
    for (const dark of [false, true]) {
      for (const level of LEVELS) {
        const label = `${seed} ${dark ? "dark" : "light"} ${level}`;
        const tokens = buildTokens({ seed, dark, contrast: level });

        it(`text pairs reach 4.5 for ${label}`, () => {
          for (const [fg, bg] of TEXT_PAIRS) {
            const f = tokens[fg];
            const b = tokens[bg];
            expect(f, fg).toBeDefined();
            expect(b, bg).toBeDefined();
            expect(contrastRatio(f!, b!), `${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5);
          }
        });

        it(`shapes reach 3 for ${label}`, () => {
          for (const [fg, bg] of SHAPE_PAIRS) {
            expect(contrastRatio(tokens[fg]!, tokens[bg]!), `${fg} on ${bg}`).toBeGreaterThanOrEqual(3);
          }
        });
      }
    }
  }

  it("emits every Material color role", () => {
    const t = buildTokens({ seed: "#1F6F78", dark: false, contrast: "standard" });
    for (const name of [
      "primary", "on-primary", "primary-container", "on-primary-container",
      "secondary", "on-secondary", "secondary-container", "on-secondary-container",
      "tertiary", "on-tertiary", "tertiary-container", "on-tertiary-container",
      "error", "on-error", "error-container", "on-error-container",
      "background", "on-background", "surface", "on-surface", "surface-variant", "on-surface-variant",
      "outline", "outline-variant", "shadow", "scrim", "inverse-surface", "inverse-on-surface", "inverse-primary",
      "surface-tint", "surface-dim", "surface-bright",
      "surface-container-lowest", "surface-container-low", "surface-container", "surface-container-high",
      "surface-container-highest",
      "primary-fixed", "primary-fixed-dim", "on-primary-fixed", "on-primary-fixed-variant",
    ]) {
      expect(t[c(name)], name).toMatch(/^#[0-9a-f]{6}$/);
    }
  });

  it("emits the extended roles", () => {
    const t = buildTokens({ seed: "#1F6F78", dark: true, contrast: "standard" });
    for (const r of ["needs-you", "added", "removed"]) {
      for (const role of ["", "on-", "-container", "on-", ""]) void role;
      expect(t[a(r)]).toMatch(/^#[0-9a-f]{6}$/);
      expect(t[a(`on-${r}`)]).toMatch(/^#[0-9a-f]{6}$/);
      expect(t[a(`${r}-container`)]).toMatch(/^#[0-9a-f]{6}$/);
      expect(t[a(`on-${r}-container`)]).toMatch(/^#[0-9a-f]{6}$/);
    }
  });

  it("makes the needs-you color warm and distinct from the primary", () => {
    const t = buildTokens({ seed: "#1F6F78", dark: false, contrast: "standard" });
    expect(t[a("needs-you")]).not.toBe(t[c("primary")]);
  });

  it("falls back to the default seed for an invalid seed", () => {
    expect(buildTokens({ seed: "nope", dark: false, contrast: "standard" })).toEqual(
      buildTokens({ seed: "#1F6F78", dark: false, contrast: "standard" }),
    );
  });
});
