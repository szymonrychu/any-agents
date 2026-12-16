import { describe, expect, it } from "vitest";
import { unifiedDiff } from "@/api/mock/fixtures/diff";
import { changedLineCount, findChange, ignoreWhitespaceChanges, inRange, lineOn, parsePatch } from "./patch";
import { foldReason, fileAnchor, splitPath } from "./fold";
import { languageFor } from "./language";

const mk = (a: string, b: string) => unifiedDiff("f.yaml", "f.yaml", a, b).diff;

describe("parsePatch", () => {
  it("parses hunks and finds lines by side", () => {
    const hunks = parsePatch(mk("a\nb\nc\nd\n", "a\nB\nc\nd\ne\n"));
    expect(hunks.length).toBe(1);
    expect(findChange(hunks, "old", 2)?.type).toBe("delete");
    expect(findChange(hunks, "new", 2)?.type).toBe("insert");
    expect(findChange(hunks, "new", 5)?.type).toBe("insert");
    expect(findChange(hunks, "old", 5)).toBeNull();
    const normal = findChange(hunks, "new", 3)!;
    expect(lineOn(normal, "old")).toBe(3);
    expect(changedLineCount(hunks)).toBe(3);
  });

  it("gives nothing for empty or broken text", () => {
    expect(parsePatch("")).toEqual([]);
    expect(parsePatch(null)).toEqual([]);
    expect(parsePatch("not a diff")).toEqual([]);
  });

  it("knows a range", () => {
    const hunks = parsePatch(mk("a\nb\nc\n", "a\nx\ny\nc\n"));
    const c = findChange(hunks, "new", 3)!;
    expect(inRange(c, { path: "f", side: "new", line: 3, startLine: 2 })).toBe(true);
    expect(inRange(c, { path: "f", side: "new", line: 2 })).toBe(false);
    expect(inRange(c, { path: "f", side: "old", line: 3 })).toBe(false);
  });
});

describe("ignoreWhitespaceChanges", () => {
  it("turns indentation-only changes into unchanged lines and keeps numbers", () => {
    const hunks = parsePatch(mk("a\n  b\nc\nz\n", "a\n    b\nc\ny\n"));
    const out = ignoreWhitespaceChanges(hunks);
    expect(findChange(out, "new", 2)?.type).toBe("normal");
    expect(findChange(out, "old", 2)?.type).toBe("normal");
    expect(findChange(out, "new", 4)?.type).toBe("insert");
    expect(findChange(out, "old", 4)?.type).toBe("delete");
    expect(changedLineCount(out)).toBe(2);
  });

  it("drops hunks that only changed white space", () => {
    const hunks = parsePatch(mk("a\n  b\nc\n", "a\n b\nc\n"));
    expect(ignoreWhitespaceChanges(hunks)).toEqual([]);
  });

  it("keeps the order of unmatched lines", () => {
    const hunks = parsePatch(mk("k: 1\n  x: 1\nz: 2\n", "k: 2\n    x: 1\nw: 3\n"));
    const out = ignoreWhitespaceChanges(hunks);
    const kinds = out[0]!.changes.map((c) => c.type);
    expect(kinds).toEqual(["delete", "insert", "normal", "delete", "insert"]);
  });
});

describe("fold and paths", () => {
  const f = { path: "a/b.txt", additions: 1, deletions: 1 };
  it("explains why a file starts folded", () => {
    expect(foldReason(f)).toBeNull();
    expect(foldReason({ ...f, binary: true })).toBe("Binary file");
    expect(foldReason({ ...f, generated: true })).toBe("Generated file");
    expect(foldReason({ ...f, status: "deleted" })).toBe("Deleted file");
    expect(foldReason({ ...f, additions: 400, deletions: 101 })).toBe("Large change, 501 lines");
    expect(foldReason({ ...f, tooLarge: true })).toBe("Too large to show");
  });
  it("splits and anchors paths", () => {
    expect(splitPath("a/b/c.yaml")).toEqual({ dir: "a/b/", name: "c.yaml" });
    expect(splitPath("c.yaml")).toEqual({ dir: "", name: "c.yaml" });
    expect(fileAnchor("a/b c.yaml")).toBe("diff-file-a_b_c_yaml");
  });
  it("picks a language from the path", () => {
    expect(languageFor("x/deploy.yaml.gotmpl")).toBe("yaml");
    expect(languageFor("Dockerfile")).toBe("docker");
    expect(languageFor("README")).toBeNull();
    expect(languageFor("a.tf")).toBe("hcl");
  });
});
