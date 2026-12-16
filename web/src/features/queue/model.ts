import type { QueueEntry, QueueState } from "@/api";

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
  quota_reset: "reset a quota",
};
export const operationWords = (op: string): string => OPERATIONS[op] ?? op.replace(/_/g, " ");
export const OPERATION_NAMES: readonly string[] = Object.keys(OPERATIONS);

/** "in 3 hours" or "2 minutes ago" for a time that may lie ahead. */
export function when(iso: string, now = Date.now()): string {
  const s = Math.round((Date.parse(iso) - now) / 1000);
  if (!Number.isFinite(s)) return "";
  const abs = Math.abs(s);
  const unit = abs < 90 ? `${abs} seconds` : abs < 5400 ? `${Math.round(abs / 60)} minutes` : abs < 129600 ? `${Math.round(abs / 3600)} hours` : `${Math.round(abs / 86400)} days`;
  return abs < 45 ? "now" : s >= 0 ? `in ${unit}` : `${unit} ago`;
}
