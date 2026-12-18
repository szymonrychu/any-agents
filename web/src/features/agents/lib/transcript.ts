import type { AttentionItem, ChangeSet, Session, TranscriptItem } from "@/api";
import { duration, plural } from "./format";

export type ToolCallItem = Extract<TranscriptItem, { kind: "tool_call" }>;
export type QuestionItem = Extract<TranscriptItem, { kind: "question" }>;
export type ApprovalItem = Extract<TranscriptItem, { kind: "approval_request" }>;

export type TranscriptRow =
  | { kind: "message"; id: string; item: Extract<TranscriptItem, { kind: "person_message" | "agent_text" }> }
  | { kind: "tools"; id: string; calls: ToolCallItem[] }
  | { kind: "helper"; id: string; call: ToolCallItem }
  | { kind: "child"; id: string; item: Extract<TranscriptItem, { kind: "child_session" }> }
  | { kind: "question"; id: string; item: QuestionItem }
  | { kind: "approval"; id: string; item: ApprovalItem }
  | { kind: "thought"; id: string; item: Extract<TranscriptItem, { kind: "thought" }> }
  | { kind: "status"; id: string; item: Extract<TranscriptItem, { kind: "status" }> }
  | { kind: "subagent"; id: string; subagentId: string; rows: TranscriptRow[] }
  | { kind: "error"; id: string; item: Extract<TranscriptItem, { kind: "error" }> }
  | { kind: "state"; id: string; item: Extract<TranscriptItem, { kind: "state_change" }> }
  | { kind: "unknown"; id: string; item: Extract<TranscriptItem, { kind: "unknown" }> };

/** The "Agent" tool of Claude Code starts a helper inside the session: it has no session of its own. */
export function isHelperCall(c: ToolCallItem): boolean {
  return c.name === "Agent" || c.name === "Task";
}

/** Folds runs of tool calls into one row each; helper runs, messages and the rest keep their own row. */
export function buildRows(items: readonly TranscriptItem[]): TranscriptRow[] {
  const rows: TranscriptRow[] = [];
  let sub: { id: string; items: TranscriptItem[] } | null = null;
  let run: ToolCallItem[] | null = null;
  const flush = () => {
    if (run && run.length) rows.push({ kind: "tools", id: `tools:${run[0]!.id}`, calls: run });
    run = null;
  };
  const flushSub = () => {
    if (!sub) return;
    const inner = buildRows(sub.items.map((i) => ({ ...i, subagentId: undefined })));
    rows.push({ kind: "subagent", id: `sub:${sub.items[0]!.id}`, subagentId: sub.id, rows: inner });
    sub = null;
  };
  for (const it of items) {
    if (it.subagentId) {
      flush();
      if (sub && sub.id !== it.subagentId) flushSub();
      (sub ??= { id: it.subagentId, items: [] }).items.push(it);
      continue;
    }
    flushSub();
    if (it.kind === "tool_call") {
      if (isHelperCall(it)) {
        flush();
        rows.push({ kind: "helper", id: it.id, call: it });
      } else (run ??= []).push(it);
      continue;
    }
    flush();
    switch (it.kind) {
      case "person_message":
      case "agent_text":
        rows.push({ kind: "message", id: it.id, item: it });
        break;
      case "child_session":
        rows.push({ kind: "child", id: it.id, item: it });
        break;
      case "question":
        rows.push({ kind: "question", id: it.id, item: it });
        break;
      case "approval_request":
        rows.push({ kind: "approval", id: it.id, item: it });
        break;
      case "thought":
        rows.push({ kind: "thought", id: it.id, item: it });
        break;
      case "status":
        rows.push({ kind: "status", id: it.id, item: it });
        break;
      case "error":
        rows.push({ kind: "error", id: it.id, item: it });
        break;
      case "state_change":
        rows.push({ kind: "state", id: it.id, item: it });
        break;
      default:
        rows.push({ kind: "unknown", id: it.id, item: it as Extract<TranscriptItem, { kind: "unknown" }> });
    }
  }
  flush();
  flushSub();
  return rows;
}

type Bucket = "look" | "change" | "command" | "connector" | "other";

export function bucketOf(name: string): Bucket {
  if (/^mcp__/.test(name)) return "connector";
  switch (name) {
    case "Read":
    case "Glob":
    case "Grep":
    case "LS":
    case "NotebookRead":
    case "WebFetch":
    case "WebSearch":
      return "look";
    case "Edit":
    case "Write":
    case "MultiEdit":
    case "NotebookEdit":
      return "change";
    case "Bash":
      return "command";
    default:
      return "other";
  }
}

/** "Looked at 12 files, ran 3 commands, 1 min 20 s". */
export function summariseCalls(calls: readonly ToolCallItem[], now: number): string {
  const n: Record<Bucket, number> = { look: 0, change: 0, command: 0, connector: 0, other: 0 };
  let failed = 0;
  let running = 0;
  for (const c of calls) {
    n[bucketOf(c.name)] += 1;
    if (c.state === "failed") failed += 1;
    if (c.state === "running") running += 1;
  }
  const parts: string[] = [];
  if (n.look) parts.push(`looked at ${plural(n.look, "file")}`);
  if (n.change) parts.push(`changed ${plural(n.change, "file")}`);
  if (n.command) parts.push(`ran ${plural(n.command, "command")}`);
  if (n.connector) parts.push(`used ${plural(n.connector, "connector tool")}`);
  if (n.other) parts.push(`made ${plural(n.other, "other call")}`);
  if (failed) parts.push(`${failed} failed`);
  const first = calls[0] ? Date.parse(calls[0].startedAt) : NaN;
  const ends = calls.map((c) => (c.endedAt ? Date.parse(c.endedAt) : now));
  const last = Math.max(...ends);
  if (Number.isFinite(first) && Number.isFinite(last) && last > first) parts.push(duration(last - first));
  if (running) parts.push("still running");
  const text = parts.join(", ");
  return text ? text[0]!.toUpperCase() + text.slice(1) : "Tool calls";
}

/** One plain line for a call: what it did, not how it is wired. */
export function callLabel(c: Pick<ToolCallItem, "name" | "input">): string {
  const i = c.input as Record<string, unknown>;
  const str = (k: string) => (typeof i[k] === "string" ? (i[k] as string) : "");
  if (c.name === "Bash") return str("description") || str("command") || "Ran a command";
  if (["Read", "Edit", "Write", "MultiEdit", "NotebookEdit"].includes(c.name)) return `${c.name} ${str("file_path")}`.trim();
  if (c.name === "Grep" || c.name === "Glob") return `${c.name} ${str("pattern")}`.trim();
  const m = /^mcp__([^_]+(?:_[^_]+)*?)__(.+)$/.exec(c.name);
  if (m) return `${m[1]!.replaceAll("_", " ")}: ${m[2]!.replaceAll("_", " ")}`;
  return c.name;
}

export function helperLabel(c: ToolCallItem): string {
  const i = c.input as Record<string, unknown>;
  const d = typeof i.description === "string" ? i.description : typeof i.subagent_type === "string" ? i.subagent_type : "";
  return d || "a task";
}

/** Pretty JSON for the input of a call. */
export function inputText(input: Record<string, unknown>): string {
  try {
    return JSON.stringify(input, null, 2);
  } catch {
    return String(input);
  }
}

// ---------- what waits for the person in this session ----------

export type Pending =
  | { kind: "push"; changeSet: ChangeSet }
  | { kind: "question"; item: QuestionItem }
  | { kind: "approval"; item: ApprovalItem }
  | { kind: "forge"; item: ForgeAttention };

/** The attention item of an agent's call to open or merge a pull request. */
export type ForgeAttention = Extract<AttentionItem, { kind: "approve_forge" }>;

/** The decision that blocks the agent now, or null. The one the session says it waits for comes first. */
export function pendingDecision(session: Pick<Session, "state" | "waitingFor">, items: readonly TranscriptItem[], changeSet: ChangeSet | null | undefined, forge: ForgeAttention | null = null): Pending | null {
  const all: Pending[] = [];
  const question = [...items].reverse().find((i): i is QuestionItem => i.kind === "question" && !i.answered);
  if (question) all.push({ kind: "question", item: question });
  const approval = [...items].reverse().find((i): i is ApprovalItem => i.kind === "approval_request" && i.decision === null);
  if (approval) all.push({ kind: "approval", item: approval });
  if (changeSet && changeSet.state === "pending" && session.state === "needs_you" && session.waitingFor === "approve_push") all.push({ kind: "push", changeSet });
  if (forge) all.push({ kind: "forge", item: forge });
  if (all.length === 0) return null;
  const want = { approve_push: "push", answer_question: "question", approve_tool: "approval" }[String(session.waitingFor)];
  return all.find((p) => p.kind === want) ?? all[0]!;
}

/** What happens to a message, said before it is sent. */
export function deliveryHint(state: string): string {
  switch (state) {
    case "working":
      return "It starts when the current work is done.";
    case "queued":
      return "It waits until the agent runs.";
    case "failed":
      return "This session failed, so the agent may not answer.";
    default:
      return "The agent reads it and continues.";
  }
}

export function deliveryNote(delivery: string): string | null {
  switch (delivery) {
    case "sending":
      return "Sending";
    case "queued":
      return "Waits in the queue as its own run";
    default:
      return null;
  }
}
