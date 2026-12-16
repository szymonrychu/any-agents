import { describe, expect, it } from "vitest";
import { age, ago, clock, duration, mostUrgent, plural, shapeState, startedByText, stateChangeText, stateWord } from "./format";

const base = Date.parse("2026-12-16T12:00:00Z");
const before = (ms: number) => new Date(base - ms).toISOString();

describe("format", () => {
  it("maps session states to shape states and words", () => {
    expect(shapeState("needs_you")).toBe("needs-you");
    expect(shapeState("working")).toBe("working");
    expect(shapeState("brand_new")).toBe("unknown");
    expect(stateWord("queued")).toBe("Waiting in queue");
    expect(stateWord("???")).toBe("Unknown");
  });

  it("finds the most urgent state", () => {
    expect(mostUrgent(["done", "working", "needs_you"])).toBe("needs_you");
    expect(mostUrgent(["done", "stopped"])).toBe("stopped");
    expect(mostUrgent([])).toBeNull();
  });

  it("writes ages in plain words", () => {
    expect(ago(before(10_000), base)).toBe("just now");
    expect(ago(before(3 * 60_000), base)).toBe("3 min ago");
    expect(ago(before(5 * 3600_000), base)).toBe("5 h ago");
    expect(ago(before(3 * 86400_000), base)).toBe("3 d ago");
    expect(age(before(3 * 60_000), base)).toBe("3 min");
    expect(age(before(1000), base)).toBe("now");
    expect(ago("not a date", base)).toBe("");
  });

  it("writes durations", () => {
    expect(duration(45_000)).toBe("45 s");
    expect(duration(80_000)).toBe("1 min 20 s");
    expect(duration(120_000)).toBe("2 min");
    expect(duration(3 * 3600_000 + 5 * 60_000)).toBe("3 h 5 min");
  });

  it("pads the clock and pluralises", () => {
    expect(clock(new Date(2026, 0, 1, 9, 5).getTime())).toBe("09:05");
    expect(plural(1, "file")).toBe("1 file");
    expect(plural(2, "file")).toBe("2 files");
    expect(plural(0, "child", "children")).toBe("0 children");
  });

  it("names who started a session", () => {
    expect(startedByText({ kind: "person", name: "x" })).toBe("you");
    expect(startedByText({ kind: "schedule", name: "weekly rotation" })).toBe('schedule "weekly rotation"');
    expect(startedByText({ kind: "mcp", name: "implementor" })).toBe("implementor over MCP");
  });
});

describe("state change line", () => {
  const sys = { kind: "system", name: "kagent" };
  const at = "2026-12-16T12:23:00";
  it("reads like a sentence, not a log", () => {
    expect(stateChangeText("working", "needs_you", sys, at)).toBe("Waiting for you since 12:23");
    expect(stateChangeText("needs_you", "working", sys, at)).toBe("Started working again, 12:23");
    expect(stateChangeText("queued", "working", sys, at)).toBe("Started working, 12:23");
  });
  it("names the actor only for a person, MCP or git", () => {
    expect(stateChangeText("working", "stopped", { kind: "person", name: "me" }, at)).toBe("Stopped, 12:23, by you");
    expect(stateChangeText("working", "done", { kind: "schedule", name: "x" }, at)).toBe("Finished, 12:23");
  });
});
