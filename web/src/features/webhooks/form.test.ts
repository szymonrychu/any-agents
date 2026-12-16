import { describe, expect, it } from "vitest";
import type { Webhook } from "@/api";
import { countText, parseCount } from "../triggers/format";
import { formOf, inputOf, signatureOptions, statusLine, validate } from "./form";

const NOW = Date.parse("2026-12-16T12:00:00Z");
const hook = (patch: Partial<Webhook> = {}): Webhook => ({
  id: "wh", name: "github", url: "https://x/hooks/github", signature: "hmac-sha256", enabled: true, agent: "reviewer", prompt: "Look at {{url}}", variables: ["url"],
  maxRunsPerDay: 8, secretRotatedAt: "2026-11-01T00:00:00Z", lastRun: null, version: 3, ...patch,
});

describe("webhook form", () => {
  it("takes the form from the webhook and puts it back with the version it came from", () => {
    const w = hook();
    const f = formOf(w);
    expect(inputOf(f, w.enabled, 3)).toEqual({ name: "github", signature: "hmac-sha256", enabled: true, agent: "reviewer", prompt: "Look at {{url}}", maxRunsPerDay: 8, baseVersion: 3 });
    expect(inputOf(f, false)).not.toHaveProperty("baseVersion");
  });

  it("names what is wrong", () => {
    expect(validate(formOf(hook()))).toEqual({});
    expect(validate({ ...formOf(hook()), name: " ", agent: "", prompt: "", maxRunsPerDay: 0 })).toEqual({
      name: "Give it a name.",
      agent: "Pick an agent.",
      prompt: "Write what the agent should do.",
      maxRunsPerDay: "Use a whole number, 1 or more.",
    });
    expect(validate({ ...formOf(hook()), maxRunsPerDay: 2.5 }).maxRunsPerDay).toBeDefined();
    expect(validate({ ...formOf(hook()), maxRunsPerDay: parseCount("") }).maxRunsPerDay).toBeDefined();
  });

  it("keeps an unknown signature method in the menu", () => {
    expect(signatureOptions("hmac-sha256").map((o) => o.value)).toEqual(["hmac-sha256", "token", "none"]);
    expect(signatureOptions("rsa").at(-1)).toEqual({ value: "rsa", label: "Unknown (rsa)" });
  });

  it("says in one line how it stands", () => {
    expect(statusLine(hook(), NOW)).toBe("On. No runs yet.");
    const run = { id: "r", triggerId: "wh", triggerKind: "webhook" as const, at: "2026-12-16T10:00:00Z", state: "succeeded", sessionId: null, message: null };
    expect(statusLine(hook({ enabled: false, lastRun: run }), NOW)).toBe("Off. Last run 2 h ago, done.");
  });

  it("round trips counts through text", () => {
    expect(countText(parseCount("12"))).toBe("12");
    expect(countText(parseCount(""))).toBe("");
  });
});
