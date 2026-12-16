import { describe, expect, it } from "vitest";
import { reducer, textOf } from "./state";
import { startHistory } from "./model/history";

const start = () => ({ history: startHistory("a: 1\n"), base: "a: 1\n", baseRv: "1" });

describe("editor state", () => {
  it("edits, undoes over both views and discards back to the base", () => {
    let s = reducer(start(), { type: "edit", fn: (t) => t.replace("1", "2") });
    s = reducer(s, { type: "set", text: "a: 3\n" });
    expect(textOf(s)).toBe("a: 3\n");
    s = reducer(s, { type: "undo" });
    expect(textOf(s)).toBe("a: 2\n");
    s = reducer(s, { type: "redo" });
    s = reducer(s, { type: "discard" });
    expect(textOf(s)).toBe("a: 1\n");
    s = reducer(s, { type: "undo" });
    expect(textOf(s)).toBe("a: 3\n");
  });
  it("adopts a stored version and may keep my text on top", () => {
    const s = reducer(start(), { type: "adopt", yaml: "a: 9\n", rv: "2", keepText: "a: 9\nb: 1\n" });
    expect(s).toMatchObject({ base: "a: 9\n", baseRv: "2" });
    expect(textOf(s)).toBe("a: 9\nb: 1\n");
  });
});
