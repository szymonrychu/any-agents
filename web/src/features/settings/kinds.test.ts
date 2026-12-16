import { describe, expect, it } from "vitest";
import { ago, changedLine, entryForKind, entryForSlug, listSlug, objectPath } from "./kinds";
import { statusSentence } from "./parts";

describe("kinds", () => {
  it("maps slugs and kinds, with agents listed under agent templates", () => {
    expect(entryForSlug("models")?.kind).toBe("ModelConfig");
    expect(entryForKind("Agent")?.slug).toBe("agents");
    expect(listSlug("agents")).toBe("agent-templates");
    expect(objectPath("RemoteMCPServer", "a b")).toBe("/settings/mcp-servers/a%20b");
    expect(entryForSlug("nope")).toBeUndefined();
  });
  it("says who changed an object and when", () => {
    const now = Date.parse("2026-12-16T12:00:00Z");
    expect(ago("2026-12-16T11:59:30Z", now)).toBe("just now");
    expect(ago("2026-12-16T11:58:00Z", now)).toBe("2 minutes ago");
    expect(changedLine({ kind: "mcp", name: "helper session", at: "2026-12-16T11:59:00Z" }, now)).toBe("Changed over MCP 1 minute ago");
    expect(changedLine({ kind: "person", name: "Sam", at: "2026-12-16T09:00:00Z" }, now)).toBe("Changed by Sam 3 hours ago");
    expect(changedLine(undefined)).toBe("Changed outside the console");
  });
});

describe("status line", () => {
  it("is plain words from the conditions", () => {
    expect(statusSentence({ readiness: "ready", conditions: [] })).toBe("Ready.");
    expect(statusSentence({ readiness: "not_ready", conditions: [{ type: "Ready", status: "False", reason: "x", message: "waiting for the snapshot.", lastTransitionTime: "" }] })).toBe("Not ready: waiting for the snapshot.");
    expect(statusSentence({ readiness: "unknown", conditions: [] })).toBe("Status unknown.");
  });
});
