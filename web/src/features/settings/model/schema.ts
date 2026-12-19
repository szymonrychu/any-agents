import type { ComponentType } from "react";
import type { JsonSchema } from "@/api";
import { capitalize } from "@/ui";
import { PluginsWidget } from "../form/PluginsWidget";
import { SkillsWidget } from "../form/SkillsWidget";
import { isServerField, lastKey, pathText, plainTitle } from "./path";
import type { Path } from "./path";

/** Container levels (objects and lists) below spec that the form builds widgets for. Deeper values are a small YAML block. */
export const MAX_FORM_DEPTH = 5;

export type FieldKind =
  | "string"
  | "text"
  | "number"
  | "boolean"
  | "enum"
  | "ref"
  | "secretRef"
  | "secretPair"
  | "list"
  | "map"
  | "object"
  | "choice"
  | "yaml";

export interface FieldChoice {
  label: string;
  schema: JsonSchema;
  field: FieldDesc;
}

export interface FieldDesc {
  path: Path;
  key: string;
  /** plain words made from the field name */
  title: string;
  /** the real path, shown as support text */
  pathText: string;
  /** first sentence of the description */
  help?: string;
  /** the rest of the description, behind "More" */
  more?: string;
  kind: FieldKind;
  required: boolean;
  type?: string;
  default?: unknown;
  placeholder?: string;
  enum?: string[];
  minimum?: number;
  maximum?: number;
  minLength?: number;
  maxLength?: number;
  minItems?: number;
  maxItems?: number;
  pattern?: string;
  format?: string;
  /** rules of the schema in plain words: bounds, patterns and x-kubernetes-validations messages */
  hints: string[];
  children?: FieldDesc[];
  /** list item or map value */
  item?: FieldDesc;
  choices?: FieldChoice[];
  /** for a secretPair: the sibling string that holds the key inside the Secret */
  pairKey?: FieldDesc;
  /** for a secretRef: the value its sibling "type" must have for the reference to be a Secret */
  onlyType?: string;
  /** for refs: the kind of object whose names are offered */
  refKind?: string;
  depth: number;
  schema: JsonSchema;
}

const REF_BY_PARENT: Record<string, string> = {
  modelConfig: "ModelConfig",
  modelConfigRef: "ModelConfig",
  harnessRef: "Harness",
  templateRef: "AgentTemplate",
  egressPolicyRefs: "EgressPolicy",
  server: "RemoteMCPServer",
};

/** Which kind of object a "name" field points at, from where it sits. */
export function refKindFor(path: Path): string | undefined {
  if (lastKey(path) !== "name") return undefined;
  const keys = path.filter((s): s is string => typeof s === "string");
  const parent = keys[keys.length - 2];
  if (!parent) return undefined;
  if (parent === "ref" && keys[keys.length - 3] === "template") return "AgentTemplate";
  return REF_BY_PARENT[parent];
}

/** The kinds whose names the form of this schema offers: only those are worth asking the server for. */
export function refKindsOf(schema: JsonSchema | undefined): string[] {
  const found = new Set<string>();
  const walk = (s: JsonSchema | undefined, parent: string, depth: number) => {
    if (!s || depth > 12) return;
    if (parent === "template" && s.properties?.ref) found.add("AgentTemplate");
    for (const [key, child] of Object.entries(s.properties ?? {})) {
      const kind = REF_BY_PARENT[key];
      if (kind && child.properties?.name) found.add(kind);
      walk(child, key, depth + 1);
    }
    if (s.items) walk(s.items, parent, depth + 1);
    if (typeof s.additionalProperties === "object") walk(s.additionalProperties, parent, depth + 1);
  };
  walk(schema, "", 0);
  return [...found];
}

function splitHelp(description: string | undefined): { help?: string; more?: string } {
  if (!description) return {};
  const flat = capitalize(description.replace(/\s+/g, " ").trim());
  if (!flat) return {};
  const m = /^(.+?[.!?])(?:\s+(.+))?$/.exec(flat);
  if (!m) return { help: flat };
  return m[2] ? { help: m[1], more: m[2] } : { help: m[1] };
}

const LONG_KEY = /prompt|instruction|systemmessage|script|body|template/i;

/** Long text: the schema says so, or the field is known to hold paragraphs. Everything else is one line until its value has a line break. */
function isLongText(key: string, schema: JsonSchema): boolean {
  if (schema.format === "textarea" || schema.format === "multiline") return true;
  if (/description$/i.test(key)) return false;
  if ((schema.maxLength ?? 0) > 1000) return true;
  return LONG_KEY.test(key) && !/name$/i.test(key);
}

/** "at most one of the fields in [maxTokens maxCompletionTokens] may be set" becomes "Set only one: Max tokens or Max completion tokens". */
export function plainRule(msg: string): string {
  const m = /^(at most|exactly|at least) one of the fields in \[([^\]]+)\] (?:may|must) be set$/i.exec(msg.trim());
  if (!m) return msg.replace(/\b[a-z]+(?:[A-Z][a-z0-9]*)+\b/g, (w) => plainTitle(w).toLowerCase());
  const names = m[2]!.trim().split(/\s+/).map(plainTitle);
  const list = names.length > 1 ? `${names.slice(0, -1).join(", ")} or ${names[names.length - 1]}` : names[0]!;
  const head = { "at most": "Set only one", exactly: "Set exactly one", "at least": "Set at least one" }[m[1]!.toLowerCase() as "at most" | "exactly" | "at least"];
  return `${head}: ${list}`;
}

function ruleHints(schema: JsonSchema, required = false): string[] {
  const out: string[] = [];
  const rules = schema["x-kubernetes-validations"];
  if (Array.isArray(rules)) {
    for (const r of rules) {
      const msg = (r as { message?: unknown }).message;
      if (typeof msg === "string" && msg && !/(must not|cannot|can not) be empty/i.test(msg)) out.push(capitalize(plainRule(msg)));
    }
  }
  if (typeof schema.minimum === "number") out.push(`At least ${schema.minimum}`);
  if (typeof schema.maximum === "number") out.push(`At most ${schema.maximum}`);
  if (typeof schema.minLength === "number" && schema.minLength > (required ? 1 : 0)) out.push(`At least ${schema.minLength} ${schema.minLength === 1 ? "character" : "characters"}`);
  if (typeof schema.minItems === "number" && schema.minItems > 0) out.push(`At least ${schema.minItems} ${schema.minItems === 1 ? "item" : "items"}`);
  return out;
}

function isNullBranch(s: JsonSchema): boolean {
  return s.type === "null";
}

function branchLabel(s: JsonSchema, i: number): string {
  if (typeof s.title === "string") return s.title;
  if (Array.isArray(s.enum) && s.enum.length === 1) return String(s.enum[0]);
  if (s.properties) {
    const req = Array.isArray(s.required) ? (s.required as string[]) : [];
    const first = req[0] ?? Object.keys(s.properties)[0];
    if (first) return plainTitle(first);
  }
  if (typeof s.type === "string") return plainTitle(s.type);
  return `Option ${i + 1}`;
}

export interface DescribeOptions {
  depth?: number;
}

export type FieldWidget = ComponentType<{ desc: FieldDesc; path: Path }>;

const FIELD_WIDGETS = new Map<string, FieldWidget>();

export function registerFieldWidget(kind: string, path: string, widget: FieldWidget): void {
  FIELD_WIDGETS.set(`${kind}:${path}`, widget);
}

export const fieldWidgetFor = (kind: string | undefined, path: Path): FieldWidget | undefined => (kind ? FIELD_WIDGETS.get(`${kind}:${pathText(path)}`) : undefined);

registerFieldWidget("AgentTemplate", "spec.skills", SkillsWidget);
registerFieldWidget("Agent", "spec.template.inline.skills", SkillsWidget);
registerFieldWidget("AgentTemplate", "spec.plugins", PluginsWidget);
registerFieldWidget("Agent", "spec.template.inline.plugins", PluginsWidget);

/** Makes the form description of one schema node. */
export function describeField(key: string, schema: JsonSchema, path: Path, required: boolean, depth = 0): FieldDesc {
  const { help, more } = splitHelp(typeof schema.description === "string" ? schema.description : undefined);
  const base: FieldDesc = {
    path,
    key,
    title: plainTitle(key),
    pathText: path.map((s) => (typeof s === "number" ? `[${s}]` : s)).join(".").replace(/\.\[/g, "["),
    help,
    more,
    kind: "string",
    required,
    default: schema.default,
    hints: ruleHints(schema, required),
    depth,
    schema,
  };
  if (schema.default !== undefined && schema.default !== null && typeof schema.default !== "object") base.placeholder = String(schema.default);
  if (typeof schema.minimum === "number") base.minimum = schema.minimum;
  if (typeof schema.maximum === "number") base.maximum = schema.maximum;
  if (typeof schema.minLength === "number") base.minLength = schema.minLength;
  if (typeof schema.maxLength === "number") base.maxLength = schema.maxLength;
  if (typeof schema.minItems === "number") base.minItems = schema.minItems;
  if (typeof schema.maxItems === "number") base.maxItems = schema.maxItems;
  if (typeof schema.pattern === "string") base.pattern = schema.pattern;
  if (typeof schema.format === "string") base.format = schema.format;

  const variants = (schema.oneOf ?? schema.anyOf) as JsonSchema[] | undefined;
  if (Array.isArray(variants)) {
    const real = variants.filter((v) => !isNullBranch(v));
    if (real.length >= 2) {
      base.kind = "choice";
      base.choices = real.map((s, i) => ({ label: branchLabel(s, i), schema: s, field: describeField(key, { ...s, description: schema.description }, path, required, depth) }));
      return base;
    }
    if (real.length === 1 && real[0]) return describeField(key, { ...real[0], description: schema.description ?? real[0].description }, path, required, depth);
  }

  const type = Array.isArray(schema.type) ? (schema.type as string[]).find((t) => t !== "null") : (schema.type as string | undefined);
  base.type = type;

  if (schema["x-kubernetes-int-or-string"] === true) return base;

  if (Array.isArray(schema.enum) && schema.enum.every((v) => typeof v === "string")) {
    base.kind = "enum";
    base.enum = schema.enum as string[];
    return base;
  }

  switch (type) {
    case "string": {
      const ref = refKindFor(path);
      if (ref) {
        base.kind = "ref";
        base.refKind = ref;
      } else if (isLongText(key, schema)) base.kind = "text";
      return base;
    }
    case "integer":
    case "number":
      base.kind = "number";
      return base;
    case "boolean":
      base.kind = "boolean";
      return base;
    case "array": {
      const items = schema.items as JsonSchema | undefined;
      if (!items || depth + 1 > MAX_FORM_DEPTH) return { ...base, kind: "yaml" };
      base.kind = "list";
      base.item = describeField(key, items, [...path, 0], false, depth + 1);
      return base;
    }
    case "object": {
      if (depth + 1 > MAX_FORM_DEPTH) return { ...base, kind: "yaml" };
      const props = schema.properties;
      if (props && Object.keys(props).length > 0) {
        const req = new Set(Array.isArray(schema.required) ? (schema.required as string[]) : []);
        if (isSecretRef(key, props)) {
          base.kind = "secretRef";
          const types = props.type?.enum;
          if (Array.isArray(types) && types.includes("Secret") && types.length > 1) base.onlyType = "Secret";
          base.children = Object.entries(props).map(([k, v]) => describeField(k, v, [...path, k], req.has(k), depth + 1));
          return base;
        }
        base.kind = "object";
        base.children = pairSecrets(Object.entries(props).map(([k, v]) => describeField(k, v, [...path, k], req.has(k), depth + 1)));
        return base;
      }
      const addl = schema.additionalProperties;
      if (addl && typeof addl === "object" && !(addl as JsonSchema).properties && ((addl as JsonSchema).type === "string" || (addl as JsonSchema).type === "integer" || (addl as JsonSchema).type === "boolean")) {
        base.kind = "map";
        base.item = describeField(key, addl as JsonSchema, [...path, ""], false, depth + 1);
        return base;
      }
      return { ...base, kind: "yaml" };
    }
    default:
      return { ...base, kind: "yaml" };
  }
}

function isSecretRef(key: string, props: Record<string, JsonSchema>): boolean {
  return "name" in props && "key" in props && props.name?.type === "string" && props.key?.type === "string" && /secret|valueFrom|credentialRef/i.test(key);
}

/** Top-level fields of an object schema, required first, then in the schema's order. */
export function describeObject(schema: JsonSchema, path: Path, depth = 0): FieldDesc[] {
  const props = schema.properties ?? {};
  const req = new Set(Array.isArray(schema.required) ? (schema.required as string[]) : []);
  return pairSecrets(Object.entries(props).map(([k, v]) => describeField(k, v, [...path, k], req.has(k), depth)));
}

/** A string field "xSecret" and its sibling string "xSecretKey" are one Secret name and key: the pair is one field. */
function pairSecrets(fields: FieldDesc[]): FieldDesc[] {
  const keyed = new Set<string>();
  const out = fields.map((f) => {
    const key = fields.find((k) => k.key === `${f.key}Key` && /Secret$/.test(f.key) && f.kind === "string" && k.kind === "string");
    if (!key) return f;
    keyed.add(key.key);
    return { ...f, kind: "secretPair" as const, pairKey: key };
  });
  return out.filter((f) => !keyed.has(f.key));
}

/** The document the editor validates and edits: apiVersion, kind, metadata and the CRD's spec. */
export function rootSchema(spec: JsonSchema): JsonSchema {
  return {
    type: "object",
    required: ["apiVersion", "kind", "metadata"],
    properties: {
      apiVersion: { type: "string" },
      kind: { type: "string" },
      metadata: {
        type: "object",
        required: ["name"],
        properties: {
          name: { type: "string", minLength: 1, maxLength: 253, pattern: "^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$" },
          namespace: { type: "string" },
          labels: { type: "object", additionalProperties: { type: "string" } },
          annotations: { type: "object", additionalProperties: { type: "string" } },
        },
      },
      spec,
    },
  };
}

// ---------- fields the form does not show ----------

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

/** Paths in the document that the schema does not know. The API server would prune them; the editor keeps and lists them. */
export function unknownPaths(js: unknown, schema: JsonSchema, path: Path = []): Path[] {
  if (Array.isArray(js)) {
    const items = schema.items as JsonSchema | undefined;
    if (!items) return [];
    return js.flatMap((v, i) => unknownPaths(v, items, [...path, i]));
  }
  if (!isObj(js)) return [];
  if (schema["x-kubernetes-preserve-unknown-fields"] === true) return [];
  const props = schema.properties;
  const addl = schema.additionalProperties;
  const out: Path[] = [];
  for (const [k, v] of Object.entries(js)) {
    if (isServerField([...path, k])) continue;
    const child = props?.[k];
    if (child) out.push(...unknownPaths(v, child, [...path, k]));
    else if (addl && typeof addl === "object") out.push(...unknownPaths(v, addl as JsonSchema, [...path, k]));
    else if (addl === true) continue;
    else if (props || schema.type === "object") out.push([...path, k]);
  }
  return out;
}

function valueAtPath(js: unknown, path: Path): unknown {
  let cur: unknown = js;
  for (const seg of path) {
    if (cur === null || typeof cur !== "object") return undefined;
    cur = (cur as Record<string | number, unknown>)[seg];
  }
  return cur;
}

/** Present values that the form shows only as a YAML block: free-form objects and values deeper than the form builds. */
export function complexPaths(js: unknown, fields: FieldDesc[]): Path[] {
  const out: Path[] = [];
  const walk = (f: FieldDesc, concrete: Path) => {
    const v = valueAtPath(js, concrete);
    if (v === undefined || v === null) return;
    if (f.kind === "yaml") {
      out.push(concrete);
      return;
    }
    if (f.kind === "object" || f.kind === "secretRef") for (const c of f.children ?? []) walk(c, [...concrete, c.key]);
    else if (f.kind === "list" && f.item && Array.isArray(v)) v.forEach((_, i) => walk(f.item!, [...concrete, i]));
    else if (f.kind === "choice") {
      const hit = f.choices?.find((c) => matchesBranch(c.schema, v));
      if (!hit) out.push(concrete);
      else if (hit.field.kind === "object") for (const c of hit.field.children ?? []) walk(c, [...concrete, c.key]);
    }
  };
  for (const f of fields) walk(f, f.path);
  return out;
}

/** Cheap structural test of a value against a oneOf branch: required keys exist and the type fits. */
export function matchesBranch(branch: JsonSchema, value: unknown): boolean {
  const t = branch.type;
  if (t === "object") {
    if (!isObj(value)) return false;
    const req = Array.isArray(branch.required) ? (branch.required as string[]) : [];
    const keys = Object.keys(branch.properties ?? {});
    return req.every((k) => k in value) && Object.keys(value).every((k) => keys.length === 0 || keys.includes(k));
  }
  if (t === "array") return Array.isArray(value);
  if (t === "integer" || t === "number") return typeof value === "number";
  if (t === "boolean") return typeof value === "boolean";
  if (Array.isArray(branch.enum)) return branch.enum.includes(value);
  if (t === "string") return typeof value === "string";
  return true;
}
