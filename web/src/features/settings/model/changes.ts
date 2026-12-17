import { isPrefix, isServerField, pathText } from "./path";
import type { Path } from "./path";
import { toJS } from "./doc";

export interface Change {
  path: Path;
  kind: "added" | "removed" | "changed";
  before: unknown;
  after: unknown;
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

export function deepEqual(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (Array.isArray(a) && Array.isArray(b)) return a.length === b.length && a.every((v, i) => deepEqual(v, b[i]));
  if (isObj(a) && isObj(b)) {
    const ka = Object.keys(a);
    return ka.length === Object.keys(b).length && ka.every((k) => k in b && deepEqual(a[k], b[k]));
  }
  return false;
}

/** The fields that differ between two values: whole new or removed branches count once. */
export function changedPaths(before: unknown, after: unknown, path: Path = []): Change[] {
  if (deepEqual(before, after)) return [];
  if (isObj(before) && isObj(after)) {
    const out: Change[] = [];
    for (const k of new Set([...Object.keys(before), ...Object.keys(after)])) {
      const p = [...path, k];
      if (!(k in before)) out.push({ path: p, kind: "added", before: undefined, after: after[k] });
      else if (!(k in after)) out.push({ path: p, kind: "removed", before: before[k], after: undefined });
      else out.push(...changedPaths(before[k], after[k], p));
    }
    return out;
  }
  if (Array.isArray(before) && Array.isArray(after)) {
    const out: Change[] = [];
    const n = Math.max(before.length, after.length);
    for (let i = 0; i < n; i++) {
      const p = [...path, i];
      if (i >= before.length) out.push({ path: p, kind: "added", before: undefined, after: after[i] });
      else if (i >= after.length) out.push({ path: p, kind: "removed", before: before[i], after: undefined });
      else out.push(...changedPaths(before[i], after[i], p));
    }
    return out;
  }
  return [{ path, kind: "changed", before, after }];
}

/** Changes between two YAML texts. Empty when only comments or layout differ. */
export function changesBetween(baseText: string, text: string): Change[] {
  return changedPaths(toJS(baseText), toJS(text)).filter((c) => !isServerField(c.path));
}

/** "2 changes". Comment-only edits still count as one so the bar does not hide a real difference. */
export function changeCount(baseText: string, text: string): number {
  if (baseText === text) return 0;
  return Math.max(1, changesBetween(baseText, text).length);
}

export const changeLabel = (n: number): string => `${n} ${n === 1 ? "change" : "changes"}`;

export function touches(changes: Change[], path: Path): boolean {
  return changes.some((c) => isPrefix(path, c.path) || isPrefix(c.path, path));
}

export const describeChange = (c: Change): string => pathText(c.path);

/** Fields of the sent spec that the saved object no longer has: the server did not know them and removed them. */
export function droppedFields(sentText: string, savedText: string): string[] {
  const spec = (t: string) => (toJS(t) as { spec?: unknown } | null)?.spec;
  return changedPaths(spec(sentText), spec(savedText), ["spec"])
    .filter((c) => c.kind === "removed")
    .map((c) => pathText(c.path));
}
