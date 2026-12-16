import type { Webhook, WebhookInput } from "@/api";
import { ago, runWord } from "../triggers/format";

export interface WebhookForm {
  name: string;
  signature: string;
  agent: string;
  prompt: string;
  maxRunsPerDay: number;
}

export type WebhookErrors = Partial<Record<keyof WebhookForm, string>>;

export const SIGNATURES = [
  { value: "hmac-sha256", label: "HMAC SHA-256 signature" },
  { value: "token", label: "Shared token" },
  { value: "none", label: "No signature" },
] as const;

export const SIGNATURE_HELP: Record<string, string> = {
  "hmac-sha256": "The sender signs each request with the secret. Requests that do not match are refused.",
  token: "The sender puts the secret in a header. Requests without it are refused.",
  none: "Anyone who knows the address can start the agent.",
};

export function signatureOptions(current: string): { value: string; label: string }[] {
  const list: { value: string; label: string }[] = SIGNATURES.map((s) => ({ ...s }));
  if (!list.some((s) => s.value === current)) list.push({ value: current, label: `Unknown (${current})` });
  return list;
}

export const formOf = (w: Webhook): WebhookForm => ({ name: w.name, signature: w.signature, agent: w.agent, prompt: w.prompt, maxRunsPerDay: w.maxRunsPerDay });

export function validate(f: WebhookForm): WebhookErrors {
  const e: WebhookErrors = {};
  if (f.name.trim() === "") e.name = "Give it a name.";
  if (f.agent === "") e.agent = "Pick an agent.";
  if (f.prompt.trim() === "") e.prompt = "Write what the agent should do.";
  if (!Number.isInteger(f.maxRunsPerDay) || f.maxRunsPerDay < 1) e.maxRunsPerDay = "Use a whole number, 1 or more.";
  return e;
}

export const inputOf = (f: WebhookForm, enabled: boolean, baseVersion?: number): WebhookInput => ({
  name: f.name,
  signature: f.signature,
  enabled,
  agent: f.agent,
  prompt: f.prompt,
  maxRunsPerDay: f.maxRunsPerDay,
  ...(baseVersion !== undefined ? { baseVersion } : {}),
});

/** "On. Last run 2 h ago, done." */
export function statusLine(w: Webhook, now: number): string {
  const last = w.lastRun ? `Last run ${ago(w.lastRun.at, now)}, ${runWord(w.lastRun.state)}.` : "No runs yet.";
  return `${w.enabled ? "On" : "Off"}. ${last}`;
}
