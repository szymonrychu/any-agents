import { describe, expect, it } from "vitest";
import type { Session } from "@/api";
import { activeRoots, applyFilters, belowText, defaultOpen, flatten, groupOf, layoutIds, layoutOf, mergePast, newIds, NO_FILTERS, rowLine, sortRoots } from "./listModel";

const H = 3_600_000;
const MIN = 60_000;
const NOW = Date.UTC(2026, 11, 16, 12);
let n = 0;
function s(id: string, state: string, extra: Partial<Session> = {}): Session {
  n += 1;
  const at = new Date(Date.UTC(2026, 11, 16, 10, n)).toISOString();
  return {
    id, parentId: null, title: `Title ${id}`, agent: "implementor", state, startedBy: { kind: "person", name: "me", at }, createdAt: at, updatedAt: at,
    liveLine: null, queuePosition: null, waitingFor: null, childCount: 0, archived: false, failure: null, project: null, runId: null, subagents: [], ...extra,
  };
}
const byId = (list: Session[]) => new Map(list.map((x) => [x.id, x]));
const none = { sessions: new Map<string, boolean>(), collapsedGroups: new Set<never>() };

describe("agents list model", () => {
  it("puts a parent in the group of the most urgent state below it", () => {
    expect(groupOf(["done", "needs_you"])).toBe("needs-you");
    expect(groupOf(["done", "working"])).toBe("working");
    expect(groupOf(["done", "queued"])).toBe("queued");
    expect(groupOf(["done", "failed"])).toBeNull();
  });

  it("groups roots and nests children, with a parent open when a child needs you", () => {
    const list = [s("a", "done"), s("a1", "needs_you", { parentId: "a" }), s("b", "working"), s("b1", "done", { parentId: "b" }), s("c", "queued")];
    const layout = layoutOf(list, NOW);
    expect(layout.groups.map((g) => g.group)).toEqual(["needs-you", "working", "queued"]);
    const rows = flatten(layout, byId(list), none);
    expect(rows.map((r) => r.key)).toEqual(["g:needs-you", "s:a", "s:a1", "g:working", "s:b", "g:queued", "s:c"]);
    const b = rows.find((r) => r.key === "s:b")!;
    expect(b.expanded).toBe(false);
    expect(b.below).toEqual({ count: 1, urgent: "done", urgentCount: 1 });
    expect(rows.find((r) => r.key === "s:a1")!.level).toBe(3);
    expect(defaultOpen(layout.groups[0]!.roots[0]!, byId(list))).toBe(true);
  });

  it("lets the person open, close and fold groups", () => {
    const list = [s("b", "working"), s("b1", "working", { parentId: "b" }), s("q", "queued")];
    const layout = layoutOf(list, NOW);
    const open =flatten(layout, byId(list), { sessions: new Map([["b", true]]), collapsedGroups: new Set() });
    expect(open.map((r) => r.key)).toContain("s:b1");
    const folded = flatten(layout, byId(list), { sessions: new Map(), collapsedGroups: new Set(["queued"]) });
    expect(folded.map((r) => r.key)).not.toContain("s:q");
    expect(folded.find((r) => r.key === "g:queued")!.expanded).toBe(false);
  });

  it("orders working rows by start so that they do not shuffle", () => {
    const a = s("a", "working");
    const b = s("b", "working");
    const first = layoutOf([a, b], NOW).groups[0]!.roots.map((r) => r.id);
    const later = layoutOf([a, { ...b, updatedAt: "2030-01-01T00:00:00Z" }], NOW).groups[0]!.roots.map((r) => r.id);
    expect(first).toEqual(["b", "a"]);
    expect(later).toEqual(first);
  });

  it("finds the rows that are new against a frozen layout", () => {
    const old = layoutOf([s("a", "working")], NOW);
    const live = layoutOf([s("a", "working"), s("z", "queued")], NOW);
    expect(newIds(live, old)).toEqual(["z"]);
    expect(layoutIds(old).has("a")).toBe(true);
  });

  it("treats a missing parent as a root and drops rows with no data", () => {
    const list = [s("orphan", "working", { parentId: "gone" })];
    const layout = layoutOf(list, NOW);
    expect(layout.groups[0]!.roots.map((r) => r.id)).toEqual(["orphan"]);
    expect(flatten(layout, new Map(), none)).toEqual([]);
  });

  it("writes the line under the title for each state", () => {
    expect(rowLine(s("a", "needs_you", { waitingFor: "approve_push" }))).toBe("Waiting for you: approve push");
    expect(rowLine(s("a", "working", { liveLine: "Running tests" }))).toBe("Running tests");
    expect(rowLine(s("a", "queued", { queuePosition: 2 }))).toBe("Number 2 in the queue");
    expect(rowLine(s("a", "failed", { failure: { reason: "x", message: "Out of memory" } }))).toBe("Out of memory");
    expect(rowLine(s("a", "future"))).toBe("Unknown state");
    expect(belowText({ count: 2, urgent: "needs_you", urgentCount: 1 })).toBe("2 children, 1 needs you");
    expect(belowText({ count: 1, urgent: "done", urgentCount: 1 })).toBe("1 child, done");
  });

  it("filters by state, agent and who started it", () => {
    const list = [s("a", "working"), s("b", "queued", { agent: "reviewer", startedBy: { kind: "webhook", name: "gh", at: "" } }), s("c", "working", { archived: true })];
    expect(applyFilters(list, NO_FILTERS).map((x) => x.id)).toEqual(["a", "b"]);
    expect(applyFilters(list, { ...NO_FILTERS, states: ["waiting"] }).map((x) => x.id)).toEqual(["b"]);
    expect(applyFilters(list, { ...NO_FILTERS, agent: "reviewer" }).map((x) => x.id)).toEqual(["b"]);
    expect(applyFilters(list, { ...NO_FILTERS, startedBy: "webhook" }).map((x) => x.id)).toEqual(["b"]);
  });

  it("keeps trees of any age and hides archived sessions unless asked", () => {
    const old = { updatedAt: new Date(NOW - 30 * H).toISOString() };
    const list = [s("a", "done", old), s("a1", "failed", { parentId: "a", ...old }), s("b", "stopped", old), s("c", "done", { archived: true })];
    expect(applyFilters(list, NO_FILTERS).map((x) => x.id)).toEqual(["a", "a1", "b"]);
    expect(applyFilters(list, { ...NO_FILTERS, archived: true }).map((x) => x.id)).toEqual(["a", "a1", "b", "c"]);
  });

  it("lists done, stopped and failed roots idle for an hour or more under Past, newest first", () => {
    const at = (h: number) => ({ updatedAt: new Date(NOW - h * H).toISOString() });
    const list = [s("old", "done", at(300)), s("r2", "done", at(5)), s("r1", "stopped", at(1)), s("f", "failed", at(3)), s("w", "working", at(1)), s("p", "done", at(30)), s("p1", "done", { parentId: "p", ...at(2) })];
    const layout = layoutOf(applyFilters(list, NO_FILTERS), NOW);
    expect(layout.groups.map((g) => [g.group, g.roots.map((r) => r.id)])).toEqual([["working", ["w"]], ["past", ["r1", "p", "f", "r2", "old"]]]);
  });

  it("keeps a root idle under an hour in Idle, counting the newest session of its subtree", () => {
    const at = (min: number) => ({ updatedAt: new Date(NOW - min * MIN).toISOString() });
    const list = [
      s("fresh", "done", at(59)),
      s("stale", "done", at(61)),
      s("tree", "done", at(300)),
      s("tree1", "done", { parentId: "tree", ...at(10) }),
      s("busy", "done", at(300)),
      s("busy1", "working", { parentId: "busy", ...at(300) }),
      s("ask", "needs_you", at(5)),
      s("wait", "queued", at(5)),
    ];
    const layout = layoutOf(list, NOW);
    expect(layout.groups.map((g) => [g.group, g.roots.map((r) => r.id)])).toEqual([
      ["needs-you", ["ask"]],
      ["working", ["busy"]],
      ["queued", ["wait"]],
      ["idle", ["tree", "fresh"]],
      ["past", ["stale"]],
    ]);
    expect(activeRoots(layout).map((r) => r.id)).toEqual(["ask", "busy", "wait", "tree", "fresh"]);
  });

  it("merges the past roots into the active sessions by id, the active copy winning", () => {
    const active = [s("a", "working"), s("a1", "done", { parentId: "a" })];
    const past = [s("a", "done"), s("p", "done")];
    const merged = mergePast(active, past);
    expect(merged.map((x) => x.id)).toEqual(["a", "a1", "p"]);
    expect(merged[0]!.state).toBe("working");
    expect(layoutOf(merged, NOW).groups.map((g) => [g.group, g.roots.map((r) => r.id)])).toEqual([["working", ["a"]], ["past", ["p"]]]);
  });

  it("lists a past root once whatever pages hold it", () => {
    const merged = mergePast([], [s("p", "done"), s("q", "done"), s("p", "done")]);
    expect(merged.map((x) => x.id)).toEqual(["p", "q"]);
    expect(layoutOf(merged, NOW).groups[0]!.roots.map((r) => r.id).sort()).toEqual(["p", "q"]);
  });

  it("orders the roots by state, last activity, newest, oldest and name", () => {
    const at = (created: number, updated: number, title: string) => ({ title, createdAt: new Date(NOW - created * H).toISOString(), updatedAt: new Date(NOW - updated * H).toISOString() });
    const list = [
      s("w", "working", at(5, 4, "Mango")),
      s("n", "needs_you", at(9, 1, "banana")),
      s("d", "done", at(2, 2.5, "Apple")),
      s("q", "queued", at(1, 0.5, "cherry")),
    ];
    const layout = layoutOf(list, NOW);
    const ids = (order: Parameters<typeof sortRoots>[2]) => sortRoots(layout, byId(list), order).map((r) => r.id);
    expect(ids("state")).toEqual(layout.groups.flatMap((g) => g.roots.map((r) => r.id)));
    expect(ids("state")).toEqual(["n", "w", "q", "d"]);
    expect(ids("activity")).toEqual(["q", "n", "d", "w"]);
    expect(ids("newest")).toEqual(["q", "d", "w", "n"]);
    expect(ids("oldest")).toEqual(["n", "w", "d", "q"]);
    expect(ids("name")).toEqual(["d", "n", "q", "w"]);
  });
});
