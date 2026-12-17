import { stringify } from "yaml";
import type { ConfigCrd } from "@/api";
import { removeAt, setAt, valueAt } from "./doc";
import { describeObject } from "./schema";
import type { FieldDesc } from "./schema";

/** A small valid-looking value for a field, used for new list rows and new objects. Required fields only. */
export function emptyValue(f: FieldDesc): unknown {
  switch (f.kind) {
    case "number":
      return f.minimum ?? 0;
    case "boolean":
      return false;
    case "enum":
      return f.default ?? f.enum?.[0] ?? "";
    case "list":
      return [];
    case "map":
    case "yaml":
      return {};
    case "choice":
      return f.choices?.[0] ? emptyValue(f.choices[0].field) : {};
    case "object":
    case "secretRef": {
      const out: Record<string, unknown> = {};
      for (const c of f.children ?? []) if (c.required) out[c.key] = emptyValue(c);
      return out;
    }
    default:
      return "";
  }
}

/** The text of a new object: kind, name and the required fields of the schema. */
export function newObjectText(kind: ConfigCrd, name: string, namespace: string): string {
  const head = stringify({ apiVersion: `${kind.group}/${kind.version}`, kind: kind.kind, metadata: { name, namespace } }, { lineWidth: 0 });
  const req = (kind.schema.spec.required as string[] | undefined) ?? [];
  const fields = describeObject(kind.schema.spec, ["spec"]).filter((f) => req.includes(f.key));
  let text = head + "spec: {}\n";
  if (fields.length > 0) {
    text = head + "spec:\n" + fields.map((f) => stringify({ [f.key]: emptyValue(f) }, { lineWidth: 0 }).replace(/^(?=.)/gm, "  ")).join("");
  }
  return text;
}

const SERVER_FIELDS = ["uid", "resourceVersion", "creationTimestamp", "generation", "managedFields", "ownerReferences"];
/** The annotations the server refuses on a new object because they say git or Helm manage it. */
const MARKER_ANNOTATIONS = ["console.szymonrychu.github.io/source-repository", "console.szymonrychu.github.io/source-path", "meta.helm.sh/release-name"];

/** The text without what the server owns (uid, resourceVersion, status ...): for a diff a person reads. */
export function withoutServerFields(yaml: string): string {
  let text = yaml;
  for (const f of SERVER_FIELDS) if (valueAt(text, ["metadata", f]) !== undefined) text = removeAt(text, ["metadata", f]);
  if (valueAt(text, ["status"]) !== undefined) text = removeAt(text, ["status"]);
  return text;
}

/** A copy of an object under a new name: what the server filled in and what says git or Helm own it are left out. */
export function copyText(yaml: string, name: string): string {
  let text = setAt(yaml, ["metadata", "name"], name);
  for (const f of SERVER_FIELDS) if (valueAt(text, ["metadata", f]) !== undefined) text = removeAt(text, ["metadata", f]);
  if (valueAt(text, ["status"]) !== undefined) text = removeAt(text, ["status"]);
  if (valueAt(text, ["metadata", "labels", "app.kubernetes.io/managed-by"]) === "Helm") text = removeAt(text, ["metadata", "labels", "app.kubernetes.io/managed-by"]);
  for (const a of MARKER_ANNOTATIONS) if (valueAt(text, ["metadata", "annotations", a]) !== undefined) text = removeAt(text, ["metadata", "annotations", a]);
  for (const m of ["labels", "annotations"]) {
    const v = valueAt(text, ["metadata", m]);
    if (v && typeof v === "object" && Object.keys(v as object).length === 0) text = removeAt(text, ["metadata", m]);
  }
  return text;
}

/** The next free "<name>-copy", "<name>-copy-2" ... */
export function copyName(name: string, taken: readonly string[]): string {
  let candidate = `${name}-copy`;
  for (let i = 2; taken.includes(candidate); i++) candidate = `${name}-copy-${i}`;
  return candidate;
}
