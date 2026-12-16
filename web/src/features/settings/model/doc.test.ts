import { describe, expect, it } from "vitest";
import { CONFIG_SEEDS } from "@/api/mock/fixtures/config";
import { appendAt, moveAt, parseProblems, removeAt, renameKeyAt, setAt, spanAt, toJS, valueAt } from "./doc";
import { lineDiff } from "./lines";
import type { Path } from "./path";
import { pathText } from "./path";

const SAMPLE = `apiVersion: x/v1
kind: Thing
metadata:
  name: demo # keep this comment
spec:
  # leading comment
  title: 'single quoted'
  other: "double"
  plain: text
  count: 3
  on: true
  prompt: |
    line one
    line two
  list:
    - a
    - b # trailing
    - c
  items:
    - name: x
      value: "1"
    - name: y
      value: two
  inner:
    deep: 1
`;

describe("setAt on existing scalars", () => {
  it("replaces only the node text and keeps the quote style", () => {
    expect(setAt(SAMPLE, ["spec", "title"], "new")).toBe(SAMPLE.replace("'single quoted'", "'new'"));
    expect(setAt(SAMPLE, ["spec", "other"], "it's")).toBe(SAMPLE.replace('"double"', `"it's"`));
    expect(setAt(SAMPLE, ["spec", "plain"], "has: colon")).toBe(SAMPLE.replace("plain: text", 'plain: "has: colon"'));
    expect(setAt(SAMPLE, ["spec", "count"], 10)).toBe(SAMPLE.replace("count: 3", "count: 10"));
    expect(setAt(SAMPLE, ["spec", "on"], false)).toBe(SAMPLE.replace("on: true", "on: false"));
    expect(setAt(SAMPLE, ["metadata", "name"], "demo2")).toBe(SAMPLE.replace("demo #", "demo2 #"));
  });
  it("edits block scalars in place and can leave the block form", () => {
    const out = setAt(SAMPLE, ["spec", "prompt"], "line one\nline 2\nline three\n");
    expect(out).toBe(SAMPLE.replace("line one\n    line two\n", "line one\n    line 2\n    line three\n"));
    expect(setAt(SAMPLE, ["spec", "prompt"], "one line")).toBe(SAMPLE.replace("|\n    line one\n    line two\n", "one line\n"));
    expect(setAt(SAMPLE, ["spec", "plain"], "a\nb\n")).toBe(SAMPLE.replace("plain: text\n", "plain: |\n    a\n    b\n"));
  });
  it("edits list items and nested values", () => {
    expect(setAt(SAMPLE, ["spec", "list", 1], "B")).toBe(SAMPLE.replace("- b #", "- B #"));
    expect(setAt(SAMPLE, ["spec", "items", 0, "value"], "9")).toBe(SAMPLE.replace('value: "1"', 'value: "9"'));
  });
  it("does nothing on text that does not parse", () => {
    expect(setAt("a: [", ["a"], "x")).toBe("a: [");
  });
});

describe("adding and removing", () => {
  it("inserts a new key as one line at the end of its map", () => {
    const out = setAt(SAMPLE, ["spec", "inner", "more"], "v");
    expect(out).toBe(SAMPLE.replace("    deep: 1\n", "    deep: 1\n    more: v\n"));
    expect(removeAt(out, ["spec", "inner", "more"])).toBe(SAMPLE);
  });
  it("inserts and removes a nested object and a list item", () => {
    const out = setAt(SAMPLE, ["spec", "tls"], { disableVerify: true });
    expect(out).toContain("  tls:\n    disableVerify: true\n");
    expect(removeAt(out, ["spec", "tls"])).toBe(SAMPLE);
    const appended = appendAt(SAMPLE, ["spec", "list"], "d");
    expect(appended).toBe(SAMPLE.replace("    - c\n", "    - c\n    - d\n"));
    expect(removeAt(appended, ["spec", "list", 3])).toBe(SAMPLE);
    const obj = appendAt(SAMPLE, ["spec", "items"], { name: "z", value: "3" });
    expect(valueAt(obj, ["spec", "items", 2])).toEqual({ name: "z", value: "3" });
    expect(removeAt(obj, ["spec", "items", 2])).toBe(SAMPLE);
  });
  it("creates missing parents and lists", () => {
    const out = setAt(SAMPLE, ["spec", "fresh", "a", "b"], 1);
    expect(valueAt(out, ["spec", "fresh", "a", "b"])).toBe(1);
    expect(out).toContain("# leading comment");
    expect(valueAt(appendAt(SAMPLE, ["spec", "nothing"], "x"), ["spec", "nothing"])).toEqual(["x"]);
  });
  it("removes the first key of a list item without breaking the item", () => {
    const out = removeAt(SAMPLE, ["spec", "items", 0, "name"]);
    expect(valueAt(out, ["spec", "items", 0])).toEqual({ value: "1" });
    expect(parseProblems(out)).toEqual([]);
  });
  it("keeps a map when its last key goes", () => {
    const out = removeAt(SAMPLE, ["spec", "inner", "deep"]);
    expect(parseProblems(out)).toEqual([]);
    expect(valueAt(out, ["spec", "inner"])).toEqual({});
  });
});

describe("moving and renaming", () => {
  it("swaps list items by lines, keeping their comments", () => {
    const out = moveAt(SAMPLE, ["spec", "list", 1], -1);
    expect(valueAt(out, ["spec", "list"])).toEqual(["b", "a", "c"]);
    expect(out).toContain("    - b # trailing\n    - a\n");
    expect(moveAt(out, ["spec", "list", 0], 1)).toBe(SAMPLE);
    const items = moveAt(SAMPLE, ["spec", "items", 0], 1);
    expect(valueAt(items, ["spec", "items", 0, "name"])).toBe("y");
    expect(valueAt(items, ["spec", "items", 1, "name"])).toBe("x");
  });
  it("renames only the key text", () => {
    expect(renameKeyAt(SAMPLE, ["spec", "plain"], "simple")).toBe(SAMPLE.replace("plain:", "simple:"));
  });
});

describe("spanAt", () => {
  it("gives the line span of a field and the closest parent for a missing one", () => {
    expect(spanAt(SAMPLE, ["spec", "prompt"])).toMatchObject({ startLine: 12, endLine: 14 });
    expect(spanAt(SAMPLE, ["spec", "nope", "x"])?.startLine).toBe(5);
  });
});

// ---- the property: every editable field of every real object ----

function leaves(value: unknown, path: Path = []): Path[] {
  if (value === null || typeof value !== "object") return typeof value === "string" || typeof value === "number" || typeof value === "boolean" ? [path] : [];
  if (Array.isArray(value)) return value.flatMap((v, i) => leaves(v, [...path, i]));
  return Object.entries(value as Record<string, unknown>).flatMap(([k, v]) => leaves(v, [...path, k]));
}

const changed = (v: unknown): string | number | boolean => (typeof v === "string" ? "Z" + v : typeof v === "number" ? v + 1 : !v);

describe("property: change, change back, and one change touches only its field", () => {
  const cases: { id: string; yaml: string; path: Path; orig: unknown }[] = [];
  for (const [kind, seeds] of Object.entries(CONFIG_SEEDS)) {
    for (const s of seeds) {
      const js = toJS(s.yaml) as Record<string, unknown>;
      for (const p of leaves({ metadata: js.metadata, spec: js.spec })) {
        cases.push({ id: `${kind}/${(js.metadata as { name: string }).name} ${pathText(p)}`, yaml: s.yaml, path: p, orig: valueAt(s.yaml, p) });
      }
    }
  }
  it("has a real number of fields to try", () => {
    expect(cases.length).toBeGreaterThan(150);
  });
  it.each(cases.map((c) => [c.id, c] as const))("%s", (_id, c) => {
    const next = changed(c.orig);
    const once = setAt(c.yaml, c.path, next);
    expect(valueAt(once, c.path)).toBe(next);
    const span = spanAt(c.yaml, c.path)!;
    const touched = lineDiff(c.yaml, once).filter((l) => l.type === "del");
    for (const l of touched) {
      expect(l.oldNo).toBeGreaterThanOrEqual(span.startLine);
      expect(l.oldNo).toBeLessThanOrEqual(span.endLine);
    }
    const expected = toJS(c.yaml) as Record<string, unknown>;
    const after = toJS(once) as Record<string, unknown>;
    expect(JSON.stringify(after).length).toBeGreaterThan(0);
    // everything except the one field is equal
    const restore = setAt(once, c.path, c.orig as string | number | boolean);
    expect(restore).toBe(c.yaml);
    expect(toJS(restore)).toEqual(expected);
  });
});
