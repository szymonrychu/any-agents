import { ACTIVE_STATES, isRealTime } from "@/api";
import type { AgentRef, AuditRecord, Quota, QueueEntry, QueueState } from "@/api";

/** The priority that puts an entry one tier ahead of the one above it, or null at the top. A higher number starts earlier. */
export function priorityToMoveUp(waiting: readonly QueueEntry[], index: number): number | null {
  const above = waiting[index - 1];
  return above ? above.priority + 1 : null;
}

/** The priority that puts an entry behind the one below it, or null at the bottom. */
export function priorityToMoveDown(waiting: readonly QueueEntry[], index: number): number | null {
  const below = waiting[index + 1];
  return below ? below.priority - 1 : null;
}

export function sentence(q: QueueState, running: number): string {
  const w = q.waiting.length;
  const parts = [`${running} running`, `${w} waiting`];
  return q.paused ? `The queue is paused. ${parts.join(", ")}.` : `${parts.join(", ")}.`;
}

const OPERATIONS: Record<string, string> = {
  resource_apply: "changed an object",
  resource_delete: "deleted an object",
  matrix_chat_allow: "allowed a Matrix chat",
  matrix_chat_block: "blocked a Matrix chat",
  matrix_request_approve: "approved a Matrix request",
  matrix_request_reject: "rejected a Matrix request",
  alert_settings_put: "changed the alert settings",
  queue_pause: "paused the queue",
  queue_resume: "resumed the queue",
  run_move: "moved a run",
  run_release: "released a run",
  run_cancel: "cancelled a run",
  run_retry: "retried a run",
  run_create: "started a run",
  run_start: "started a run",
  quota_reset: "reset a quota",
};
export const operationWords = (op: string): string => OPERATIONS[op] ?? op.replace(/_/g, " ");
export const OPERATION_NAMES: readonly string[] = Object.keys(OPERATIONS);

/** "in 3 hours" or "2 minutes ago" for a time that may lie ahead. */
export function when(iso: string, now = Date.now()): string {
  if (!isRealTime(iso)) return "";
  const s = Math.round((Date.parse(iso) - now) / 1000);
  if (!Number.isFinite(s)) return "";
  const abs = Math.abs(s);
  const unit = abs < 90 ? `${abs} seconds` : abs < 5400 ? `${Math.round(abs / 60)} minutes` : abs < 129600 ? `${Math.round(abs / 3600)} hours` : `${Math.round(abs / 86400)} days`;
  return abs < 45 ? "now" : s >= 0 ? `in ${unit}` : `${unit} ago`;
}

/** True when every agent is in one namespace, so the namespace says nothing. */
export const sameNamespace = (agents: readonly AgentRef[]): boolean => new Set(agents.map((a) => a.namespace)).size <= 1;
export const agentLabel = (a: AgentRef, hideNs: boolean): string => (hideNs ? a.name : `${a.namespace}/${a.name}`);

/** What follows a quota line: when it counts again, said only while that is still ahead. */
export function quotaAfter(q: Quota, now = Date.now()): string {
  if (!isRealTime(q.resetsAt) || Date.parse(q.resetsAt) <= now) return q.exhausted ? " Used up." : "";
  return q.exhausted ? ` Used up, it counts again ${when(q.resetsAt, now)}.` : ` Counts again ${when(q.resetsAt, now)}.`;
}

const VERBS: Record<string, [string, string]> = {
  resource_apply: ["changed", "change"],
  resource_delete: ["deleted", "delete"],
  matrix_chat_allow: ["allowed", "allow"],
  matrix_chat_block: ["blocked", "block"],
  matrix_request_approve: ["approved", "approve"],
  matrix_request_reject: ["rejected", "reject"],
  alert_settings_put: ["changed", "change"],
  queue_pause: ["paused", "pause"],
  queue_resume: ["resumed", "resume"],
  run_move: ["moved", "move"],
  run_release: ["released", "release"],
  run_cancel: ["cancelled", "cancel"],
  run_retry: ["retried", "retry"],
  run_create: ["started", "start"],
  run_start: ["started", "start"],
  quota_reset: ["reset", "reset"],
};

const NOUNS: Record<string, string> = {
  agents: "agent",
  agenttemplates: "agent template",
  modelconfigs: "model",
  remotemcpservers: "MCP server",
  egresspolicies: "egress policy",
  harnesses: "harness",
  repositories: "repository",
  runpolicies: "run policy",
  matrixconnectors: "Matrix connector",
  matrixrooms: "Matrix room",
  matrixaccessrules: "Matrix access rule",
};

const WHY: Record<string, string> = {
  managed_by_code: "it is managed from git",
  conflict: "it had changed meanwhile",
  forbidden: "that is not allowed",
  validation: "the change was not valid",
  not_found: "it was not there",
};

export interface AuditSentence {
  /** Verb in the past, or "tried to" plus the base form when it did not work. */
  verb: string;
  /** The words for what was touched, and where to look at it when there is a page. */
  what: string;
  href?: string;
  /** Why it did not work, in words. */
  why?: string;
}

const dec = (s: string): string => {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
};

/** Says an audit record in words. The raw operation and target stay out of it. */
export function describeAudit(r: AuditRecord): AuditSentence {
  const [past, base] = VERBS[r.operation] ?? ["did something with", "do something with"];
  const verb = r.outcome === "ok" ? past : `tried to ${base}`;
  const parts = r.target.split("/").filter(Boolean).map(dec);
  let what = "something";
  let href: string | undefined;
  if (parts[0] === "resources" && parts[1]) {
    const noun = NOUNS[parts[1]] ?? "object";
    const ns = parts[2] && parts[2] !== "_" ? parts[2] : "";
    const name = parts[3] ?? parts[2];
    what = name ? `the ${noun} ${name}` : `a ${noun}`;
    if (name) href = `/settings/${encodeURIComponent(parts[1])}/${ns ? encodeURIComponent(ns) : "-"}/${encodeURIComponent(name)}`;
  } else if (parts[0] === "queue" || parts[0] === "runs" || parts[0] === "quotas") {
    what = parts[0] === "runs" ? "a run" : parts[0] === "quotas" ? "a limit" : "the queue";
    href = "/queue";
  } else if (parts[0] === "matrix") {
    what = parts[1] === "requests" ? "a request of an agent" : "a Matrix chat";
    href = "/settings/matrix";
  } else if (parts[0] === "alerts") {
    what = "the alert settings";
    href = "/settings/alerts";
  }
  const why = r.outcome === "ok" ? undefined : r.outcome === "refused" ? `Refused: ${WHY[r.code ?? ""] ?? "that is not allowed"}.` : `It did not work${r.code && WHY[r.code] ? `: ${WHY[r.code]}` : ""}.`;
  return { verb, what, ...(href ? { href } : {}), ...(why ? { why } : {}) };
}

/** "24h0m0s" says "per day", "1h0m0s" "per hour", "90m0s" "per 90 minutes". */
export function windowWords(w: string): string {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(w);
  if (!m || (!m[1] && !m[2] && !m[3])) return `per ${w}`;
  const mins = Number(m[1] ?? 0) * 60 + Number(m[2] ?? 0) + Number(m[3] ?? 0) / 60;
  if (mins % 1440 === 0) return mins === 1440 ? "per day" : `per ${mins / 1440} days`;
  if (mins % 60 === 0) return mins === 60 ? "per hour" : `per ${mins / 60} hours`;
  return mins < 1 ? `per ${Math.round(mins * 60)} seconds` : `per ${Math.round(mins)} minutes`;
}

/** The group a quota counts for, when the server says it. */
export const quotaGroup = (q: Quota): string => q.group ?? "";

/** "3 of 20 started per day", "3 started per day, no limit". */
export function quotaWords(q: Quota): string {
  const per = windowWords(q.window);
  return !q.unlimited ? `${q.used} of ${q.limit} started ${per}.` : `${q.used} started ${per}, no limit.`;
}

export const stateWords = (state: string): string => state.replace(/_/g, " ");

export type RunAction = "cancel" | "retry" | "release";

export function actionsFor(run: { state: string; waitReason?: { code: string } }): RunAction[] {
  if (run.waitReason?.code === "stop_not_confirmed") return ["release"];
  if (run.state === "queued" || ACTIVE_STATES.includes(run.state)) return ["cancel"];
  if (run.state === "failed" || run.state === "cancelled") return ["retry"];
  return [];
}
