import { describe, expect, it } from "vitest";
import { categoryColours, statusTone } from "./style";

const tokens = {
  "--md-sys-color-primary": "p",
  "--md-sys-color-secondary": "s",
  "--md-sys-color-tertiary": "t",
  "--md-sys-color-error": "e",
  "--md-sys-color-primary-container": "pc",
  "--md-sys-color-secondary-container": "sc",
  "--md-sys-color-tertiary-container": "tc",
  "--md-sys-color-error-container": "ec",
  "--md-sys-color-outline": "o",
  "--md-sys-color-surface-container-high": "sch",
};

describe("palette", () => {
  it("cycles theme roles", () => {
    const c = categoryColours(["a", "b", "a"], tokens);
    expect(c).toEqual({ a: "p", b: "s" });
  });

  it("wraps past the last role", () => {
    const keys = Array.from({ length: 9 }, (_, i) => `k${i}`);
    expect(categoryColours(keys, tokens).k8).toBe("p");
  });

  it("maps dagre statuses to tokens", () => {
    expect(statusTone("done", tokens)).toEqual({ fill: "pc", border: "p" });
    expect(statusTone("blocked", tokens)).toEqual({ fill: "ec", border: "e" });
  });
});
