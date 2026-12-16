import { describe, expect, it } from "vitest";
import type { ChangeSet, TranscriptItem } from "@/api";
import { buildRows, bucketOf, callLabel, deliveryHint, helperLabel, pendingDecision, summariseCalls } from "./transcript";
import type { ToolCallItem } from "./transcript";

const t0 = Date.parse("2026-12-16T10:00:00Z");
const iso = (s: number) => new Date(t0 + s * 1000).toISOString();

function call(id: string, name: string, input: Record<string, unknown> = {}, state: "running" | "done" | "failed" = "done", start = 0, end = 3): ToolCallItem {
  return { id, at: iso(start), kind: "tool_call", callId: `c-${id}`, name, input, output: state === "running" ? null : "ok", state, startedAt: iso(start), endedAt: state === "running" ? null : iso(end) };
}
const text = (id: string): TranscriptItem => ({ id, at: iso(0), kind: "agent_text", text: "hi", streaming: false });

describe("transcript rows", () => {
  it("folds runs of tool calls and keeps messages and helpers apart", () => {
    const items: TranscriptItem[] = [text("m1"), call("a", "Read"), call("b", "Bash"), call("h", "Agent", { description: "Check consumers" }), call("c", "Edit"), text("m2")];
    const rows = buildRows(items);
    expect(rows.map((r) => r.kind)).toEqual(["message", "tools", "helper", "tools", "message"]);
    const first = rows[1]!;
    expect(first.kind === "tools" && first.calls.map((c) => c.id)).toEqual(["a", "b"]);
    expect(first.id).toBe("tools:a");
  });

  it("keeps the id of a run steady while it grows", () => {
    const a = buildRows([call("a", "Read")])[0]!;
    const b = buildRows([call("a", "Read"), call("b", "Read")])[0]!;
    expect(a.id).toBe(b.id);
  });

  it("shows unknown kinds as unknown rows", () => {
    const rows = buildRows([{ id: "u", at: iso(0), kind: "unknown", rawKind: "x" } as TranscriptItem]);
    expect(rows[0]!.kind).toBe("unknown");
  });

  it("summarises in plain words", () => {
    const calls = [call("1", "Read", {}, "done", 0, 10), call("2", "Read", {}, "done", 10, 20), call("3", "Bash", {}, "done", 20, 80), call("4", "mcp__rag__search", {}, "failed", 80, 80)];
    expect(summariseCalls(calls, t0)).toBe("Looked at 2 files, ran 1 command, used 1 connector tool, 1 failed, 1 min 20 s");
    expect(summariseCalls([call("1", "Edit", {}, "running", 0)], t0 + 5000)).toBe("Changed 1 file, 5 s, still running");
    expect(summariseCalls([], t0)).toBe("Tool calls");
  });

  it("labels calls and helpers", () => {
    expect(callLabel({ name: "Bash", input: { command: "ls", description: "List files" } })).toBe("List files");
    expect(callLabel({ name: "Read", input: { file_path: "a.go" } })).toBe("Read a.go");
    expect(callLabel({ name: "mcp__rag__search", input: {} })).toBe("rag: search");
    expect(callLabel({ name: "mcp__claude_ai_x__get_item", input: {} })).toBe("claude ai x: get item");
    expect(helperLabel(call("h", "Agent", { description: "Check consumers" }))).toBe("Check consumers");
    expect(helperLabel(call("h", "Agent", {}))).toBe("a task");
    expect(bucketOf("Whatever")).toBe("other");
  });

  it("finds what waits for the person", () => {
    const q: TranscriptItem = { id: "q", at: iso(0), kind: "question", question: { id: "qq", question: "?", options: [], multiple: false, allowFreeText: true, answer: null } };
    const ap: TranscriptItem = { id: "ap", at: iso(0), kind: "approval_request", approvalId: "x", tools: [], decision: null };
    const cs = { status: "open" } as ChangeSet;
    const s = { state: "needs_you", waitingFor: "approve_tool" };
    expect(pendingDecision(s, [q, ap], cs)?.kind).toBe("approval");
    expect(pendingDecision({ state: "needs_you", waitingFor: "approve_push" }, [q], cs)?.kind).toBe("push");
    expect(pendingDecision({ state: "working", waitingFor: null }, [], cs)).toBeNull();
    const answered: TranscriptItem = { ...q, question: { ...(q as Extract<TranscriptItem, { kind: "question" }>).question, answer: ["x"] } } as TranscriptItem;
    expect(pendingDecision({ state: "working", waitingFor: null }, [answered], null)).toBeNull();
  });

  it("says what happens to a message", () => {
    expect(deliveryHint("working")).toContain("after its current step");
    expect(deliveryHint("queued")).toContain("waits");
    expect(deliveryHint("done")).toContain("continues");
  });
});
