import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Session } from "@/api";
import { layoutIds, layoutOf } from "./listModel";
import { useFrozenLayout } from "./useFrozenLayout";

function s(id: string, state: string, i: number): Session {
  const at = new Date(Date.UTC(2026, 11, 16, 10, i)).toISOString();
  return {
    id, parentId: null, title: id, agent: "a", state, startedBy: { kind: "person", name: "me", at }, createdAt: at, updatedAt: at, liveLine: null, queuePosition: null,
    waitingFor: null, childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [],
  };
}

describe("useFrozenLayout", () => {
  it("keeps the list as it was while in use and shows new rows on release", () => {
    const before = layoutOf([s("a", "working", 1)], 0);
    const after = layoutOf([s("a", "queued", 1), s("b", "working", 2)], 0);
    const { result, rerender } = renderHook(({ live, inUse }) => useFrozenLayout(live, inUse), { initialProps: { live: before, inUse: false } });
    expect(result.current.waiting).toEqual([]);

    rerender({ live: before, inUse: true });
    rerender({ live: after, inUse: true });
    // a stays in its group, b waits
    expect(result.current.layout.groups.map((g) => g.group)).toEqual(["working"]);
    expect([...layoutIds(result.current.layout)]).toEqual(["a"]);
    expect(result.current.waiting).toEqual(["b"]);

    act(() => result.current.release());
    expect([...layoutIds(result.current.layout)].sort()).toEqual(["a", "b"]);
    expect(result.current.waiting).toEqual([]);

    rerender({ live: after, inUse: false });
    expect(result.current.layout).toBe(after);
  });
});
