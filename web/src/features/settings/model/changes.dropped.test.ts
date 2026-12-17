import { describe, expect, it } from "vitest";
import { droppedFields } from "./changes";

describe("a save that lost fields", () => {
  it("names the sent fields the saved object does not have", () => {
    const sent = "spec:\n  a: 1\n  nested:\n    x: 1\n    y: 2\n  gone: true\n";
    const saved = "spec:\n  a: 1\n  nested:\n    x: 1\n  extra: 3\n";
    expect(droppedFields(sent, saved)).toEqual(["spec.nested.y", "spec.gone"]);
    expect(droppedFields(sent, sent)).toEqual([]);
  });
});
