import { describe, expect, it } from "vitest";
import { changedLineCount, hunks, lineDiff } from "./lines";

describe("lineDiff", () => {
  it("finds one replaced line", () => {
    const d = lineDiff("a\nb\nc\n", "a\nB\nc\n");
    expect(d.filter((l) => l.type !== "same").map((l) => `${l.type}:${l.text}`)).toEqual(["del:b", "add:B"]);
    expect(d.find((l) => l.type === "add")?.newNo).toBe(2);
  });
  it("handles empty sides and no change", () => {
    expect(changedLineCount("", "a\nb\n")).toEqual({ added: 2, removed: 0 });
    expect(changedLineCount("a\n", "a\n")).toEqual({ added: 0, removed: 0 });
  });
  it("groups hunks with context", () => {
    const before = Array.from({ length: 20 }, (_, i) => `l${i}`).join("\n") + "\n";
    const after = before.replace("l2\n", "L2\n").replace("l17\n", "L17\n");
    const h = hunks(lineDiff(before, after), 2);
    expect(h).toHaveLength(2);
    expect(h[0]!.lines.length).toBe(1 + 1 + 2 + 2);
  });
});

import { unifiedDiff } from "./lines";
import { parsePatch } from "@/features/review/diff/patch";

describe("unifiedDiff", () => {
  it("is empty without a change and parses by the review diff reader", () => {
    expect(unifiedDiff("a.yaml", "x\n", "x\n").diff).toBe("");
    const before = Array.from({ length: 12 }, (_, i) => `l${i}`).join("\n") + "\n";
    const after = before.replace("l5\n", "L5\nextra\n");
    const u = unifiedDiff("a.yaml", before, after);
    expect(u).toMatchObject({ additions: 2, deletions: 1 });
    const h = parsePatch(u.diff);
    expect(h).toHaveLength(1);
    expect(h[0]!.changes.filter((c) => c.type === "insert")).toHaveLength(2);
  });
  it("shows a whole new file as added lines", () => {
    const u = unifiedDiff("n.yaml", "", "a\nb\n");
    expect(u.diff).toContain("@@ -0,0 +1,2 @@");
    expect(parsePatch(u.diff)[0]!.changes).toHaveLength(2);
  });
});
