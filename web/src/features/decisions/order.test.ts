import { describe, expect, it } from "vitest";
import type { AttentionItem } from "@/api";
import { orderDecisions } from "./order";

const base = { sessionId: "s1", title: "t", agent: "a", expiresAt: null };
const at = (h: number) => `2026-12-16T${String(h).padStart(2, "0")}:00:00Z`;
const push = { ...base, id: "push", since: at(9), kind: "approve_push", changeSetId: "c", approvalId: "ap", headSha: "x", repository: "r", branch: "b", files: 1, additions: 1, deletions: 1 } as AttentionItem;
const tool = { ...base, id: "tool", since: at(10), kind: "approve_tool", tools: ["x"] } as unknown as AttentionItem;
const question = { ...base, id: "question", since: at(8), kind: "answer_question", approvalId: "aq", question: "?" } as AttentionItem;
const login = { ...base, id: "login", sessionId: null, since: at(7), kind: "connector_login", connector: "gitlab", message: "m" } as AttentionItem;
const failedSession = { ...base, id: "fs", since: at(1), kind: "failed_run", runId: "r1", reason: "r" } as AttentionItem;
const failedTrigger = { ...base, id: "ft", sessionId: null, since: at(0), kind: "failed_trigger", triggerKind: "schedule", triggerId: "t", runId: "r", message: "m" } as AttentionItem;
const unknown = { ...base, id: "u", sessionId: null, since: at(0), kind: "unknown", rawKind: "x" } as AttentionItem;

describe("orderDecisions", () => {
  it("puts push, tool, question and login first, oldest first, then failures oldest first", () => {
    const out = orderDecisions([failedSession, tool, unknown, push, failedTrigger, login, question]);
    expect(out.map((a) => a.id)).toEqual(["login", "question", "push", "tool", "ft", "fs", "u"]);
  });

  it("does not change its input", () => {
    const input = [tool, push];
    orderDecisions(input);
    expect(input.map((a) => a.id)).toEqual(["tool", "push"]);
  });
});
