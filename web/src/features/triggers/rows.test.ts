import { describe, expect, it } from "vitest";
import { sortRows } from "./rows";
import type { TriggerRow } from "./rows";

const last = (word: string, failed = false) => ({ at: "2026-12-16T10:00:00Z", word, shape: failed ? "failed" : "done", failed });
const row = (name: string, l: TriggerRow["last"], extra: Partial<TriggerRow> = {}): TriggerRow => ({ name, on: true, agents: ["reviewer"], readOnly: false, last: l, ...extra });

describe("rows", () => {
  it("puts failed ones first, then sorts by name", () => {
    expect(sortRows([row("b", last("accepted")), row("c", last("failed", true)), row("a", null)]).map((r) => r.name)).toEqual(["c", "a", "b"]);
  });
});
