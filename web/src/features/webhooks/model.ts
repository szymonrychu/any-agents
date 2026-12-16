import type { Webhook } from "@/api";
import { NAME_RULE } from "../triggers/specdoc";
import { ago, outcomeShape, outcomeWord } from "../triggers/format";
import type { TriggerRow } from "../triggers/rows";

export const PROVIDERS = ["GitHub", "GitLab", "Generic"] as const;
export type Provider = (typeof PROVIDERS)[number];

export const SIGNATURE_BY_PROVIDER: Record<Provider, string> = { GitHub: "github-hmac-sha256", GitLab: "gitlab-token", Generic: "hmac-sha256" };

/** Event names the forges send that the console knows; Generic has free names. */
export const EVENTS: Record<Provider, readonly string[]> = {
  GitHub: ["pull_request", "pull_request_review_comment", "pull_request_review", "issue_comment"],
  GitLab: ["merge_request", "note"],
  Generic: [],
};

export const SIGNATURE_WORDS: Record<string, string> = {
  "github-hmac-sha256": "GitHub signs each delivery with the shared secret. A delivery that does not match is refused.",
  "gitlab-token": "GitLab sends the shared secret as a token. A delivery without it is refused.",
  "hmac-sha256": "The sender signs each delivery with the shared secret. A delivery that does not match is refused.",
};

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

export const providerOf = (spec: Record<string, unknown>): Provider => (PROVIDERS as readonly string[]).includes(String(spec.provider)) ? (spec.provider as Provider) : "GitHub";

/** The agents the rules of a webhook start, each once. */
export function agentsOf(spec: Record<string, unknown>): string[] {
  const rules = Array.isArray(spec.rules) ? spec.rules.filter(isObj) : [];
  return [...new Set(rules.map((r) => String(r.agent ?? "")).filter(Boolean))];
}

export function rowOf(w: Webhook): TriggerRow {
  const d = w.lastDelivery;
  const bad = !!d && (d.outcome === "failed" || d.outcome === "rejected");
  return {
    name: w.name,
    on: w.enabled,
    agents: agentsOf(w.spec),
    readOnly: !w.managedBy.writable,
    last: d ? { at: d.at, word: outcomeWord(d.outcome), shape: outcomeShape(d.outcome), failed: bad } : null,
  };
}

/** "On. Last delivery 8 min ago, accepted." */
export function statusLine(w: Webhook, now: number): string {
  const d = w.lastDelivery;
  const last = d ? `Last delivery ${ago(d.at, now)}, ${outcomeWord(d.outcome)}.` : "No deliveries yet.";
  return `${w.enabled ? "On" : "Off"}. ${last}`;
}

/** Where a spec must change when the provider does: what to drop and what the signature becomes. */
export function retargetOps(spec: Record<string, unknown>, to: Provider): { set: [string[], unknown][]; remove: string[][] } {
  const drop: Record<Provider, string[]> = {
    GitHub: ["projects", "generic"],
    GitLab: ["repositories", "generic"],
    Generic: ["repositories", "projects", "senders", "authors", "commenters"],
  };
  const set: [string[], unknown][] = [
    [["spec", "provider"], to],
    [["spec", "signature", "type"], SIGNATURE_BY_PROVIDER[to]],
  ];
  if (to === "Generic" && !isObj(spec.generic)) set.push([["spec", "generic"], { eventName: "event" }]);
  return { set, remove: drop[to].filter((k) => k in spec).map((k) => ["spec", k]) };
}

export interface WebhookDraft {
  name: string;
  provider: Provider;
  secretName: string;
  secretKey: string;
  /** GitHub: owner/name per line. GitLab: the project id per line, then its path if you like. */
  sources: string;
  /** logins, one per line: who may send and author */
  people: string;
  /** Generic: the one event name every delivery has */
  genericEvent: string;
  agent: string;
  ruleName: string;
  event: string;
  /** comma separated; empty is every action */
  actions: string;
  prompt: string;
}

export const emptyDraft = (): WebhookDraft => ({
  name: "",
  provider: "GitHub",
  secretName: "",
  secretKey: "WEBHOOK_SECRET",
  sources: "",
  people: "",
  genericEvent: "event",
  agent: "",
  ruleName: "rule",
  event: "pull_request",
  actions: "opened, reopened, synchronize",
  prompt: "A webhook delivery for you.\nEvent: {{.Event}}\nRepository: {{.Repository}}\nNumber: {{.Number}}",
});

export const lines = (text: string): string[] => text.split("\n").map((l) => l.trim()).filter(Boolean);
export const words = (text: string): string[] => text.split(",").map((l) => l.trim()).filter(Boolean);

export function projectsFromLines(list: string[]): { id: number; path?: string }[] {
  return list.map((l) => {
    const [id, path] = l.split(/\s+/, 2);
    return { id: Number(id), ...(path ? { path } : {}) };
  });
}

export const projectsOf = (text: string) => projectsFromLines(lines(text));

export type DraftErrors = Partial<Record<keyof WebhookDraft, string>>;

export function validateDraft(d: WebhookDraft): DraftErrors {
  const e: DraftErrors = {};
  if (!NAME_RULE.test(d.name)) e.name = "Use lower case letters, digits and hyphens, such as github-reviews.";
  if (d.secretName.trim() === "") e.secretName = "Name the Secret that holds the shared secret.";
  if (d.secretKey.trim() === "") e.secretKey = "Name the key inside the Secret.";
  if (d.provider === "GitHub") {
    const repos = lines(d.sources);
    if (repos.length === 0 || repos.some((r) => !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(r))) e.sources = "List repositories as owner/name, one per line.";
  } else if (d.provider === "GitLab") {
    const ps = projectsOf(d.sources);
    if (ps.length === 0 || ps.some((p) => !Number.isInteger(p.id) || p.id < 1)) e.sources = "List projects by their number, one per line.";
  } else if (!/^[A-Za-z0-9_.:-]+$/.test(d.genericEvent)) e.genericEvent = "Name the event every delivery has.";
  if (d.provider !== "Generic" && lines(d.people).length === 0) e.people = "Name at least one person, by login.";
  if (d.agent === "") e.agent = "Pick an agent.";
  if (d.provider !== "Generic" && d.event.trim() === "") e.event = "Name the event the rule listens to.";
  if (d.prompt.trim() === "") e.prompt = "Write what the agent should do.";
  return e;
}

/** The spec of a new webhook: where from, who may, and one rule. */
export function newWebhookSpec(d: WebhookDraft): Record<string, unknown> {
  const people = lines(d.people);
  const actions = words(d.actions);
  const spec: Record<string, unknown> = {
    provider: d.provider,
    signature: { type: SIGNATURE_BY_PROVIDER[d.provider], secretRef: { name: d.secretName.trim(), key: d.secretKey.trim() } },
  };
  if (d.provider === "GitHub") spec.repositories = lines(d.sources);
  if (d.provider === "GitLab") spec.projects = projectsOf(d.sources);
  if (d.provider === "Generic") spec.generic = { eventName: d.genericEvent.trim() };
  else {
    spec.senders = { logins: people };
    spec.authors = { logins: people };
  }
  spec.rules = [
    {
      name: d.ruleName.trim() || "rule",
      events: [{ name: (d.provider === "Generic" ? d.genericEvent : d.event).trim(), ...(d.provider !== "Generic" && actions.length ? { actions } : {}) }],
      agent: d.agent,
      prompt: d.prompt,
    },
  ];
  return spec;
}

/** A copy starts off so it does not run twice. */
export const copiedSpec = (spec: Record<string, unknown>): Record<string, unknown> => ({ ...structuredClone(spec), enabled: false });
