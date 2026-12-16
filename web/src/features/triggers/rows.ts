import { ago, whenText } from "./format";

/** What a list row needs of a webhook or a schedule. */
export interface TriggerRow {
  name: string;
  on: boolean;
  /** the agents its rules or its spec start */
  agents: string[];
  readOnly: boolean;
  /** the last delivery or run */
  last: { at: string; word: string; shape: string; failed: boolean } | null;
  /** Schedules only: the next run as an instant, or null when it will not run. */
  nextAt?: number | null;
  /** Schedules only: the zone the next run is shown in. */
  tz?: string;
}

/** Rows whose last delivery or run failed come first, then by name. Does not change the list it is given. */
export function sortRows<T extends TriggerRow>(rows: readonly T[]): T[] {
  return [...rows].sort((a, b) => {
    const fa = a.last?.failed ? 0 : 1;
    const fb = b.last?.failed ? 0 : 1;
    return fa - fb || a.name.localeCompare(b.name, undefined, { sensitivity: "base", numeric: true });
  });
}

/**
 * The one line under the name: the agents, then what matters now. "researcher, next tomorrow 03:15" for a schedule that
 * is on, "reviewer, accepted 12 h ago" for a webhook, and "off" or "failed 9 h ago" when that is the case.
 */
export function rowText(row: TriggerRow, now: number): string {
  const parts = [row.agents.join(" and ") || "no agent"];
  if (!row.on) parts.push("off");
  else {
    if (row.last?.failed) parts.push(`${row.last.word} ${ago(row.last.at, now)}`);
    const next = row.nextAt !== undefined && row.nextAt !== null && row.tz ? `next ${whenText(row.nextAt, row.tz, now)}` : null;
    if (next) parts.push(next);
    else if (!row.last?.failed) parts.push(row.last ? `${row.last.word} ${ago(row.last.at, now)}` : "nothing yet");
  }
  if (row.readOnly) parts.push("read only");
  return parts.join(", ");
}
