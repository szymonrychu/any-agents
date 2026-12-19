import type { Session } from "@/api";
import { normalizeState } from "@/api";
import { mostUrgent, plural, stateWord } from "./format";

export type GroupId = "needs-you" | "working" | "queued" | "recent";

export const GROUPS: readonly GroupId[] = ["needs-you", "working", "queued", "recent"];

const RECENT_MS = 24 * 3_600_000;

export const GROUP_LABEL: Record<GroupId, string> = {
  "needs-you": "Needs you",
  working: "Working",
  queued: "Waiting in queue",
  recent: "Recent",
};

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

/** Idle-like states: a finished or stopped session. A failed one is not idle. */
const IDLE_STATES = ["done", "stopped"];

/** Newest activity in a subtree, in ms. */
function lastActivity(node: LayoutNode, byId: ReadonlyMap<string, Session>): number {
  const own = Date.parse(byId.get(node.id)?.updatedAt ?? "");
  return Math.max(Number.isNaN(own) ? 0 : own, ...node.children.map((c) => lastActivity(c, byId)));
}

function isRecent(node: LayoutNode, byId: ReadonlyMap<string, Session>, now: number): boolean {
  return subtreeStates(node, byId).every((s) => IDLE_STATES.includes(normalizeState(s))) && now - lastActivity(node, byId) <= RECENT_MS;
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
    const group = groupOf(subtreeStates(root, byId)) ?? (isRecent(root, byId, now) ? "recent" : null);
    if (group) buckets.get(group)!.push(root);
  }
  const at = (n: LayoutNode, f: (s: Session) => string) => f(byId.get(n.id)!);
  buckets.get("needs-you")!.sort((a, b) => at(a, (s) => s.updatedAt).localeCompare(at(b, (s) => s.updatedAt)));
  buckets.get("working")!.sort((a, b) => at(b, (s) => s.createdAt).localeCompare(at(a, (s) => s.createdAt)));
  buckets.get("queued")!.sort((a, b) => (byId.get(a.id)!.queuePosition ?? 1e9) - (byId.get(b.id)!.queuePosition ?? 1e9) || at(a, (s) => s.createdAt).localeCompare(at(b, (s) => s.createdAt)));
  buckets.get("recent")!.sort((a, b) => lastActivity(b, byId) - lastActivity(a, byId));
  return { groups: GROUPS.map((group) => ({ group, roots: buckets.get(group)! })).filter((g) => g.roots.length > 0) };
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

// ---------- rows ----------

export interface Row {
  key: string;
  kind: "group" | "session";
  /** session id, or the group id for a group row */
  id: string;
  group: GroupId;
  /** aria-level: groups are 1, roots 2, children 3 and more */
  level: number;
  hasChildren: boolean;
  expanded: boolean;
  parentKey: string | null;
  setSize: number;
  pos: number;
  /** collapsed parents: how many children and the most urgent state among all below */
  below: { count: number; urgent: string; urgentCount: number } | null;
}

export interface Expansion {
  /** explicit choices by session id; missing means the default */
  sessions: ReadonlyMap<string, boolean>;
  collapsedGroups: ReadonlySet<GroupId>;
}

function descendantsOf(node: LayoutNode, byId: ReadonlyMap<string, Session>): Session[] {
  const out: Session[] = [];
  for (const c of node.children) {
    const s = byId.get(c.id);
    if (s) out.push(s);
    out.push(...descendantsOf(c, byId));
  }
  return out;
}

/** Default: a parent is open when something below it needs the person. */
export function defaultOpen(node: LayoutNode, byId: ReadonlyMap<string, Session>): boolean {
  return descendantsOf(node, byId).some((s) => normalizeState(s.state) === "needs_you");
}

export function flatten(layout: Layout, byId: ReadonlyMap<string, Session>, exp: Expansion): Row[] {
  const rows: Row[] = [];
  const groups = layout.groups.map((g) => ({ ...g, roots: g.roots.filter((r) => byId.has(r.id)) })).filter((g) => g.roots.length > 0);
  groups.forEach((g, gi) => {
    const gkey = `g:${g.group}`;
    const open = !exp.collapsedGroups.has(g.group);
    rows.push({ key: gkey, kind: "group", id: g.group, group: g.group, level: 1, hasChildren: true, expanded: open, parentKey: null, setSize: groups.length, pos: gi + 1, below: null });
    if (!open) return;
    const walk = (node: LayoutNode, level: number, parentKey: string, pos: number, size: number) => {
      const s = byId.get(node.id);
      if (!s) return;
      const kids = node.children.filter((c) => byId.has(c.id));
      const expanded = kids.length > 0 && (exp.sessions.get(node.id) ?? defaultOpen(node, byId));
      const below = kids.length > 0 && !expanded ? belowOf(kids.length, descendantsOf(node, byId).map((d) => d.state)) : null;
      rows.push({ key: `s:${node.id}`, kind: "session", id: node.id, group: g.group, level, hasChildren: kids.length > 0, expanded, parentKey, setSize: size, pos, below });
      if (expanded) kids.forEach((c, i) => walk(c, level + 1, `s:${node.id}`, i + 1, kids.length));
    };
    g.roots.forEach((r, i) => walk(r, 2, gkey, i + 1, g.roots.length));
  });
  return rows;
}

// ---------- words ----------

const WAITING_FOR: Record<string, string> = {
  approve_push: "approve push",
  approve_tool: "approve a tool call",
  answer_question: "answer a question",
  failed_run: "failed run",
  failed_trigger: "failed trigger",
  connector_login: "sign in",
};

/** The line under the title: the live line, or the result, or what it waits for. */
export function rowLine(s: Session): string {
  switch (normalizeState(s.state)) {
    case "needs_you":
      return `Waiting for you: ${(s.waitingFor && WAITING_FOR[s.waitingFor]) || "your answer"}`;
    case "working":
      return s.liveLine ?? "Working";
    case "queued":
      return s.queuePosition ? `Number ${s.queuePosition} in the queue` : "Waiting in queue";
    case "failed":
      return s.failure?.message ?? "Failed";
    case "done":
      return "Done";
    case "stopped":
      return "Stopped";
    default:
      return "Unknown state";
  }
}

/** For a collapsed parent: "3 children, 1 working". */
function belowOf(count: number, states: readonly string[]): { count: number; urgent: string; urgentCount: number } {
  const urgent = mostUrgent(states) ?? "done";
  return { count, urgent, urgentCount: states.filter((s) => normalizeState(s) === normalizeState(urgent)).length };
}

/** "1 child, done" or "2 children, 1 working": the most urgent state below, with how many are in it. */
export function belowText(below: { count: number; urgent: string; urgentCount: number }): string {
  const word = stateWord(below.urgent).toLowerCase();
  return `${plural(below.count, "child", "children")}, ${below.urgentCount >= below.count ? word : `${below.urgentCount} ${word}`}`;
}

// ---------- filters ----------

export type StateFilter = "needs_you" | "working" | "waiting" | "recent";

export const STATE_FILTERS: { id: StateFilter; label: string; states: string[] }[] = [
  { id: "needs_you", label: "Needs you", states: ["needs_you"] },
  { id: "working", label: "Working", states: ["working"] },
  { id: "waiting", label: "Waiting", states: ["queued"] },
  { id: "recent", label: "Recent", states: IDLE_STATES },
];

export interface ListFilters {
  search: string;
  states: StateFilter[];
  agent: string;
  startedBy: string;
}

export const NO_FILTERS: ListFilters = { search: "", states: [], agent: "", startedBy: "" };

export function agentFromSearch(ref: string | undefined): string {
  return ref ? ref.slice(ref.lastIndexOf("/") + 1) : "";
}

export function isFiltering(f: ListFilters): boolean {
  return f.search.trim() !== "" || f.states.length > 0 || f.agent !== "" || f.startedBy !== "";
}

function activeTrees(list: readonly Session[], now: number): Session[] {
  const byId = new Map(list.map((s) => [s.id, s]));
  const rootOf = (s: Session): string => {
    let cur = s;
    for (let i = 0; i < list.length; i++) {
      const parent = byId.get(cur.parentId ?? "");
      if (!parent || parent === cur) break;
      cur = parent;
    }
    return cur.id;
  };
  const live = new Set(list.filter((s) => groupOf([s.state])).map(rootOf));
  const nodes = toNodes(list);
  for (const root of nodes) if (!live.has(root.id) && isRecent(root, byId, now)) live.add(root.id);
  return list.filter((s) => live.has(rootOf(s)));
}

export function applyFilters(list: readonly Session[], f: ListFilters, now: number): Session[] {
  const states = f.states.flatMap((id) => STATE_FILTERS.find((x) => x.id === id)?.states ?? []);
  const q = f.search.trim().toLowerCase();
  return activeTrees(list, now).filter(
    (s) =>
      !s.archived &&
      (states.length === 0 || states.includes(normalizeState(s.state))) &&
      (!f.agent || s.agent === f.agent) &&
      (!f.startedBy || s.startedBy.kind === f.startedBy) &&
      (!q || s.title.toLowerCase().includes(q) || s.agent.toLowerCase().includes(q)),
  );
}
