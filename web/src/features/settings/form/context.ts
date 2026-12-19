import { createContext, use } from "react";
import type { ExposedSecret } from "@/api";
import type { Path } from "../model/path";

export interface FormOps {
  set(path: Path, value: unknown, key?: string): void;
  remove(path: Path): void;
  append(path: Path, value: unknown): void;
  move(path: Path, delta: -1 | 1): void;
  rename(path: Path, newKey: string): void;
  /** Replaces a value from a YAML snippet. Returns an error text when the snippet does not parse. */
  setYaml(path: Path, snippet: string): string | undefined;
}

export interface FormCtxValue {
  kind?: string;
  /** the current document as plain values */
  js: unknown;
  ops: FormOps;
  /** problems by path text, from the schema and from the server */
  problems: ReadonlyMap<string, readonly string[]>;
  readOnly: boolean;
  /** names of existing objects of a kind, for pickers */
  refNames: (kind: string) => string[];
  /** the namespace of the object being edited, where its Secret references resolve */
  namespace?: string;
  /** Secrets marked for discovery in a namespace: names and key names only */
  secretShapes: (namespace: string) => ExposedSecret[];
  showInYaml: (path: Path) => void;
}

export const FormCtx = createContext<FormCtxValue | null>(null);

export function useForm(): FormCtxValue {
  const v = use(FormCtx);
  if (!v) throw new Error("form widgets need a FormCtx");
  return v;
}

export function getAt(js: unknown, path: Path): unknown {
  let cur: unknown = js;
  for (const seg of path) {
    if (cur === null || typeof cur !== "object") return undefined;
    cur = (cur as Record<string | number, unknown>)[seg];
  }
  return cur;
}

export const isPresent = (js: unknown, path: Path): boolean => getAt(js, path) !== undefined;

/** Required fields first, then choices like the provider, then everything else that is set. Stable inside each rank. */
export function byImportance<T extends { required: boolean; kind: string }>(fields: readonly T[]): T[] {
  const rank = (f: T) => (f.required ? 0 : f.kind === "enum" ? 1 : 2);
  return [...fields].sort((a, b) => rank(a) - rank(b));
}
