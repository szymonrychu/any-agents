import { renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { Session } from "@/api";
import { useActiveTabs } from "./useAgentRoots";

const NOW = Date.now();
const at = (min: number) => new Date(NOW - min * 60_000).toISOString();
function s(id: string, state: string, min: number, extra: Partial<Session> = {}): Session {
  return {
    id, parentId: null, title: id, agent: "a", state, startedBy: { kind: "person", name: "me", at: at(min) }, createdAt: at(min), updatedAt: at(min),
    liveLine: null, queuePosition: null, waitingFor: null, childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [], ...extra,
  };
}

let tree: Session[] = [];
vi.mock("@/api", async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  useSessions: () => ({ data: tree }),
  usePastSessions: () => ({ data: { pages: [{ sessions: [] }] } }),
}));

describe("useActiveTabs", () => {
  it("gives a tab to every needs you, working or queued root, none to a done, failed or archived one, and keeps the open one", () => {
    tree = [
      s("work", "working", 5), s("wait", "queued", 5), s("ask", "needs_you", 5), s("fresh", "done", 30), s("bad", "failed", 5),
      s("gone", "working", 5, { archived: true }), s("p", "done", 5, { childCount: 1 }), s("c", "working", 5, { parentId: "p" }),
    ];
    expect(renderHook(() => useActiveTabs(null)).result.current.map((x) => x.id)).toEqual(["ask", "work", "p", "wait"]);

    tree = [s("work", "working", 5, { archived: true })];
    expect(renderHook(() => useActiveTabs("work")).result.current.map((x) => x.id)).toEqual([]);

    tree = [s("work", "working", 5)];
    const { result, rerender } = renderHook(() => useActiveTabs("work"));
    expect(result.current.map((x) => x.id)).toEqual(["work"]);
    tree = [s("work", "done", 90, { archived: true })];
    rerender();
    expect(result.current.map((x) => x.id)).toEqual(["work"]);
  });

  it("keeps the open session's tab when the tree stops returning it", () => {
    tree = [s("work", "working", 5)];
    const { result, rerender } = renderHook(() => useActiveTabs("work"));
    expect(result.current.map((x) => x.id)).toEqual(["work"]);
    tree = [];
    rerender();
    expect(result.current.map((x) => x.id)).toEqual(["work"]);
  });
});
