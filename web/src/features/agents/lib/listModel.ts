import type { Session } from "@/api";
import { normalizeState } from "@/api";

export type GroupId = "needs-you" | "working" | "queued" | "idle" | "past";

export const GROUPS: readonly GroupId[] = ["needs-you", "working", "queued", "idle", "past"];

export const IDLE_MS = 3_600_000;

// ---------- layout: structure and order only, so it can be frozen while the list is in use ----------

export interface LayoutNode {
  id: string;
  children: LayoutNode[];
}

export interface Layout {
  groups: { group: GroupId; roots: LayoutNode[] }[];
}

function subtreeStates(node: LayoutNode, byId: ReadonlyMap<string, Session>): string[] {
  const own = byId.get(node.id)?.state;
  const out = own ? [own] : [];
  for (const c of node.children) out.push(...subtreeStates(c, byId));
  return out;
}

/** The group of a root: if anything below it needs the person it is "Needs you", and so on down. */
export function groupOf(states: readonly string[]): GroupId | null {
  const n = states.map(normalizeState);
  if (n.includes("needs_you")) return "needs-you";
  if (n.includes("working")) return "working";
  if (n.includes("queued")) return "queued";
  return null;
}

/** Newest activity in a subtree, in ms. */
function lastActivity(node: LayoutNode, byId: ReadonlyMap<string, Session>): number {
  const own = Date.parse(byId.get(node.id)?.updatedAt ?? "");
  return Math.max(Number.isNaN(own) ? 0 : own, ...node.children.map((c) => lastActivity(c, byId)));
}

function toNodes(sessions: readonly Session[]): LayoutNode[] {
  const nodes = new Map<string, LayoutNode>();
  for (const s of sessions) nodes.set(s.id, { id: s.id, children: [] });
  const roots: LayoutNode[] = [];
  for (const s of [...sessions].sort((a, b) => a.createdAt.localeCompare(b.createdAt))) {
    const node = nodes.get(s.id)!;
    const parent = s.parentId && s.parentId !== s.id ? nodes.get(s.parentId) : undefined;
    if (parent) parent.children.push(node);
    else roots.push(node);
  }
  return roots;
}

/**
 * Sessions into groups. Order inside a group does not depend on anything that changes while a session runs
 * (no "updated at" for working rows), so rows do not shuffle by themselves.
 */
export function layoutOf(sessions: readonly Session[], now: number): Layout {
  const byId = new Map(sessions.map((s) => [s.id, s]));
  const buckets = new Map<GroupId, LayoutNode[]>(GROUPS.map((g) => [g, []]));
  for (const root of toNodes(sessions)) {
    const group = groupOf(subtreeStates(root, byId)) ?? (now - lastActivity(root, byId) < IDLE_MS ? "idle" : "past");
    buckets.get(group)!.push(root);
  }
  const at = (n: LayoutNode, f: (s: Session) => string) => f(byId.get(n.id)!);
  buckets.get("needs-you")!.sort((a, b) => at(a, (s) => s.updatedAt).localeCompare(at(b, (s) => s.updatedAt)));
  buckets.get("working")!.sort((a, b) => at(b, (s) => s.createdAt).localeCompare(at(a, (s) => s.createdAt)));
  buckets.get("queued")!.sort((a, b) => (byId.get(a.id)!.queuePosition ?? 1e9) - (byId.get(b.id)!.queuePosition ?? 1e9) || at(a, (s) => s.createdAt).localeCompare(at(b, (s) => s.createdAt)));
  for (const g of ["idle", "past"] as const) buckets.get(g)!.sort((a, b) => lastActivity(b, byId) - lastActivity(a, byId));
  return { groups: GROUPS.map((group) => ({ group, roots: buckets.get(group)! })).filter((g) => g.roots.length > 0) };
}

export function activeRoots(layout: Layout): LayoutNode[] {
  return layout.groups.filter((g) => g.group === "needs-you" || g.group === "working" || g.group === "queued").flatMap((g) => g.roots);
}

export function nextExpiry(sessions: readonly Session[], now: number): number | null {
  const byId = new Map(sessions.map((s) => [s.id, s]));
  const idle = layoutOf(sessions, now).groups.find((g) => g.group === "idle");
  if (!idle) return null;
  return Math.min(...idle.roots.map((r) => lastActivity(r, byId) + IDLE_MS));
}

export function layoutIds(l: Layout): Set<string> {
  const out = new Set<string>();
  const walk = (n: LayoutNode) => {
    out.add(n.id);
    n.children.forEach(walk);
  };
  l.groups.forEach((g) => g.roots.forEach(walk));
  return out;
}

/** Ids that are in `live` but not in `frozen`: the rows that wait behind "N new". */
export function newIds(live: Layout, frozen: Layout): string[] {
  const have = layoutIds(frozen);
  return [...layoutIds(live)].filter((id) => !have.has(id));
}

// ---------- sort ----------

export type SortOrder = "state" | "activity" | "newest" | "oldest" | "name";

export const SORT_ORDERS: { id: SortOrder; label: string }[] = [
  { id: "state", label: "By state" },
  { id: "activity", label: "Last activity" },
  { id: "newest", label: "Newest first" },
  { id: "oldest", label: "Oldest first" },
  { id: "name", label: "Name A-Z" },
];

/** The roots of a layout as one list: By state keeps the layout order, the others order every root by one key. */
export function sortRoots(layout: Layout, byId: ReadonlyMap<string, Session>, order: SortOrder): LayoutNode[] {
  const roots = layout.groups.flatMap((g) => g.roots);
  if (order === "state") return roots;
  const created = (n: LayoutNode) => byId.get(n.id)?.createdAt ?? "";
  const by: Record<Exclude<SortOrder, "state">, (a: LayoutNode, b: LayoutNode) => number> = {
    activity: (a, b) => lastActivity(b, byId) - lastActivity(a, byId),
    newest: (a, b) => created(b).localeCompare(created(a)),
    oldest: (a, b) => created(a).localeCompare(created(b)),
    name: (a, b) => (byId.get(a.id)?.title ?? "").localeCompare(byId.get(b.id)?.title ?? "", undefined, { sensitivity: "base", numeric: true }),
  };
  return [...roots].sort(by[order]);
}

// ---------- filters ----------

export type StateFilter = "needs_you" | "working" | "waiting" | "past";

export const STATE_FILTERS: { id: StateFilter; label: string; states: string[] }[] = [
  { id: "needs_you", label: "Needs you", states: ["needs_you"] },
  { id: "working", label: "Working", states: ["working"] },
  { id: "waiting", label: "Waiting", states: ["queued"] },
  { id: "past", label: "Past", states: ["done", "stopped", "failed"] },
];

export interface ListFilters {
  states: StateFilter[];
  agent: string;
  startedBy: string;
  archived: boolean;
}

export const NO_FILTERS: ListFilters = { states: [], agent: "", startedBy: "", archived: false };

export function agentFromSearch(ref: string | undefined): string {
  return ref ? ref.slice(ref.lastIndexOf("/") + 1) : "";
}

export function mergePast(active: readonly Session[], past: readonly Session[]): Session[] {
  const have = new Set(active.map((s) => s.id));
  return [...active, ...past.filter((s) => !have.has(s.id) && have.add(s.id))];
}

export function applyFilters(list: readonly Session[], f: ListFilters): Session[] {
  const states = f.states.flatMap((id) => STATE_FILTERS.find((x) => x.id === id)?.states ?? []);
  return list.filter(
    (s) =>
      (!s.archived || f.archived) &&
      (states.length === 0 || states.includes(normalizeState(s.state))) &&
      (!f.agent || s.agent === f.agent) &&
      (!f.startedBy || s.startedBy.kind === f.startedBy),
  );
}
