import { stringify } from "yaml";
import type { ConfigKind } from "@/api";
import { setAt } from "./doc";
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
export function newObjectText(kind: ConfigKind, name: string, namespace: string): string {
  const head = stringify({ apiVersion: `${kind.group}/${kind.version}`, kind: kind.kind, metadata: { name, namespace } }, { lineWidth: 0 });
  const req = (kind.schema.spec.required as string[] | undefined) ?? [];
  const fields = describeObject(kind.schema.spec, ["spec"]).filter((f) => req.includes(f.key));
  let text = head + "spec: {}\n";
  if (fields.length > 0) {
    text = head + "spec:\n" + fields.map((f) => stringify({ [f.key]: emptyValue(f) }, { lineWidth: 0 }).replace(/^(?=.)/gm, "  ")).join("");
  }
  return text;
}

/** A copy of an object under a new name. */
export function copyText(yaml: string, name: string): string {
  return setAt(yaml, ["metadata", "name"], name);
}

/** The next free "<name>-copy", "<name>-copy-2" ... */
export function copyName(name: string, taken: readonly string[]): string {
  let candidate = `${name}-copy`;
  for (let i = 2; taken.includes(candidate); i++) candidate = `${name}-copy-${i}`;
  return candidate;
}
