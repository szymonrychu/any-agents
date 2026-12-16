import { describe, expect, it } from "vitest";
import { changeCount, changesBetween } from "./changes";
import { setAt, toJS, valueAt } from "./doc";
import { threeWay } from "./merge";

const BASE = `kind: Thing
spec:
  # note
  model: a
  tokens: 10
  list:
    - x
    - y
`;

describe("changes", () => {
  it("counts fields, not lines", () => {
    expect(changeCount(BASE, BASE)).toBe(0);
    expect(changeCount(BASE, setAt(setAt(BASE, ["spec", "model"], "b"), ["spec", "tokens"], 11))).toBe(2);
    expect(changeCount(BASE, BASE.replace("# note", "# other"))).toBe(1);
    expect(changesBetween(BASE, BASE.replace("- y", "- y\n    - z"))).toHaveLength(1);
  });
});

describe("three way merge", () => {
  it("takes their change and keeps mine when the fields differ", () => {
    const mine = setAt(BASE, ["spec", "model"], "mine");
    const theirs = setAt(BASE, ["spec", "tokens"], 99);
    const r = threeWay(BASE, mine, theirs);
    expect(r.conflicts).toEqual([]);
    expect(r.theirsChanges).toHaveLength(1);
    const out = r.apply();
    expect(valueAt(out, ["spec", "model"])).toBe("mine");
    expect(valueAt(out, ["spec", "tokens"])).toBe(99);
  });
  it("reports a field both changed and lets each be chosen", () => {
    const mine = setAt(BASE, ["spec", "model"], "mine");
    const theirs = setAt(BASE, ["spec", "model"], "theirs");
    const r = threeWay(BASE, mine, theirs);
    expect(r.conflicts).toHaveLength(1);
    expect(r.conflicts[0]).toMatchObject({ base: "a", mine: "mine", theirs: "theirs" });
    expect(valueAt(r.apply(), ["spec", "model"])).toBe("mine");
    expect(valueAt(r.apply({ "spec.model": "theirs" }), ["spec", "model"])).toBe("theirs");
  });
  it("does not conflict when both made the same change, nor on comments", () => {
    const mine = setAt(BASE, ["spec", "model"], "same");
    const theirs = setAt(BASE, ["spec", "model"], "same").replace("# note", "# changed note");
    const r = threeWay(BASE, mine, theirs);
    expect(r.conflicts).toEqual([]);
    expect(r.apply()).toBe(theirs);
  });
  it("applies removed and added items on top of theirs", () => {
    const mine = BASE.replace("    - y\n", "") + "";
    const theirs = setAt(BASE, ["spec", "extra"], true);
    const out = threeWay(BASE, mine, theirs).apply();
    expect(toJS(out)).toEqual({ kind: "Thing", spec: { model: "a", tokens: 10, list: ["x"], extra: true } });
  });
});
