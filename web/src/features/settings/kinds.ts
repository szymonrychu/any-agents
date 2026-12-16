import type { ConfigKind } from "@/api";

export interface KindEntry {
  /** URL segment under /settings */
  slug: string;
  /** kagent kind, or null for the entries that are not kagent objects */
  kind: string | null;
  title: string;
  /** singular, for "New model" and the object header */
  singular: string;
  /** one line under the entry in the list of kinds */
  blurb: string;
  special?: "appearance";
}

export const KIND_ENTRIES: readonly KindEntry[] = [
  { slug: "models", kind: "ModelConfig", title: "Models", singular: "Model", blurb: "Which language models the agents can use" },
  { slug: "harnesses", kind: "Harness", title: "Harnesses", singular: "Harness", blurb: "The runtime an agent runs in" },
  { slug: "agent-templates", kind: "AgentTemplate", title: "Agent templates", singular: "Agent template", blurb: "Prompt, model and tools, and the agents that use them" },
  { slug: "egress-policies", kind: "EgressPolicy", title: "Egress policies", singular: "Egress policy", blurb: "Which hosts agents may reach" },
  { slug: "mcp-servers", kind: "RemoteMCPServer", title: "MCP servers", singular: "MCP server", blurb: "Tool servers the agents can call" },
  { slug: "appearance", kind: null, title: "Appearance", singular: "Appearance", blurb: "Theme, color, navigation", special: "appearance" },
];

/** The Agents objects have no entry of their own: they are the second group of the agent templates page. */
export const AGENTS_ENTRY: KindEntry = { slug: "agents", kind: "Agent", title: "Agents", singular: "Agent", blurb: "Agents that run a template on a harness" };

export function entryForSlug(slug: string | undefined): KindEntry | undefined {
  if (!slug) return undefined;
  return slug === AGENTS_ENTRY.slug ? AGENTS_ENTRY : KIND_ENTRIES.find((e) => e.slug === slug);
}

export function entryForKind(kind: string): KindEntry | undefined {
  return kind === AGENTS_ENTRY.kind ? AGENTS_ENTRY : KIND_ENTRIES.find((e) => e.kind === kind);
}

/** The slug of the page that lists an object: agents are listed with the agent templates. */
export function listSlug(slug: string): string {
  return slug === AGENTS_ENTRY.slug ? "agent-templates" : slug;
}

export const objectPath = (kind: string, name: string): string => `/settings/${entryForKind(kind)?.slug ?? kind}/${encodeURIComponent(name)}`;

export function crdOf(kinds: ConfigKind[] | undefined, kind: string): ConfigKind | undefined {
  return kinds?.find((k) => k.kind === kind);
}

/** "3 minutes ago", for the line that says who changed an object. */
export function ago(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (!Number.isFinite(s)) return "a while ago";
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return m === 1 ? "1 minute ago" : `${m} minutes ago`;
  const h = Math.round(m / 60);
  if (h < 24) return h === 1 ? "1 hour ago" : `${h} hours ago`;
  const d = Math.round(h / 24);
  return d === 1 ? "1 day ago" : `${d} days ago`;
}

/** "Changed over MCP 1 minute ago": who and when, from the actor of the last change. */
export function changedLine(actor: { kind: string; name: string; at: string } | undefined, now = Date.now()): string {
  if (!actor) return "Changed outside the console";
  const via = actor.kind === "mcp" ? "over MCP" : actor.kind === "person" ? `by ${actor.name}` : actor.kind === "git" ? "in git" : `by ${actor.name}`;
  return `Changed ${via} ${ago(actor.at, now)}`;
}

export function pluralize(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}
