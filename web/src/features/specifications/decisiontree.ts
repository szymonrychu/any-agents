import type { SpecDecision } from "@/api";
import type { GraphEdge, GraphNode } from "@/ui";

export interface DecisionNode {
  d: SpecDecision;
  children: DecisionNode[];
}

/** Roots in id order; follow-ups under their parent, grouped by the parent's option order, then id. */
export function buildTree(list: SpecDecision[]): DecisionNode[] {
  const ids = new Set(list.map((d) => d.id));
  const rank = (d: SpecDecision) => {
    const p = list.find((x) => x.id === d.parent);
    const at = p ? p.optionIds.indexOf(d.parentOption) : -1;
    return at < 0 ? Number.MAX_SAFE_INTEGER : at;
  };
  const under = (parent: number): DecisionNode[] =>
    list
      .filter((d) => (parent === 0 ? d.parent === 0 || !ids.has(d.parent) : d.parent === parent))
      .sort((a, b) => rank(a) - rank(b) || a.id - b.id)
      .map((d) => ({ d, children: under(d.id) }));
  return under(0);
}

export const flatten = (nodes: DecisionNode[]): SpecDecision[] => nodes.flatMap((n) => [n.d, ...flatten(n.children)]);

/** The label of the parent option a follow-up hangs on. */
export function parentOptionLabel(d: SpecDecision, list: SpecDecision[]): string {
  const p = list.find((x) => x.id === d.parent);
  return p?.options[p.optionIds.indexOf(d.parentOption)] ?? "";
}

/** ": label" of the parent option, nothing when the parent or its option is not known. */
const optionSuffix = (d: SpecDecision, list: SpecDecision[]) => {
  const label = parentOptionLabel(d, list);
  return label ? `: ${label}` : "";
};

export const hangsOn = (d: SpecDecision, list: SpecDecision[]) => `Follow-up of decision ${d.parent}${optionSuffix(d, list)}`;
export const unlocksWhen = (d: SpecDecision, list: SpecDecision[]) => `Unlocks when decision ${d.parent} is answered${optionSuffix(d, list)}`;

/** The decisions above d, root first. */
export function ancestors(d: SpecDecision, list: SpecDecision[]): SpecDecision[] {
  const out: SpecDecision[] = [];
  for (let p = list.find((x) => x.id === d.parent); p && out.length < list.length; p = list.find((x) => x.id === p!.parent)) out.unshift(p);
  return out;
}

const SLOT = { open: "todo", decided: "done", locked: "archived", retired: "archived" } as const;

/** Graph data: decisions as nodes, one edge per follow-up whose parent is in the list (cytoscape refuses an edge to a missing node). */
export function graphOf(list: SpecDecision[]): { nodes: GraphNode[]; edges: GraphEdge[] } {
  const ids = new Set(list.map((d) => d.id));
  return {
    nodes: list.map((d) => ({ id: String(d.id), label: `${d.id}: ${d.question}`, slot: SLOT[d.state], classes: d.state === "locked" ? ["external"] : [] })),
    edges: list.filter((d) => ids.has(d.parent)).map((d) => ({ id: `e${d.id}`, source: String(d.parent), target: String(d.id), label: parentOptionLabel(d, list) })),
  };
}
