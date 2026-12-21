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
  /** Schedules only: the title of the project its runs are bound to. */
  project?: string;
}

/** Rows whose last delivery or run failed come first, then by name. Does not change the list it is given. */
export function sortRows<T extends TriggerRow>(rows: readonly T[]): T[] {
  return [...rows].sort((a, b) => {
    const fa = a.last?.failed ? 0 : 1;
    const fb = b.last?.failed ? 0 : 1;
    return fa - fb || a.name.localeCompare(b.name, undefined, { sensitivity: "base", numeric: true });
  });
}
