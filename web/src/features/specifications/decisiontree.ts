import type { SpecDecision } from "@/api";

export interface DecisionNode {
  d: SpecDecision;
  children: DecisionNode[];
}

/** Re-picking is allowed while the spec can still change: draft and review. */
export const canRepick = (status: string) => status === "draft" || status === "review";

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

export const hangsOn = (d: SpecDecision, list: SpecDecision[]) => `Follow-up of decision ${d.parent}: ${parentOptionLabel(d, list)}`;
export const unlocksWhen = (d: SpecDecision, list: SpecDecision[]) => `Unlocks when decision ${d.parent} is answered: ${parentOptionLabel(d, list)}`;

/** The decisions above d, root first. */
export function ancestors(d: SpecDecision, list: SpecDecision[]): SpecDecision[] {
  const out: SpecDecision[] = [];
  for (let p = list.find((x) => x.id === d.parent); p && out.length < list.length; p = list.find((x) => x.id === p!.parent)) out.unshift(p);
  return out;
}
