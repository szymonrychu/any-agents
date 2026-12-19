import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { buildTokens, contrastRatio } from "@/theme/palette";
import type { ContrastLevel } from "@/theme/palette";

const css = readFileSync("src/features/review/diff/diff.css", "utf8");
const SEEDS = ["#1F6F78", "#6750A4", "#2E7D32", "#B3261E", "#0B57D0"];
const LEVELS: ContrastLevel[] = ["standard", "epaper"];

/** The custom properties the diff declares on .diff-view, as written in the stylesheet. */
const declared: Record<string, string> = {};
for (const m of css.matchAll(/^\s*(--diff-[a-z-]+):\s*([^;]+);/gm)) declared[m[1]!] = m[2]!.trim();

function toHex(n: number[]): string {
  return `#${n.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("")}`;
}
function rgb(hex: string): number[] {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

/** Resolves var(), color-mix(in srgb, A p%, B) and plain names to "#rrggbb". */
function resolve(value: string, tokens: Record<string, string>): string {
  const v = value.trim();
  const ref = v.match(/^var\((--[a-z0-9-]+)\)$/);
  if (ref) {
    const name = ref[1]!;
    return tokens[name] ?? resolve(declared[name] ?? "", tokens);
  }
  const mix = v.match(/^color-mix\(in srgb,\s*(.+?)\s+(\d+)%,\s*(.+)\)$/);
  if (mix) {
    const p = Number(mix[2]) / 100;
    const a = rgb(resolve(mix[1]!, tokens));
    const b = rgb(resolve(mix[3]!, tokens));
    return toHex(a.map((x, i) => x * p + b[i]! * (1 - p)));
  }
  throw new Error(`cannot resolve ${value}`);
}

describe("diff colors", () => {
  it("declares every color it is tested for", () => {
    for (const k of ["bg-added", "bg-removed", "bg-context", "fg-added", "fg-removed", "fg-context", "mark-added", "mark-removed", "syn-keyword", "syn-string", "syn-number", "syn-quiet"]) {
      expect(declared[`--diff-${k}`], k).toBeTruthy();
    }
  });

  for (const seed of SEEDS) {
    for (const dark of [false, true]) {
      for (const level of LEVELS) {
        const label = `${seed} ${dark ? "dark" : "light"} ${level}`;
        it(`syntax, signs and marks reach 4.5 for ${label}`, () => {
          const tokens = buildTokens({ seed, dark, contrast: level });
          const get = (k: string) => resolve(`var(--diff-${k})`, tokens);
          const fails: string[] = [];
          const need = (fg: string, bg: string, what: string) => {
            const r = contrastRatio(get(fg), get(bg));
            if (r < 4.5) fails.push(`${what}: ${r.toFixed(2)}`);
          };
          for (const syn of ["syn-keyword", "syn-string", "syn-number", "syn-quiet"]) {
            for (const bg of ["bg-added", "bg-removed", "bg-context"]) need(syn, bg, `${syn} on ${bg}`);
          }
          need("fg-added", "bg-added", "added text");
          need("fg-added", "mark-added", "added text on mark");
          need("fg-removed", "bg-removed", "removed text");
          need("fg-removed", "mark-removed", "removed text on mark");
          need("fg-context", "bg-context", "context text");
          expect(fails).toEqual([]);
          const sel = contrastRatio(tokens["--md-sys-color-on-secondary-container"]!, tokens["--md-sys-color-secondary-container"]!);
          expect(sel).toBeGreaterThanOrEqual(4.5);
          const gutter = contrastRatio(tokens["--md-sys-color-on-surface-variant"]!, get("bg-context"));
          expect(gutter).toBeGreaterThanOrEqual(4.5);
        });
      }
    }
  }
});
