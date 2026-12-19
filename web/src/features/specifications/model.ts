import type { SpecStatus } from "@/api/types";

export const SPEC_STATUSES: SpecStatus[] = ["draft", "review", "approved", "in_progress", "done", "archived"];

const MANUAL: Partial<Record<SpecStatus, SpecStatus[]>> = {
  draft: ["review", "archived"],
  review: ["draft", "archived"],
  approved: ["in_progress", "archived"],
  in_progress: ["done", "archived"],
  done: ["in_progress", "archived"],
};

const LABELS: Partial<Record<SpecStatus, string>> = {
  draft: "Back to draft",
  review: "Move to review",
  in_progress: "Start (in_progress)",
  done: "Mark done",
  archived: "Archive",
};

export interface LifecycleAction {
  status: SpecStatus;
  label: string;
  tone: "primary" | "secondary" | "plain";
}

export function lifecycleActions(current: SpecStatus): LifecycleAction[] {
  return SPEC_STATUSES.filter((t) => MANUAL[current]?.includes(t)).map((status) => ({
    status,
    label: current === "done" && status === "in_progress" ? "Reopen" : (LABELS[status] ?? status),
    tone: status === "archived" ? "secondary" : status === "draft" ? "plain" : "primary",
  }));
}

export interface BoardSpec {
  name: string;
  status: SpecStatus;
  blocked: boolean;
}

export interface BoardCard<T extends BoardSpec> {
  spec: T;
  blocked: boolean;
  actions: LifecycleAction[];
  moves: SpecStatus[];
}

export interface BoardColumn<T extends BoardSpec> {
  status: SpecStatus;
  specs: BoardCard<T>[];
}

export function groupBoard<T extends BoardSpec>(specs: T[]): BoardColumn<T>[] {
  const columns = SPEC_STATUSES.map((status): BoardColumn<T> => ({ status, specs: [] }));
  for (const spec of specs) {
    const column = columns.find((c) => c.status === spec.status);
    if (!column) continue;
    const actions = lifecycleActions(spec.status);
    const moves = actions.map((a) => a.status);
    if (spec.status === "review") moves.push("approved");
    column.specs.push({ spec, blocked: spec.blocked && spec.status !== "done" && spec.status !== "archived", actions, moves });
  }
  return columns;
}

export interface ModelNode {
  ref: string;
  title: string;
  status: string;
  kind?: string;
  blocked: boolean;
  done: number;
  total: number;
  external?: boolean;
}

export interface ModelEdge {
  from: string;
  relation: string;
  to: string;
}

export interface ModelGraph {
  spec: string;
  nodes: ModelNode[];
  edges: ModelEdge[];
}

export interface ViewNode {
  id: string;
  label: string;
  title: string;
  status: string;
  kind: string;
  done: number;
  total: number;
  parent: boolean;
  external: boolean;
  blocked: boolean;
  blocker: boolean;
  blockedBy: string[];
}

export interface ViewEdge {
  id: string;
  source: string;
  target: string;
  label: string;
  open: boolean;
}

const isSpec = (ref: string) => ref.startsWith("S-");

function satisfied(ref: string, status: string): boolean {
  return isSpec(ref) ? status === "done" || status === "archived" : status === "done" || status === "dropped";
}

export function graphView(g: ModelGraph): { nodes: ViewNode[]; edges: ViewEdge[] } {
  const status = new Map(g.nodes.map((n) => [n.ref, n.status]));
  const hasChildren = new Set(g.edges.filter((e) => e.relation === "part_of").map((e) => e.to));
  const isChild = new Set(g.edges.filter((e) => e.relation === "part_of").map((e) => e.from));
  const blockedBy = new Map<string, string[]>();
  for (const e of g.edges) {
    if (e.relation !== "depends_on" || satisfied(e.to, status.get(e.to) ?? "")) continue;
    blockedBy.set(e.from, [...(blockedBy.get(e.from) ?? []), e.to]);
  }
  const nodes = g.nodes.map(
    (n): ViewNode => ({
      id: n.ref,
      label: `${n.ref} ${n.title}`,
      title: n.title,
      status: n.status,
      kind: n.kind ?? "",
      done: n.done,
      total: n.total,
      parent: hasChildren.has(n.ref) || (isSpec(n.ref) && !n.external),
      external: !!n.external,
      blocked: n.blocked,
      blocker: n.kind === "blocker",
      blockedBy: blockedBy.get(n.ref) ?? [],
    }),
  );
  const root = g.nodes.find((n) => isSpec(n.ref) && !n.external)?.ref;
  const contains: ModelEdge[] = root
    ? g.nodes.filter((n) => !isSpec(n.ref) && !n.external && !isChild.has(n.ref)).map((n) => ({ from: root, relation: "contains", to: n.ref }))
    : [];
  const edges = [...g.edges, ...contains].map(
    (e): ViewEdge => ({
      id: `${e.from}>${e.relation}>${e.to}`,
      source: e.from,
      target: e.to,
      label: e.relation,
      open: e.relation === "depends_on" && !satisfied(e.to, status.get(e.to) ?? ""),
    }),
  );
  return { nodes, edges };
}
