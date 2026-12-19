import type { AgentState } from "@/ui";
import { normalizeState } from "@/api";
import { isRealTime } from "@/api";
import { epaperTime, isEpaper } from "@/theme/useEpaper";

/** Session state as the state shape wants it ("needs_you" becomes "needs-you"). */
export function shapeState(state: string): AgentState {
  const s = normalizeState(state);
  return (s === "unknown" ? "unknown" : s.replace("_", "-")) as AgentState;
}

/** Plain words for the state, the same as the shape names. */
export function stateWord(state: string): string {
  switch (normalizeState(state)) {
    case "needs_you":
      return "Needs you";
    case "working":
      return "Working";
    case "queued":
      return "Waiting in queue";
    case "done":
      return "Done";
    case "failed":
      return "Failed";
    case "stopped":
      return "Stopped";
    default:
      return "Unknown";
  }
}

/** Lower is more urgent. */
const URGENCY: Record<string, number> = { needs_you: 0, failed: 1, working: 2, queued: 3, stopped: 4, done: 5, unknown: 6 };

export function urgencyOf(state: string): number {
  return URGENCY[normalizeState(state)] ?? 7;
}

/** The most urgent of several states, or null for none. */
export function mostUrgent(states: readonly string[]): string | null {
  let best: string | null = null;
  for (const s of states) if (best === null || urgencyOf(s) < urgencyOf(best)) best = s;
  return best;
}

/** "just now", "3 min ago", "2 h ago", "4 d ago". */
export function ago(iso: string, now: number): string {
  const t = Date.parse(iso);
  if (!isRealTime(t)) return "";
  if (isEpaper()) return epaperTime(t);
  const s = Math.max(0, Math.round((now - t) / 1000));
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h} h ago`;
  return `${Math.round(h / 24)} d ago`;
}

/** Short age without "ago", for tight rows: "3 min", "2 h", "4 d". */
export function age(iso: string, now: number): string {
  const a = ago(iso, now);
  return a === "just now" ? "now" : a.replace(" ago", "");
}

/** "1 min 20 s", "45 s", "2 h 5 min". */
export function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s} s`;
  const m = Math.floor(s / 60);
  if (m < 60) return s % 60 ? `${m} min ${s % 60} s` : `${m} min`;
  const h = Math.floor(m / 60);
  return m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}

/** Local clock time such as "14:02". */
export function clock(iso: string | number): string {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

export function plural(n: number, one: string, many: string = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** A state change as one calm line: "Waiting for you since 12:23". The actor is named only when it is a person, MCP or git. */
export function stateChangeText(from: string, to: string, actor: { kind: string; name: string }, at: string | number): string {
  const t = clock(at);
  const f = normalizeState(from);
  let line: string;
  switch (normalizeState(to)) {
    case "needs_you":
      line = `Waiting for you since ${t}`;
      break;
    case "working":
      line = f === "queued" || f === "unknown" ? `Started working, ${t}` : `Started working again, ${t}`;
      break;
    case "queued":
      line = `Waiting in the queue, ${t}`;
      break;
    case "done":
      line = `Finished, ${t}`;
      break;
    case "failed":
      line = `Failed, ${t}`;
      break;
    case "stopped":
      line = `Stopped, ${t}`;
      break;
    default:
      line = `State changed, ${t}`;
  }
  return ["person", "mcp", "git"].includes(actor.kind) ? `${line}, by ${startedByText(actor)}` : line;
}

/** Who started a session, in words. */
export function startedByText(by: { kind: string; name: string }): string {
  switch (by.kind) {
    case "person":
      return "you";
    case "webhook":
      return `webhook "${by.name}"`;
    case "schedule":
      return `schedule "${by.name}"`;
    case "mcp":
      return `${by.name} over MCP`;
    case "git":
      return `a push (${by.name})`;
    default:
      return by.name || "the system";
  }
}
