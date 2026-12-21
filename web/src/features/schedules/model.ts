import { GLOBAL_PROJECT } from "@/api";
import type { ProjectOption, Schedule } from "@/api";
import { describeCron } from "../triggers/builder";
import { isValidTimeZone, parseCron } from "../triggers/cron";
import { ago, runShape, runWord, whenText } from "../triggers/format";
import type { TriggerRow } from "../triggers/rows";
import { NAME_RULE } from "../triggers/specdoc";

export const agentOf = (s: Schedule): string => (typeof s.spec.agent === "string" ? s.spec.agent : "");

/** The project a schedule binds its runs to: its own `spec.project`, else the project on screen. */
export const boundProject = (s: Schedule, chosen: string): string => (typeof s.spec.project === "string" && s.spec.project !== "" ? s.spec.project : chosen);

export const projectTitle = (id: string, projects: ProjectOption[]): string =>
  id === GLOBAL_PROJECT ? "Global" : (projects.find((p) => p.id === id)?.title ?? id);

export function rowOf(s: Schedule, project: string): TriggerRow {
  const l = s.lastRun;
  const next = s.nextRuns[0];
  return {
    name: s.name,
    on: !s.paused,
    agents: agentOf(s) ? [agentOf(s)] : [],
    readOnly: !s.managedBy.writable,
    last: l ? { at: l.at, word: runWord(l.state), shape: runShape(l.state), failed: l.state === "failed" } : null,
    nextAt: next ? Date.parse(next) : null,
    tz: s.timeZone,
    project,
  };
}

/** The schedule in plain words: "Every day at 06:30", or the cron text when the builder cannot say it. */
export const timeWords = (cron: string): string => describeCron(cron) ?? `Cron ${cron}`;

/** "On. Last run 2 h ago, done. Next run tomorrow 06:30" */
export function statusLine(s: Schedule, now: number): string {
  const last = s.lastRun ? `Last run ${ago(s.lastRun.at, now)}, ${runWord(s.lastRun.state)}.` : "No runs yet.";
  if (s.paused) return `Paused. ${last} It does not run until you resume it.`;
  const next = s.nextRuns[0];
  return `On. ${last} ${next ? `Next run ${whenText(Date.parse(next), s.timeZone, now)}` : "No next run could be worked out."}`;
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

export interface ScheduleDraft {
  name: string;
  cron: string;
  timeZone: string;
  agent: string;
  prompt: string;
  policy: string;
}

export const emptyDraft = (): ScheduleDraft => ({ name: "", cron: "0 6 * * *", timeZone: browserZone(), agent: "", prompt: "", policy: "" });

export type DraftErrors = Partial<Record<keyof ScheduleDraft, string>>;

export function validateDraft(d: ScheduleDraft): DraftErrors {
  const e: DraftErrors = {};
  if (!NAME_RULE.test(d.name)) e.name = "Use lower case letters, digits and hyphens, such as weekly-review.";
  if (d.agent === "") e.agent = "Pick an agent.";
  if (d.prompt.trim() === "") e.prompt = "Write what the agent should do.";
  const c = parseCron(d.cron);
  if (!c.ok) e.cron = c.error;
  if (!isValidTimeZone(d.timeZone)) e.timeZone = "This is not a time zone the browser knows. Use a name like Europe/Berlin.";
  return e;
}

export function newScheduleSpec(d: ScheduleDraft): Record<string, unknown> {
  return {
    schedule: d.cron.trim().replace(/\s+/g, " "),
    timeZone: d.timeZone,
    agent: d.agent,
    prompt: d.prompt,
    ...(d.policy.trim() ? { policyRef: { name: d.policy.trim() } } : {}),
  };
}

/** A copy starts paused so it does not run twice. */
export const copiedSpec = (spec: Record<string, unknown>): Record<string, unknown> => ({ ...structuredClone(spec), suspend: true });
