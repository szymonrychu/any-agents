import { describe, expect, it } from "vitest";
// @ts-expect-error plain module without types
import { findViolations } from "./design-rules.mjs";

type V = { line: number; rule: string };
const rules = (text: string) => (findViolations(text) as V[]).map((v) => v.rule);

describe("design rules", () => {
  it("flags hex colors in css and code", () => {
    expect(rules("a { color: #fff; }")).toEqual(["hex-color"]);
    expect(rules('const c = "#1F6F78";')).toEqual(["hex-color"]);
    expect(rules("a { color: #1f6f78cc; }")).toEqual(["hex-color"]);
  });

  it("flags color functions with numbers", () => {
    expect(rules("a { color: rgb(0 0 0 / 0.5); }")).toEqual(["color-function"]);
  });

  it("flags px font sizes", () => {
    expect(rules("a { font-size: 14px; }")).toEqual(["px-font-size"]);
    expect(rules("<p style={{ fontSize: 14 }} />")).toEqual(["px-font-size"]);
    expect(rules('<p style={{ fontSize: "12px" }} />')).toEqual(["px-font-size"]);
  });

  it("accepts tokens, rem and ids that only look like hex", () => {
    expect(rules("a { color: var(--md-sys-color-primary); font-size: 1rem; }")).toEqual([]);
    expect(rules("a { font-size: var(--md-sys-typescale-body-large-font-size); }")).toEqual([]);
    expect(rules('<a href="#main">Skip</a>')).toEqual([]);
    expect(rules("const x = 12; // not a font size")).toEqual([]);
  });

  it("honours an explicit opt-out", () => {
    expect(rules('const c = "#fff"; // design-rules-ignore')).toEqual([]);
  });
});
