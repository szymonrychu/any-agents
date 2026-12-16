import { describe, expect, it } from "vitest";
import type { Schedule } from "@/api";
import { formOf, inputOf, nextRun, statusLine, timeWords, validate } from "./form";

const NOW = Date.parse("2026-12-16T12:00:00Z");
const sched = (patch: Partial<Schedule> = {}): Schedule => ({
  id: "sc", name: "weekly rotation", cron: "30 6 * * *", timezone: "Europe/Berlin", humanTime: "x", enabled: true, agent: "implementor", prompt: "Rotate it on {{date}}", variables: ["date"],
  maxConcurrent: 1, nextRuns: [], lastRun: null, version: 2, ...patch,
});

describe("schedule form", () => {
  it("puts the form back with a clean cron and the version it came from", () => {
    const f = { ...formOf(sched()), cron: "  30   6 * * * " };
    expect(inputOf(f, true, 2)).toMatchObject({ cron: "30 6 * * *", baseVersion: 2, enabled: true });
  });

  it("names what is wrong, the cron and the zone included", () => {
    expect(validate(formOf(sched()))).toEqual({});
    const bad = validate({ ...formOf(sched()), cron: "61 6 * * *", timezone: "Mars/Olympus", maxConcurrent: 0, name: "" });
    expect(Object.keys(bad).sort()).toEqual(["cron", "maxConcurrent", "name", "timezone"]);
    expect(bad.cron).toContain("minute");
  });

  it("says the time in plain words, or keeps the cron", () => {
    expect(timeWords("30 6 * * *")).toBe("Every day at 06:30");
    expect(timeWords("*/5 * * * *")).toBe("Cron */5 * * * *");
  });

  it("works the next run out here, in the zone of the schedule", () => {
    expect(nextRun(sched(), NOW)).toBe(Date.parse("2026-12-17T05:30:00Z"));
    expect(nextRun(sched({ enabled: false }), NOW)).toBeNull();
    expect(nextRun(sched({ cron: "nope" }), NOW)).toBeNull();
  });

  it("says in one line how it stands", () => {
    expect(statusLine(sched(), NOW)).toBe("On. No runs yet. Next run tomorrow 06:30");
    const run = { id: "r", triggerId: "sc", triggerKind: "schedule" as const, at: "2026-12-16T10:00:00Z", state: "succeeded", sessionId: null, message: null };
    expect(statusLine(sched({ lastRun: run }), NOW)).toBe("On. Last run 2 h ago, done. Next run tomorrow 06:30");
    expect(statusLine(sched({ lastRun: run, enabled: false }), NOW)).toBe("Off. Last run 2 h ago, done. It does not run until you turn it on.");
    expect(statusLine(sched({ cron: "0 6 31 2 *" }), NOW)).toContain("No next run could be worked out");
  });
});
