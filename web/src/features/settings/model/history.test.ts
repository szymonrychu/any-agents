import { describe, expect, it } from "vitest";
import { canRedo, canUndo, pushEdit, redo, startHistory, undo } from "./history";

describe("history", () => {
  it("undoes and redoes over any edit", () => {
    let h = startHistory("a");
    h = pushEdit(h, "b", null, 0);
    h = pushEdit(h, "c", null, 10);
    expect(h.present).toBe("c");
    h = undo(h);
    expect(h.present).toBe("b");
    h = undo(h);
    expect(h.present).toBe("a");
    expect(canUndo(h)).toBe(false);
    h = redo(h);
    expect(h.present).toBe("b");
    expect(canRedo(h)).toBe(true);
    h = pushEdit(h, "x", null, 20);
    expect(canRedo(h)).toBe(false);
  });
  it("merges typing in one field into one step", () => {
    let h = startHistory("a");
    h = pushEdit(h, "ab", "f", 0);
    h = pushEdit(h, "abc", "f", 400);
    h = pushEdit(h, "abcd", "f", 1200);
    expect(h.past).toEqual(["a"]);
    h = pushEdit(h, "abcde", "f", 4000);
    expect(h.past).toEqual(["a", "abcd"]);
    h = undo(h);
    expect(h.present).toBe("abcd");
    h = undo(h);
    expect(h.present).toBe("a");
  });
  it("ignores an edit that changes nothing", () => {
    const h = startHistory("a");
    expect(pushEdit(h, "a")).toBe(h);
  });
});
