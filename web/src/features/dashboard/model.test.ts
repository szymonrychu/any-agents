import { describe, expect, it } from "vitest";
import type { AgentOption, AttentionItem, HealthPart, Usage, UsageBucket } from "@/api";
import { decisionOf, expiresIn, headline, hrefOf, laneOf, liveChips, nextDecision, nextPhrase, pageTitle, queueLine, seriesOf, summariseHealth, tokensOf, targetOf } from "./model";

const base = { sessionId: "s1", title: "Rotate token", agent: "infra-coder", since: "2026-12-16T11:00:00Z", expiresAt: null };
const push: AttentionItem = { ...base, id: "a1", kind: "approve_push", changeSetId: "c", approvalId: "ap", headSha: "x", repository: "r", branch: "b", files: 4, additions: 42, deletions: 7 };
const question: AttentionItem = { ...base, id: "a2", kind: "answer_question", agent: "media-agent", approvalId: "aq", question: "Keep 4K originals?" };
const failed: AttentionItem = { ...base, id: "a3", kind: "failed_run", runId: "r1", reason: "Out of memory" };
const trigger: AttentionItem = { ...base, id: "a4", sessionId: null, kind: "failed_trigger", triggerKind: "schedule", triggerId: "sc-backup", runId: "r", message: "Could not start" };
const login: AttentionItem = { ...base, id: "a5", sessionId: null, kind: "connector_login", connector: "gitlab", message: "Token expired" };
const unknown: AttentionItem = { ...base, id: "a6", sessionId: null, kind: "unknown", rawKind: "future" };

describe("dashboard model", () => {
  it("writes the sentence", () => {
    expect(headline(0, true)).toBe("Nothing needs you");
    expect(headline(1, true)).toBe("1 thing needs you");
    expect(headline(2, true)).toBe("2 things need you");
    expect(headline(2, false)).toBe("Cannot reach the server");
  });

  it("puts the state in the tab title", () => {
    expect(pageTitle(0, true)).toBe("Dashboard");
    expect(pageTitle(1, true)).toBe("1 thing needs you - Dashboard");
    expect(pageTitle(2, true)).toBe("2 things need you - Dashboard");
  });

  it("opens the exact place of each kind", () => {
    expect(hrefOf(targetOf(push)!)).toBe("/agents/s1/review");
    expect(hrefOf(targetOf(question)!)).toBe("/agents/s1#decision");
    expect(hrefOf(targetOf(failed)!)).toBe("/agents/s1#error");
    expect(hrefOf(targetOf(trigger)!)).toBe("/schedules/sc-backup");
    expect(hrefOf(targetOf(login)!)).toBe("/settings/RemoteMCPServer/gitlab");
    expect(targetOf(unknown)).toBeNull();
  });

  it("builds a row for each kind", () => {
    const now = Date.parse("2026-12-16T12:00:00Z");
    const d = decisionOf(push, "18 min", now);
    expect(d.kindLabel).toBe("Approve push");
    expect(d.summary).toBe("Rotate token, 4 files");
    expect(d.diff).toEqual({ files: 4, additions: 42, deletions: 7 });
    expect(d.meta).toBe("infra-coder, 18 min");
    expect(decisionOf(question, "3 min", now).summary).toBe('"Keep 4K originals?"');
    expect(decisionOf(trigger, "1 h", now).kindLabel).toBe("Schedule failed");
    expect(decisionOf(unknown, "1 h", now).target).toBeNull();
  });

  it("names the next open decision", () => {
    expect(nextDecision([push, question], "a1")?.id).toBe("a2");
    expect(nextDecision([push], "a1")).toBeNull();
    expect(nextDecision([unknown], null)).toBeNull();
    expect(nextPhrase(question)).toBe("answer media-agent");
  });

  it("marks failures and names the action", () => {
    expect(decisionOf(failed, "1 h", 0).failure).toBe(true);
    expect(decisionOf(push, "1 h", 0).action).toBe("Review changes");
    expect(decisionOf(failed, "1 h", 0).action).toBe("Open run");
  });

  it("says when an expiry is close", () => {
    const now = Date.parse("2026-12-16T12:00:00Z");
    expect(expiresIn("2026-12-17T11:00:00Z", now)).toBe("expires in 23 h");
    expect(expiresIn("2026-12-16T12:20:00Z", now)).toBe("expires in 20 min");
    expect(expiresIn("2027-01-16T12:00:00Z", now)).toBeNull();
    expect(expiresIn(null, now)).toBeNull();
  });

  it("summarises the system", () => {
    const part = (name: string, state: string): HealthPart => ({ name, state, since: "2026-12-14T00:00:00Z", effect: "x" });
    expect(summariseHealth([part("a", "ok")]).ok).toBe(true);
    const s = summariseHealth([part("a", "ok"), part("b", "degraded"), part("c", "down")]);
    expect(s.ok).toBe(false);
    expect(s.broken.map((p) => p.name)).toEqual(["c", "b"]);
    expect(queueLine({ waiting: 0 })).toBe("Nothing waits.");
    expect(queueLine({ waiting: 4 })).toBe("4 waiting.");
  });
});

describe("live agents", () => {
  const agent = (live: Partial<AgentOption["live"]>, ready = true): AgentOption => ({ name: "a", namespace: "agents", description: "", ready, reason: "", warnings: [], live: { queued: 0, running: 0, sessions: 0, ...live } });

  it("puts each agent in the lane of what it does", () => {
    expect(laneOf(agent({}), 2, 0)).toBe("doing");
    expect(laneOf(agent({ running: 1 }), 0, 0)).toBe("doing");
    expect(laneOf(agent({ queued: 3 }), 0, 0)).toBe("waiting");
    expect(laneOf(agent({ running: 1 }), 1, 1)).toBe("blocked");
    expect(laneOf(agent({}, false), 0, 0)).toBe("blocked");
    expect(laneOf(agent({ sessions: 2 }), 0, 0)).toBeNull();
  });

  it("labels a blocked chip with the reason, else Not ready", () => {
    expect(liveChips([{ ...agent({}, false), reason: "Model not found" }], [], [])[0]!.stateLabel).toBe("Model not found");
    expect(liveChips([agent({}, false)], [], [])[0]!.stateLabel).toBe("Not ready");
  });
});

describe("seriesOf", () => {
  const bucket = (sessions: number): UsageBucket => ({ start: "2026-12-16T11:00:00Z", sessions, runsSucceeded: 0, runsFailed: 0, runSeconds: 0, inputTokens: sessions * 10, outputTokens: sessions, cachedTokens: 0, cost: sessions / 2 });
  const usage: Usage = {
    range: "24h",
    stepSeconds: 3600,
    total: [bucket(3)],
    agents: [
      { agent: "ns/a", buckets: [bucket(2)] },
      { agent: "ns/b", buckets: [bucket(1)] },
    ],
    agentsWithoutUsage: [],
    unpricedModels: [],
  };

  it("gives the total, or the buckets of one agent", () => {
    expect(seriesOf(usage)[0]!.sessions).toBe(3);
    expect(seriesOf(usage, "ns/b")[0]!.sessions).toBe(1);
    expect(seriesOf(usage, "ns/none")).toEqual([]);
  });

  it("adds the tokens and the cost of the buckets", () => {
    expect(tokensOf([bucket(2), bucket(1)])).toEqual({ input: 30, output: 3, cost: 1.5 });
  });
});
