import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Session } from "@/api";
import { layoutIds, layoutOf } from "./listModel";
import { useFrozenLayout, useReleaseOnArrival } from "./useFrozenLayout";

const NOW = Date.UTC(2026, 11, 16, 12);

function s(id: string, state: string, i: number): Session {
  const at = new Date(Date.UTC(2026, 11, 16, 10, i)).toISOString();
  return {
    id, parentId: null, title: id, agent: "a", state, startedBy: { kind: "person", name: "me", at }, createdAt: at, updatedAt: at, liveLine: null, queuePosition: null,
    waitingFor: null, childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [],
  };
}

describe("useFrozenLayout", () => {
  it("keeps the list as it was while in use and shows new rows on release", () => {
    const before = layoutOf([s("a", "working", 1)], NOW);
    const after = layoutOf([s("a", "queued", 1), s("b", "working", 2)], NOW);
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

  it("shows the rows that arrive after the person asked for them, at once", () => {
    const before = layoutOf([s("a", "done", 1)], NOW);
    const after = layoutOf([s("a", "done", 1), s("b", "done", 2)], NOW);
    const unchanged = { pages: 1 };
    const { result, rerender } = renderHook(
      ({ live, data }) => {
        const frozen = useFrozenLayout(live, true);
        const ask = useReleaseOnArrival(data, frozen.release);
        return { frozen, ask };
      },
      { initialProps: { live: before, data: unchanged } },
    );
    const first = result.current.frozen.layout;
    act(() => result.current.ask());
    rerender({ live: before, data: unchanged });
    rerender({ live: after, data: unchanged });
    expect(result.current.frozen.layout).toBe(first);
    rerender({ live: after, data: { pages: 2 } });
    expect([...layoutIds(result.current.frozen.layout)].sort()).toEqual(["a", "b"]);
    expect(result.current.frozen.waiting).toEqual([]);
  });
});
