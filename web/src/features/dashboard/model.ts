import { USAGE_RANGES } from "@/api";
import type { AgentOption, AttentionItem, HealthPart, UsageEvents, UsageRange } from "@/api";
import { plural } from "@/features/agents/lib/format";
import { orderDecisions } from "@/features/decisions/order";

// Where a person came from, so that "back" in the session returns to the dashboard.
declare module "@tanstack/history" {
  interface HistoryState {
    from?: "dashboard";
  }
}

/** The one sentence at the top of the dashboard. */
export function headline(needYou: number, reachable: boolean): string {
  if (!reachable) return "Cannot reach the server";
  if (needYou === 0) return "Nothing needs you";
  return needYou === 1 ? "1 thing needs you" : `${needYou} things need you`;
}

/** Tab title: the state first, so a pinned tab says it too. */
export function pageTitle(needYou: number, reachable: boolean): string {
  if (!reachable) return "No connection - Dashboard";
  if (needYou === 0) return "Dashboard";
  return `${headline(needYou, true)} - Dashboard`;
}

/** The exact place a decision lives. `hash` tells the session which part to focus. */
export interface Target {
  path: string;
  hash?: string;
}

export function hrefOf(t: Target): string {
  return t.hash ? `${t.path}#${t.hash}` : t.path;
}

export interface Decision {
  id: string;
  kindLabel: string;
  /** What the decision is about, one line. */
  summary: string;
  /** Present for a push: the numbers shown with plus and minus signs. */
  diff: { files: number; additions: number; deletions: number } | null;
  meta: string;
  action: string;
  /** A failure (failed shape, error color) or something that holds an agent up (the sun). */
  failure: boolean;
  /** null when the kind is unknown: nothing to open. */
  target: Target | null;
}

const sessionPath = (id: string) => `/agents/${encodeURIComponent(id)}`;

export function targetOf(item: AttentionItem): Target | null {
  switch (item.kind) {
    case "approve_push":
      return item.sessionId ? { path: `${sessionPath(item.sessionId)}/review` } : null;
    case "approve_forge":
      return { path: `/approvals/${encodeURIComponent(item.approvalId)}` };
    case "approve_tool":
    case "answer_question":
      return item.sessionId ? { path: sessionPath(item.sessionId), hash: "decision" } : null;
    case "failed_run":
      return item.sessionId ? { path: sessionPath(item.sessionId), hash: "error" } : { path: `/runs/${encodeURIComponent(item.runId)}` };
    case "stop_not_confirmed":
      return item.sessionId ? { path: sessionPath(item.sessionId) } : item.runId ? { path: `/runs/${encodeURIComponent(item.runId)}` } : null;
    case "kagent_unavailable":
      return { path: "/settings" };
    case "failed_trigger":
      return { path: `/${item.triggerKind === "webhook" ? "webhooks" : "schedules"}/${encodeURIComponent(item.triggerId)}` };
    case "connector_login":
      return { path: `/settings/RemoteMCPServer/${encodeURIComponent(item.connector)}` };
    default:
      return item.sessionId ? { path: sessionPath(item.sessionId) } : null;
  }
}

/** Time left until `iso`, in words, or null when it is far away or past. */
export function expiresIn(iso: string | null, now: number): string | null {
  if (!iso) return null;
  const ms = Date.parse(iso) - now;
  if (!Number.isFinite(ms) || ms <= 0) return null;
  const h = Math.round(ms / 3600_000);
  if (h >= 48) return null;
  if (h >= 1) return `expires in ${h} h`;
  return `expires in ${Math.max(1, Math.round(ms / 60_000))} min`;
}

/** What an approval of a call that opens or merges a pull request is called. */
export const forgeLabel = (action: string): string => (action === "merge" ? "Approve a merge" : "Approve a pull request");

const forgeSummary = (item: { repository: string; number: string | null }): string => (item.number ? `${item.repository}, #${item.number}` : item.repository);

export function isFailure(item: AttentionItem): boolean {
  return item.kind === "failed_run" || item.kind === "failed_trigger" || item.kind === "stop_not_confirmed" || item.kind === "kagent_unavailable";
}

export function decisionOf(item: AttentionItem, ageText: string, now: number): Decision {
  const expiry = expiresIn(item.expiresAt, now);
  const meta = [item.agent, ageText, expiry].filter(Boolean).join(", ");
  const base = { id: item.id, meta, target: targetOf(item), diff: null, failure: isFailure(item) };
  switch (item.kind) {
    case "approve_push":
      return { ...base, kindLabel: "Approve push", summary: `${item.title}, ${plural(item.files, "file")}`, diff: { files: item.files, additions: item.additions, deletions: item.deletions }, action: "Review changes" };
    case "approve_forge":
      return { ...base, kindLabel: forgeLabel(item.action), summary: forgeSummary(item), action: "Review" };
    case "approve_tool":
      return { ...base, kindLabel: "Approve a tool call", summary: item.title, action: "Review" };
    case "answer_question":
      return { ...base, kindLabel: "Answer a question", summary: `"${item.question}"`, action: "Answer" };
    case "failed_run":
      return { ...base, kindLabel: "Run failed", summary: item.reason && item.reason !== item.title ? `${item.title}: ${item.reason}` : item.title, action: "Open run" };
    case "stop_not_confirmed":
      return { ...base, kindLabel: "Stop not confirmed", summary: `${item.title}: the stop was asked for, but the agent has not confirmed it`, action: "Open" };
    case "kagent_unavailable":
      return { ...base, kindLabel: "Agent runtime unavailable", summary: "Runs cannot start until the agent runtime is back", action: "Open settings" };
    case "failed_trigger":
      return { ...base, kindLabel: item.triggerKind === "webhook" ? "Webhook failed" : "Schedule failed", summary: item.message || item.title, action: "Open" };
    case "connector_login":
      return { ...base, kindLabel: `Sign in to ${item.connector}`, summary: item.message, action: "Open" };
    default:
      return { ...base, kindLabel: "Needs you", summary: item.title, action: "Open" };
  }
}

/** Words for the snackbar that names what is next: "answer media-agent". */
export function nextPhrase(item: AttentionItem): string {
  switch (item.kind) {
    case "approve_push":
      return `approve push from ${item.agent}`;
    case "approve_forge":
      return `${forgeLabel(item.action).toLowerCase()} from ${item.agent}`;
    case "approve_tool":
      return `approve a tool call from ${item.agent}`;
    case "answer_question":
      return `answer ${item.agent}`;
    case "failed_run":
      return `look at the failed run of ${item.agent}`;
    case "stop_not_confirmed":
      return `check the stop of ${item.agent}`;
    case "kagent_unavailable":
      return "look at the agent runtime";
    case "failed_trigger":
      return `look at ${item.title}`;
    case "connector_login":
      return `sign in to ${item.connector}`;
    default:
      return item.title;
  }
}

/** The next open decision after `resolvedId` has gone, in the order of the dashboard, or null. */
export function nextDecision(attention: readonly AttentionItem[], resolvedId?: string | null): AttentionItem | null {
  return orderDecisions(attention).find((a) => a.id !== resolvedId && a.kind !== "unknown") ?? null;
}

export interface SystemSummary {
  ok: boolean;
  total: number;
  /** parts that are not fine, worst first */
  broken: HealthPart[];
}

export function summariseHealth(parts: readonly HealthPart[]): SystemSummary {
  const broken = parts.filter((p) => p.state !== "ok").sort((a, b) => (a.state === "down" ? 0 : 1) - (b.state === "down" ? 0 : 1));
  return { ok: broken.length === 0, total: parts.length, broken };
}

/** Only what waits; the places in use are said once, by the pools. */
export function queueLine(q: { waiting: number }): string {
  return q.waiting === 0 ? "Nothing waits." : `${q.waiting} waiting.`;
}

export type Lane = "doing" | "waiting" | "blocked";

export const LANES: readonly { lane: Lane; title: string }[] = [
  { lane: "doing", title: "Doing" },
  { lane: "waiting", title: "Waiting" },
  { lane: "blocked", title: "Blocked" },
];

export function laneOf(agent: AgentOption, working: number, needsYou: number): Lane | null {
  if (needsYou > 0 || !agent.ready) return "blocked";
  if (working > 0 || agent.live.running > 0) return "doing";
  return agent.live.queued > 0 ? "waiting" : null;
}

export interface LiveChip {
  key: string;
  name: string;
  lane: Lane;
  state: "working" | "queued" | "needs-you" | "stopped";
  stateLabel?: string;
  href: string;
}

export function liveChips(agents: readonly AgentOption[], working: readonly { agent: string }[], attention: readonly AttentionItem[]): LiveChip[] {
  const count = (names: readonly string[], name: string) => names.filter((n) => n === name).length;
  const workingNames = working.map((s) => s.agent);
  const needYouNames = attention.map((a) => a.agent);
  const chips: LiveChip[] = [];
  for (const a of agents) {
    const needsYou = count(needYouNames, a.name);
    const lane = laneOf(a, count(workingNames, a.name), needsYou);
    if (!lane) continue;
    const state = lane === "doing" ? "working" : lane === "waiting" ? "queued" : needsYou > 0 ? "needs-you" : "stopped";
    chips.push({ key: `${a.namespace}/${a.name}`, name: a.name, lane, state, stateLabel: state === "stopped" ? "Not ready" : undefined, href: `/agents?agent=${encodeURIComponent(`${a.namespace}/${a.name}`)}` });
  }
  return chips;
}

export interface UsageBucket {
  start: number;
  sessions: number;
  succeeded: number;
  failed: number;
}

export function bucketsOf(runs: UsageEvents["runs"], sessions: UsageEvents["sessions"], range: UsageRange, now: number): UsageBucket[] {
  const { span, step } = USAGE_RANGES[range];
  const n = span / step;
  const buckets: UsageBucket[] = Array.from({ length: n }, (_, i) => ({ start: now - (n - i) * step, sessions: 0, succeeded: 0, failed: 0 }));
  const slot = (iso: string) => {
    const t = Date.parse(iso);
    return t > now ? undefined : buckets[n - 1 - Math.floor((now - t) / step)];
  };
  for (const at of sessions) {
    const b = slot(at);
    if (b) b.sessions++;
  }
  for (const r of runs) {
    const b = slot(r.at);
    if (b) b[r.succeeded ? "succeeded" : "failed"]++;
  }
  return buckets;
}
