import { describe, expect, it } from "vitest";
import type { ConfigKind } from "@/api";
import { ago, changedLine, groupKinds, nsFromSegment, objectPath, safeHttpUrl, singular } from "./kinds";
import { statusSentence } from "./parts";

const kind = (id: string, section: string, name = id): ConfigKind => ({ id, kind: name, group: "g", version: "v1", title: id, section, namespaced: true, writable: true });

describe("kinds", () => {
  it("groups the kinds the server lists: kagent, this service, Matrix, secrets", () => {
    const g = groupKinds([kind("matrixrooms", "matrix"), kind("secrets", "console"), kind("webhooks", "console"), kind("modelconfigs", "models"), kind("agents", "agents")]);
    expect(g.map((x) => [x.title, x.kinds.map((k) => k.id)])).toEqual([
      ["kagent", ["agents", "modelconfigs"]],
      ["This service", ["webhooks"]],
      ["Matrix connector", ["matrixrooms"]],
      ["Secrets", ["secrets"]],
    ]);
  });
  it("addresses an object by kind, namespace and name, with - for no namespace", () => {
    expect(objectPath("remotemcpservers", "kagent", "a b")).toBe("/settings/remotemcpservers/kagent/a%20b");
    expect(objectPath("sandboxconfigs", "", "x")).toBe("/settings/sandboxconfigs/-/x");
    expect(nsFromSegment("-")).toBe("");
    expect(singular({ kind: "ModelConfig" })).toBe("Model config");
  });
  it("links a page address only when it is http or https", () => {
    expect(safeHttpUrl("https://example.com/a")).toBe("https://example.com/a");
    expect(safeHttpUrl("javascript:alert(1)")).toBeUndefined();
    expect(safeHttpUrl("//example.com")).toBeUndefined();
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
  it("shows the reason and message of Ready as they are", () => {
    expect(statusSentence({ readiness: "ready", conditions: [] })).toBe("Ready.");
    expect(statusSentence({ readiness: "not_ready", conditions: [{ type: "Ready", status: "False", reason: "Paused", message: "The chat is paused.", lastTransitionTime: "" }] })).toBe("Not ready. Paused: The chat is paused.");
    expect(statusSentence({ readiness: "unknown", conditions: [] })).toBe("Status unknown.");
  });
});
