import { Validator } from "@cfworker/json-schema";
import { patternWords } from "./pattern";
import type { JsonSchema } from "@/api";
import { artifactProblems } from "./artifact";
import { parseProblems, parseText, spanAt } from "./doc";
import type { ParseProblem } from "./doc";
import { parsePathText, pathText } from "./path";
import type { Path } from "./path";

export interface Problem {
  path: Path;
  message: string;
  from: number;
  to: number;
  line: number;
  source: "schema" | "server";
}

export interface ValidationResult {
  /** YAML that does not parse. When there are any, the form shows these instead of values. */
  syntax: ParseProblem[];
  problems: Problem[];
}

const KNOWN_FORMATS = new Set(["date-time", "date", "time", "email", "hostname", "ipv4", "ipv6", "uri", "uuid", "regex", "duration"]);

const POSIX: Record<string, string> = { space: "\\s", alpha: "a-zA-Z", digit: "0-9", alnum: "a-zA-Z0-9", upper: "A-Z", lower: "a-z", punct: "!-/:-@\\[-`{-~" };

/** Go patterns may use POSIX classes. Returns a pattern JavaScript can run, or null to skip the check. */
export function jsPattern(p: string): string | null {
  const fixed = p.replace(/\[:(\w+):\]/g, (_m, name: string) => POSIX[name] ?? "");
  try {
    new RegExp(fixed, "u");
    return fixed;
  } catch {
    return null;
  }
}

/** The CRD's structural schema, made readable by a draft 7 validator: nullable, int-or-string, no kubernetes extensions. */
export function normalizeSchema(schema: JsonSchema): JsonSchema {
  const walk = (node: unknown): unknown => {
    if (Array.isArray(node)) return node.map(walk);
    if (typeof node !== "object" || node === null) return node;
    const out: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(node as Record<string, unknown>)) {
      if (k.startsWith("x-kubernetes-")) continue;
      if (k === "format" && typeof v === "string" && !KNOWN_FORMATS.has(v)) continue;
      if (k === "default" || k === "description") continue;
      if (k === "pattern" && typeof v === "string") {
        const ok = jsPattern(v);
        if (ok) out[k] = ok;
        continue;
      }
      out[k] = k === "properties" ? Object.fromEntries(Object.entries(v as Record<string, unknown>).map(([pk, pv]) => [pk, walk(pv)])) : walk(v);
    }
    const src = node as Record<string, unknown>;
    if (src["x-kubernetes-int-or-string"] === true) {
      delete out.type;
      out.type = ["integer", "string"];
    }
    if (src.nullable === true) {
      delete out.nullable;
      if (typeof out.type === "string") out.type = [out.type, "null"];
      else if (Array.isArray(out.type) && !out.type.includes("null")) out.type = [...(out.type as string[]), "null"];
    }
    return out;
  };
  return walk(schema) as JsonSchema;
}

export function makeValidator(schema: JsonSchema): (value: unknown) => { path: Path; message: string }[] {
  const normal = normalizeSchema(schema);
  const validator = new Validator(normal as never, "7", false);
  return (value) => {
    const result = validator.validate(value);
    if (result.valid) return [];
    const out: { path: Path; message: string }[] = [];
    const seen = new Set<string>();
    for (const e of result.errors) {
      if (["properties", "items", "allOf", "$ref", "additionalProperties", "oneOf", "anyOf", "if", "then", "else"].includes(e.keyword)) continue;
      const base = e.instanceLocation === "#" ? [] : e.instanceLocation.slice(2).split("/").map(decodePointer).map((s) => (/^\d+$/.test(s) ? Number(s) : s));
      let path: Path = base;
      let message = e.error;
      if (e.keyword === "required") {
        const prop = /"([^"]+)"/.exec(e.error)?.[1];
        if (prop) {
          path = [...base, prop];
          message = "This is required";
        }
      } else {
        message = plainMessage(e.keyword, e.error, lookup(normal, e.keywordLocation));
        if (e.keyword === "maxLength") {
          const at = base.reduce<unknown>((v, k) => (v !== null && typeof v === "object" ? (v as Record<string | number, unknown>)[k] : undefined), value);
          if (typeof at === "string") message = `At most ${String(lookup(normal, e.keywordLocation))} characters, this has ${at.length}`;
        }
      }
      const key = `${pathText(path)}|${message}`;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ path, message });
    }
    return out;
  };
}

const decodePointer = (s: string): string => s.replace(/~1/g, "/").replace(/~0/g, "~");

function lookup(schema: unknown, keywordLocation: string): unknown {
  let cur: unknown = schema;
  for (const raw of keywordLocation.replace(/^#\/?/, "").split("/").filter(Boolean)) {
    if (cur === null || typeof cur !== "object") return undefined;
    cur = (cur as Record<string, unknown>)[decodePointer(raw)];
  }
  return cur;
}

function plainMessage(keyword: string, raw: string, limit: unknown): string {
  switch (keyword) {
    case "type": {
      const want = /Expected "([^"]+)"/.exec(raw)?.[1] ?? "";
      return want === "integer" ? "Must be a whole number" : want === "number" ? "Must be a number" : want === "string" ? "Must be text" : want === "boolean" ? "Must be on or off" : want ? `Must be a ${want}` : "Wrong kind of value";
    }
    case "minimum":
      return `Must be at least ${String(limit)}`;
    case "maximum":
      return `Must be at most ${String(limit)}`;
    case "exclusiveMinimum":
      return `Must be more than ${String(limit)}`;
    case "exclusiveMaximum":
      return `Must be less than ${String(limit)}`;
    case "minLength":
      return `Must have at least ${String(limit)} ${limit === 1 ? "character" : "characters"}`;
    case "maxLength":
      return `Must have at most ${String(limit)} ${limit === 1 ? "character" : "characters"}`;
    case "minItems":
      return `Must have at least ${String(limit)} ${limit === 1 ? "item" : "items"}`;
    case "maxItems":
      return `Must have at most ${String(limit)} ${limit === 1 ? "item" : "items"}`;
    case "pattern":
      return patternWords(String(limit));
    case "format":
      return `Must be a valid ${String(limit)}`;
    case "enum":
      return `Must be one of: ${Array.isArray(limit) ? limit.join(", ") : "the allowed values"}`;
    default:
      return raw;
  }
}

function toProblem(text: string, doc: ReturnType<typeof parseText>, path: Path, message: string, source: Problem["source"]): Problem {
  const span = spanAt(text, path, doc, true);
  return { path, message, from: span?.from ?? 0, to: Math.max(span?.to ?? 1, (span?.from ?? 0) + 1), line: span?.startLine ?? 1, source };
}

/** Parses, then checks the document against the schema. Error paths become text ranges. */
export function validateText(text: string, schema: JsonSchema): ValidationResult {
  const syntax = parseProblems(text);
  if (syntax.length > 0) return { syntax, problems: [] };
  const doc = parseText(text);
  const js = doc.toJS();
  if (js === null || typeof js !== "object" || Array.isArray(js)) {
    return { syntax: [], problems: [{ path: [], message: "The document must be one object", from: 0, to: Math.max(1, text.length), line: 1, source: "schema" }] };
  }
  const schemaFound = makeValidator(schema)(js);
  const known = new Set(schemaFound.map((f) => pathText(f.path)));
  const found = [...schemaFound, ...artifactProblems(js).filter((f) => !known.has(pathText(f.path)))];
  return { syntax: [], problems: found.map((f) => toProblem(text, doc, f.path, f.message, "schema")) };
}

/** Server field errors (dotted paths) placed at their fields. */
export function serverProblems(text: string, errors: { path: string; message: string }[]): Problem[] {
  const doc = parseText(text);
  return errors.map((e) => toProblem(text, doc, parsePathText(e.path), e.message, "server"));
}
