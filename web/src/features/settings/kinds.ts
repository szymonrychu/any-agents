import { isRealTime } from "@/api";
import { epaperTime, isEpaper } from "@/theme/useEpaper";
import type { ConfigKind } from "@/api";

export interface KindGroup {
  title: string;
  kinds: ConfigKind[];
}

const KAGENT_SECTIONS = ["agents", "models", "tools", "network", "runtime"];

/** The kinds of the server in the groups of the list: kagent, this service, Matrix, secrets. Sections keep the server's order. */
export function groupKinds(kinds: readonly ConfigKind[]): KindGroup[] {
  const by = (pick: (k: ConfigKind) => boolean) => kinds.filter(pick);
  const kagent = KAGENT_SECTIONS.flatMap((s) => by((k) => k.section === s));
  const groups: KindGroup[] = [
    { title: "kagent", kinds: kagent },
    { title: "This service", kinds: by((k) => k.section === "console" && k.id !== SECRETS) },
    { title: "Matrix", kinds: by((k) => k.section === "matrix") },
    { title: "Secrets", kinds: by((k) => k.id === SECRETS) },
  ];
  const known = new Set(groups.flatMap((g) => g.kinds.map((k) => k.id)));
  const rest = by((k) => !known.has(k.id));
  if (rest.length) groups.push({ title: "Other", kinds: rest });
  return groups.filter((g) => g.kinds.length > 0);
}

export const SECRETS = "secrets";

/** What a kind is for, in one short sentence. A kind that is not here has none: the title says enough. */
export const KIND_BLURBS: Record<string, string> = {
  agents: "What runs your work",
  agenttemplates: "A starting point for new agents",
  modelconfigs: "Which model answers and how to reach it",
  remotemcpservers: "Tools that agents may call",
  egresspolicies: "Where agents may connect to",
  harnesses: "The program an agent runs in",
  repositories: "Code the agents may work on",
  runpolicies: "How many runs, and when",
  matrixconnectors: "The connection to Matrix",
  matrixrooms: "Chats the agents answer in",
  matrixaccessrules: "Who may talk to the agents",
  secrets: "Names and keys only, never values",
};

/** The pages of Settings that are not kinds. A kind id never equals one of these. */
export const PAGES = ["appearance", "alerts", "agent-tools", "matrix", "queue", "activity"] as const;

/** "ModelConfig" becomes "Model config". */
export function singular(k: Pick<ConfigKind, "kind">): string {
  if (k.kind === "RemoteMCPServer") return "MCP server";
  const words = k.kind.replace(/([a-z0-9])([A-Z])/g, "$1 $2").toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

/** In an address a cluster-scoped kind has "-" for the namespace. */
export const nsSegment = (namespace: string): string => (namespace === "" ? "-" : encodeURIComponent(namespace));
export const nsFromSegment = (segment: string): string => (segment === "-" ? "" : segment);

export const kindPath = (kind: string): string => `/settings/${encodeURIComponent(kind)}`;

/** The stable address of an object: /settings/<kind>/<namespace>/<name>. */
export const objectPath = (kind: string, namespace: string, name: string): string => `${kindPath(kind)}/${nsSegment(namespace)}/${encodeURIComponent(name)}`;

export function kindById(kinds: ConfigKind[] | undefined, id: string): ConfigKind | undefined {
  return kinds?.find((k) => k.id === id);
}

/** "3 minutes ago", for the line that says who changed an object. */
export function ago(iso: string, now = Date.now()): string {
  if (!isRealTime(iso)) return "a while ago";
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (!Number.isFinite(s)) return "a while ago";
  if (isEpaper()) return epaperTime(Date.parse(iso));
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

/** "Model configs" becomes "model configs", "MCP servers" stays "MCP servers". */
export const lowerTitle = (t: string): string => (/^([A-Z]{2}|Matrix)/.test(t) ? t : t.charAt(0).toLowerCase() + t.slice(1));

/** "agent" becomes "an agent", "model config" becomes "a model config". */
export const withArticle = (w: string): string => `${/^[aeiou]/i.test(w) && !/^MCP/.test(w) ? "an" : "a"} ${w}`;

export function pluralize(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** A page address is a link only when it is http or https. */
export function safeHttpUrl(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  try {
    const u = new URL(value);
    return u.protocol === "http:" || u.protocol === "https:" ? u.href : undefined;
  } catch {
    return undefined;
  }
}

/** The namespaces to choose from: those the objects of a kind are in, else those of the agents. */
export function knownNamespaces(...lists: (readonly { namespace: string }[] | undefined)[]): string[] {
  for (const l of lists) {
    const ns = [...new Set((l ?? []).map((o) => o.namespace).filter(Boolean))].sort();
    if (ns.length > 0) return ns;
  }
  return [];
}
