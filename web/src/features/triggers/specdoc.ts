import { stringify } from "yaml";
import { toJS } from "../settings/model/doc";

const API_VERSION = "console.szymonrychu.github.io/v1alpha1";

/** The document the editor works on: the object around its spec, so the shared editor and its schema check apply as they are. */
export function docText(kind: "Webhook" | "Schedule", name: string, spec: Record<string, unknown>): string {
  return stringify({ apiVersion: API_VERSION, kind, metadata: { name }, spec }, { lineWidth: 0 });
}

export type SpecRead = { ok: true; spec: Record<string, unknown>; name: string } | { ok: false; error: string };

/** The spec and the name in the document text. */
export function specOf(text: string): SpecRead {
  const js = toJS(text) as { metadata?: { name?: unknown }; spec?: unknown } | null;
  const name = js?.metadata?.name;
  if (!js || typeof js.spec !== "object" || js.spec === null || Array.isArray(js.spec)) return { ok: false, error: "The document needs a spec." };
  return { ok: true, spec: js.spec as Record<string, unknown>, name: typeof name === "string" ? name : "" };
}

/** A name the cluster accepts: lower case letters, digits, hyphens and dots. */
export const NAME_RULE = /^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$/;

/** The next free "<name>-copy", "<name>-copy-2" ... */
export function copyName(name: string, taken: readonly string[]): string {
  let candidate = `${name}-copy`;
  for (let i = 2; taken.includes(candidate); i++) candidate = `${name}-copy-${i}`;
  return candidate;
}
