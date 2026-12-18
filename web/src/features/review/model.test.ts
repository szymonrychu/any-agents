import { describe, expect, it } from "vitest";
import type { AttentionItem, ChangeSet } from "@/api";
import { sameRead, ago, decidedSentence, isFolded, newCommits, nextAfter, nextDecision, plural, progressText, sendBackLabel, targetTitle, targetWords, viewedPaths } from "./model";

const cs = (over: Partial<ChangeSet> = {}): ChangeSet => ({
  id: "cs", sessionId: "s", version: 2, repository: "example-org/deploy", branch: "rotate-registry", targetBranch: "main", title: "t",
  commits: [{ sha: "a", message: "m", author: "x", at: "2026-12-16T11:00:00Z" }, { sha: "b", message: "m", author: "x", at: "2026-12-16T11:01:00Z" }],
  headSha: "b", baseSha: "z", upstreamSha: "z", approvalId: "ap", files: [], additions: 1, deletions: 1, state: "pending", forge: false, force: false, lost: null, pushError: null, checks: [], hidden: { count: 0, places: [] }, warnings: [], warningTotals: [], ...over,
});

describe("words", () => {
  it("names the target", () => {
    expect(targetWords(cs())).toBe("Pushes 2 commits to example-org/deploy, branch rotate-registry");
    expect(targetWords(cs({ commits: [cs().commits[0]!] }))).toBe("Pushes 1 commit to example-org/deploy, branch rotate-registry");
  });
  it("labels send back", () => {
    expect(sendBackLabel(0, false)).toBe("Send back");
    expect(sendBackLabel(2, false)).toBe("Send back (2 comments)");
    expect(sendBackLabel(1, false)).toBe("Send back (1 comment)");
    expect(sendBackLabel(2, true)).toBe("Sending back");
  });
  it("reads progress and plurals", () => {
    expect(progressText(1, 4)).toBe("1 of 4 viewed");
    expect(plural(1, "file")).toBe("1 file");
    expect(plural(3, "file")).toBe("3 files");
  });
  it("says how long ago", () => {
    const now = Date.parse("2026-12-16T12:00:00Z");
    expect(ago("2026-12-16T11:59:50Z", now)).toBe("just now");
    expect(ago("2026-12-16T11:58:00Z", now)).toBe("2 minutes ago");
    expect(ago("2026-12-16T09:00:00Z", now)).toBe("3 hours ago");
  });
  it("says who decided", () => {
    const now = Date.parse("2026-12-16T12:00:00Z");
    const at = "2026-12-16T11:58:00Z";
    expect(decidedSentence(cs({ state: "pushed", decidedBy: { kind: "mcp", name: "helper session", at } }), now)).toBe("Approved and pushed by helper session over MCP, 2 minutes ago.");
    expect(decidedSentence(cs({ state: "rejected", decidedBy: { kind: "person", name: "Alex", at } }), now)).toBe("Sent back by you, 2 minutes ago.");
    expect(decidedSentence(cs({ state: "pushed" }), now)).toBe("Approved and pushed elsewhere.");
  });
});

describe("versions and viewed", () => {
  it("counts commits added since what is shown", () => {
    const shown = cs();
    expect(newCommits(shown, shown)).toBe(0);
    const live = cs({ headSha: "c", commits: [...shown.commits, { sha: "c", message: "m", author: "x", at: "2026-12-16T11:02:00Z" }] });
    expect(newCommits(shown, live)).toBe(1);
    expect(newCommits(shown, cs({ headSha: "q", commits: [shown.commits[0]!] }))).toBe(1);
  });
  it("keeps viewed only for the head on screen", () => {
    const review = { sessionId: "s", changeSetId: "c", comments: [], viewed: [{ path: "a", headSha: "b" }, { path: "c", headSha: "old" }] };
    expect([...viewedPaths(review, "b")]).toEqual(["a"]);
    expect(viewedPaths(undefined, "b").size).toBe(0);
  });
  it("folds by choice, then viewed, then reason", () => {
    const f = { path: "a", oldPath: "a", status: "modified", additions: 1, deletions: 1, binary: true, generated: false, tooLarge: false, lfs: null };
    expect(isFolded(f, new Set(), {})).toBe(true);
    expect(isFolded(f, new Set(), { a: false })).toBe(false);
    expect(isFolded({ ...f, binary: false }, new Set(["a"]), {})).toBe(true);
    expect(isFolded({ ...f, binary: false }, new Set(), {})).toBe(false);
  });
  it("never folds a generated file by itself", () => {
    expect(isFolded({ path: "a", oldPath: "a", status: "modified", additions: 1, deletions: 1, binary: false, generated: true, tooLarge: false, lfs: null }, new Set(), {})).toBe(false);
  });
  it("finds the next file", () => {
    expect(nextAfter([{ path: "a" }, { path: "b" }], "a")).toBe("b");
    expect(nextAfter([{ path: "a" }, { path: "b" }], "b")).toBeNull();
  });
});

describe("next decision", () => {
  const base = { id: "x", title: "T", since: "", expiresAt: null };
  const items: AttentionItem[] = [
    { ...base, kind: "approve_push", sessionId: "s", agent: "infra-coder", changeSetId: "c", approvalId: "ap", headSha: "h", repository: "r", branch: "b", files: 1, additions: 1, deletions: 1 },
    { ...base, kind: "answer_question", sessionId: "s2", agent: "media-agent", approvalId: "aq", question: "?" },
  ];
  it("skips this session and names the next", () => {
    expect(nextDecision(items, "s")).toEqual({ label: "Next: answer media-agent", to: "/agents/$sessionId", params: { sessionId: "s2" } });
    expect(nextDecision(items.slice(0, 1), "s")).toBeNull();
  });
  it("puts what holds an agent up before failures, oldest first", () => {
    const failed: AttentionItem = { ...base, id: "f", since: "2026-01-01T00:00:00Z", kind: "failed_run", runId: "r1", sessionId: "s3", agent: "old-failure", reason: "x" };
    const q1: AttentionItem = { ...base, id: "q1", since: "2026-02-02T00:00:00Z", kind: "answer_question", sessionId: "s4", agent: "newer", approvalId: "aq", question: "?" };
    const q2: AttentionItem = { ...base, id: "q2", since: "2026-02-01T00:00:00Z", kind: "approve_tool", sessionId: "s5", agent: "older", approvalId: "a", tools: [] };
    expect(nextDecision([failed, q1, q2], "s")?.label).toBe("Next: approve for older");
    expect(nextDecision([failed], "s")?.label).toBe("Next: look at old-failure");
  });
});

describe("range", () => {
  const t = { path: "p", side: "new" as const, line: 10 };
  it("titles", () => {
    expect(targetTitle(t)).toBe("line 10");
    expect(targetTitle({ ...t, side: "old" })).toBe("removed line 10");
  });
});

describe("viewed on a new head", () => {
  it("carries over only a file whose patch was read before and is equal", () => {
    expect(sameRead("a", "a")).toBe(true);
    expect(sameRead("a", "b")).toBe(false);
    expect(sameRead(undefined, "a")).toBe(false);
    expect(sameRead(null, null)).toBe(false);
  });
});
