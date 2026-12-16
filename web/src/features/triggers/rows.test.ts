import { describe, expect, it } from "vitest";
import type { TriggerRun } from "@/api";
import { rowText, sortRows } from "./rows";
import type { TriggerRow } from "./rows";

const NOW = Date.parse("2026-12-16T12:00:00Z");
const run = (state: string, at = "2026-12-16T10:00:00Z"): TriggerRun => ({ id: "r", triggerId: "t", triggerKind: "webhook", at, state, sessionId: null, message: null });
const row = (name: string, lastRun: TriggerRun | null, extra: Partial<TriggerRow> = {}): TriggerRow => ({ id: name, name, enabled: true, agent: "reviewer", lastRun, ...extra });

describe("sortRows", () => {
  it("puts failed last runs first, then sorts by name", () => {
    const sorted = sortRows([row("b", run("succeeded")), row("c", run("failed")), row("a", null), row("A2", run("failed"))]);
    expect(sorted.map((r) => r.name)).toEqual(["A2", "c", "a", "b"]);
  });

  it("orders names without regard to case and with numbers as numbers", () => {
    expect(sortRows([row("hook 10", null), row("Hook 2", null)]).map((r) => r.name)).toEqual(["Hook 2", "hook 10"]);
  });

  it("leaves its input alone", () => {
    const input = [row("b", null), row("a", null)];
    sortRows(input);
    expect(input.map((r) => r.name)).toEqual(["b", "a"]);
  });
});

describe("rowText", () => {
  it("says the agent and when the last run was, for a webhook", () => {
    expect(rowText(row("a", run("succeeded")), NOW)).toBe("reviewer, 2 h ago");
    expect(rowText(row("a", null), NOW)).toBe("reviewer, never ran");
  });

  it("says off, and nothing else, when it is off", () => {
    expect(rowText(row("a", run("succeeded"), { enabled: false }), NOW)).toBe("reviewer, off");
  });

  it("says failed with its age only when the last run failed", () => {
    expect(rowText(row("a", run("failed")), NOW)).toBe("reviewer, failed 2 h ago");
  });

  it("gives schedules their next run in the zone of the schedule, and none while off", () => {
    const next = Date.parse("2026-12-17T05:30:00Z");
    expect(rowText(row("s", run("succeeded"), { nextAt: next, tz: "Europe/Berlin" }), NOW)).toBe("reviewer, next tomorrow 06:30");
    expect(rowText(row("s", run("failed"), { nextAt: next, tz: "Europe/Berlin" }), NOW)).toBe("reviewer, failed 2 h ago, next tomorrow 06:30");
    expect(rowText(row("s", null, { nextAt: next, tz: "Europe/Berlin", enabled: false }), NOW)).toBe("reviewer, off");
  });

  it("names an unknown run state without failing", () => {
    expect(rowText(row("a", run("exploded")), NOW)).toBe("reviewer, in an unknown state 2 h ago");
  });
});
