import { describe, expect, it } from "vitest";
import { rowText, sortRows } from "./rows";
import type { TriggerRow } from "./rows";

const NOW = Date.parse("2026-12-16T12:00:00Z");
const last = (word: string, failed = false) => ({ at: "2026-12-16T10:00:00Z", word, shape: failed ? "failed" : "done", failed });
const row = (name: string, l: TriggerRow["last"], extra: Partial<TriggerRow> = {}): TriggerRow => ({ name, on: true, agents: ["reviewer"], readOnly: false, last: l, ...extra });

describe("rows", () => {
  it("puts failed ones first, then sorts by name", () => {
    expect(sortRows([row("b", last("accepted")), row("c", last("failed", true)), row("a", null)]).map((r) => r.name)).toEqual(["c", "a", "b"]);
  });

  it("says agents, state and when, and flags read only", () => {
    expect(rowText(row("a", last("accepted")), NOW)).toBe("reviewer, accepted 2 h ago");
    expect(rowText(row("a", null), NOW)).toBe("reviewer, nothing yet");
    expect(rowText(row("a", last("failed", true), { on: false, readOnly: true }), NOW)).toBe("reviewer, off, read only");
    expect(rowText(row("s", last("done"), { nextAt: Date.parse("2026-12-17T05:30:00Z"), tz: "Europe/Berlin" }), NOW)).toBe("reviewer, next tomorrow 06:30");
  });
});
