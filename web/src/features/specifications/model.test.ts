import { describe, expect, it } from "vitest";
import type { SpecStatus } from "@/api/types";
import { graphView, groupBoard, lifecycleActions, type ModelGraph } from "./model";

describe("groupBoard", () => {
  const spec = (name: string, status: SpecStatus, blocked = false) => ({ name, status, blocked });

  it("puts specs in status columns, keeping order, with moves", () => {
    const board = groupBoard([spec("a", "review"), spec("b", "draft"), spec("c", "review"), spec("d", "done", true)]);
    expect(board.map((c) => [c.status, c.specs.map((s) => s.spec.name)])).toEqual([
      ["draft", ["b"]],
      ["review", ["a", "c"]],
      ["approved", []],
      ["in_progress", []],
      ["done", ["d"]],
      ["archived", []],
    ]);
    expect(board[1]!.specs[0]!.moves).toEqual(["draft", "archived", "approved"]);
    expect(board[4]!.specs[0]!.blocked).toBe(false);
  });
});

describe("lifecycleActions", () => {
  it("lists the moves of a review spec", () => {
    expect(lifecycleActions("review")).toEqual([
      { status: "draft", label: "Back to draft", tone: "plain" },
      { status: "archived", label: "Archive", tone: "secondary" },
    ]);
    expect(lifecycleActions("done").map((a) => a.label)).toEqual(["Reopen", "Archive"]);
  });
});

describe("graphView", () => {
  const graph: ModelGraph = {
    spec: "S-1",
    nodes: [
      { ref: "S-1", title: "Spec", status: "in_progress", blocked: false, done: 1, total: 3 },
      { ref: "T-1", title: "Top", status: "todo", blocked: true, done: 0, total: 1 },
      { ref: "T-2", title: "Child", status: "todo", blocked: false, done: 0, total: 1 },
      { ref: "T-3", title: "Done", status: "done", kind: "blocker", blocked: false, done: 1, total: 1 },
      { ref: "S-9", title: "Other", status: "review", blocked: false, done: 0, total: 0, external: true },
    ],
    edges: [
      { from: "T-2", relation: "part_of", to: "T-1" },
      { from: "T-1", relation: "depends_on", to: "T-3" },
      { from: "T-2", relation: "depends_on", to: "S-9" },
    ],
  };

  it("adds contains edges, blocked_by and open depends_on", () => {
    const v = graphView(graph);
    expect(v.edges.map((e) => [e.id, e.open])).toEqual([
      ["T-2>part_of>T-1", false],
      ["T-1>depends_on>T-3", false],
      ["T-2>depends_on>S-9", true],
      ["S-1>contains>T-1", false],
      ["S-1>contains>T-3", false],
    ]);
    const byId = Object.fromEntries(v.nodes.map((n) => [n.id, n]));
    expect(byId["T-2"]!.blockedBy).toEqual(["S-9"]);
    expect(byId["T-1"]!.blockedBy).toEqual([]);
    expect(byId["T-1"]!.parent).toBe(true);
    expect(byId["S-1"]!.parent).toBe(true);
    expect(byId["T-3"]).toMatchObject({ blocker: true, blocked: false, external: false, label: "T-3 Done" });
    expect(byId["S-9"]!.external).toBe(true);
  });
});
