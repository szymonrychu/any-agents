import type { Schedule, ScheduleInput } from "@/api";
import { describeCron } from "../triggers/builder";
import { isValidTimeZone, nextRuns, parseCron } from "../triggers/cron";
import { ago, runWord, whenText } from "../triggers/format";

export interface ScheduleForm {
  name: string;
  cron: string;
  timezone: string;
  agent: string;
  prompt: string;
  maxConcurrent: number;
}

export type ScheduleErrors = Partial<Record<keyof ScheduleForm, string>>;

/** Variables every schedule can use. The server lists any more. */
export const SCHEDULE_VARIABLES = ["date"] as const;

export const formOf = (s: Schedule): ScheduleForm => ({ name: s.name, cron: s.cron, timezone: s.timezone, agent: s.agent, prompt: s.prompt, maxConcurrent: s.maxConcurrent });

export function validate(f: ScheduleForm): ScheduleErrors {
  const e: ScheduleErrors = {};
  if (f.name.trim() === "") e.name = "Give it a name.";
  if (f.agent === "") e.agent = "Pick an agent.";
  if (f.prompt.trim() === "") e.prompt = "Write what the agent should do.";
  if (!Number.isInteger(f.maxConcurrent) || f.maxConcurrent < 1) e.maxConcurrent = "Use a whole number, 1 or more.";
  const c = parseCron(f.cron);
  if (!c.ok) e.cron = c.error;
  if (!isValidTimeZone(f.timezone)) e.timezone = "This is not a time zone the browser knows. Use a name like Europe/Berlin.";
  return e;
}

export const inputOf = (f: ScheduleForm, enabled: boolean, baseVersion?: number): ScheduleInput => ({
  name: f.name,
  cron: f.cron.trim().replace(/\s+/g, " "),
  timezone: f.timezone,
  enabled,
  agent: f.agent,
  prompt: f.prompt,
  maxConcurrent: f.maxConcurrent,
  ...(baseVersion !== undefined ? { baseVersion } : {}),
});

/** The schedule in plain words: "Every day at 06:30", or the cron text when the builder cannot say it. */
export const timeWords = (cron: string): string => describeCron(cron) ?? `Cron ${cron}`;

/** The next run of the saved schedule, computed here, or null. */
export function nextRun(s: Pick<Schedule, "cron" | "timezone" | "enabled">, now: number): number | null {
  return s.enabled ? (nextRuns(s.cron, s.timezone, now, 1)[0] ?? null) : null;
}

/** "On. Last run 2 h ago, done. Next run tomorrow 06:30" */
export function statusLine(s: Schedule, now: number): string {
  const last = s.lastRun ? `Last run ${ago(s.lastRun.at, now)}, ${runWord(s.lastRun.state)}.` : "No runs yet.";
  if (!s.enabled) return `Off. ${last} It does not run until you turn it on.`;
  const next = nextRun(s, now);
  return `On. ${last} ${next === null ? "No next run could be worked out." : `Next run ${whenText(next, s.timezone, now)}`}`;
}

/** The time zone of this browser, or UTC. */
export function browserZone(): string {
  try {
    const z = Intl.DateTimeFormat().resolvedOptions().timeZone;
    return z && isValidTimeZone(z) ? z : "UTC";
  } catch {
    return "UTC";
  }
}
