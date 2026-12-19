import { describe, expect, it } from "vitest";
import { slotTone, stylesheet, styleRoles, type GraphStyle } from "./style";

const style: GraphStyle = {
  layout: { name: "dagre", rankDir: "LR" },
  slots: {
    "cat-0": { fill: "primary", border: "surface" },
    "status-done": { fill: "tertiary", border: "outline" },
  },
  progress: { direction: "to-right", done: "primary-container" },
  selectors: [{ selector: "edge.dep", style: { "line-color": "error", width: 2, "line-style": "dashed" } }],
};

const tokens = { primary: "P", surface: "S", tertiary: "T", outline: "O", error: "E", "primary-container": "PC" };

describe("graph-style", () => {
  it("resolves graph-style roles to tokens", () => {
    const sheet = stylesheet(style, tokens, "LR", []);
    expect(sheet).toContainEqual({ selector: 'node[slot = "cat-0"]', style: { "background-color": "P", "border-color": "S" } });
    expect(sheet).toContainEqual({ selector: 'node[slot = "status-done"]', style: { "background-color": "T", "border-color": "O" } });
    expect(sheet).toContainEqual({ selector: "edge.dep", style: { "line-color": "E", width: 2, "line-style": "dashed" } });
    expect(slotTone(style, "status-done", tokens)).toEqual({ fill: "T", border: "O" });
    expect(styleRoles(style)).toEqual(expect.arrayContaining(["primary", "surface", "tertiary", "outline", "error", "primary-container"]));
  });

  it("colours card labels by the fill they sit on", () => {
    const cards: GraphStyle = { ...style, slots: { ...style.slots, todo: { fill: "surface-container-high", border: "outline" } } };
    const sheet = stylesheet(cards, { ...tokens, "on-tertiary": "OT", "on-surface": "OS" }, "LR", []);
    expect(sheet).toContainEqual({ selector: 'node[slot = "status-done"]', style: { color: "OT" } });
    expect(sheet).toContainEqual({ selector: 'node[slot = "todo"]', style: { color: "OS" } });
    expect(styleRoles(cards)).toEqual(expect.arrayContaining(["on-tertiary", "on-surface"]));
  });

  it("keeps a progress label readable on both fills", () => {
    const sheet = stylesheet(style, { ...tokens, "on-surface": "OS" }, "LR", [{ id: "T-1", fill: "T", percent: 40 }]);
    const rule = sheet.find((r) => r.selector === 'node[id = "T-1"]');
    expect((rule as { style: unknown }).style).toMatchObject({ color: "OS", "text-background-color": "S", "text-background-opacity": 0.85 });
  });
});
