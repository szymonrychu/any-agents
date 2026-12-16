import type { TriggerRun } from "@/api";
import { ago, runWord, whenText } from "./format";

/** What a list row needs of a webhook or a schedule. */
export interface TriggerRow {
  id: string;
  name: string;
  enabled: boolean;
  agent: string;
  lastRun: TriggerRun | null;
  /** Schedules only: the next run as an instant, or null when it will not run. */
  nextAt?: number | null;
  /** Schedules only: the zone the next run is shown in. */
  tz?: string;
}

/** Rows whose last run failed come first, then by name. Does not change the list it is given. */
export function sortRows<T extends TriggerRow>(rows: readonly T[]): T[] {
  return [...rows].sort((a, b) => {
    const fa = a.lastRun?.state === "failed" ? 0 : 1;
    const fb = b.lastRun?.state === "failed" ? 0 : 1;
    return fa - fb || a.name.localeCompare(b.name, undefined, { sensitivity: "base", numeric: true });
  });
}

/**
 * The one line under the name: the agent, then what matters now. "researcher, next tomorrow 03:15" for a schedule that
 * is on, "researcher, 12 h ago" for a webhook, and only when it is the case "off" or "failed 9 h ago".
 */
export function rowText(row: TriggerRow, now: number): string {
  if (!row.enabled) return `${row.agent}, off`;
  const parts = [row.agent];
  const failed = row.lastRun?.state === "failed";
  if (failed && row.lastRun) parts.push(`failed ${ago(row.lastRun.at, now)}`);
  const next = row.nextAt !== undefined && row.nextAt !== null && row.tz ? `next ${whenText(row.nextAt, row.tz, now)}` : null;
  if (next) parts.push(next);
  else if (!failed) parts.push(row.lastRun ? (row.lastRun.state === "succeeded" ? ago(row.lastRun.at, now) : `${runWord(row.lastRun.state)} ${ago(row.lastRun.at, now)}`) : "never ran");
  return parts.join(", ");
}
