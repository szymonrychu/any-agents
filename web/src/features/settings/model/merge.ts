import { changedPaths, deepEqual } from "./changes";
import type { Change } from "./changes";
import { appendAt, removeAt, setAt, toJS } from "./doc";
import { isPrefix, pathText } from "./path";
import type { Path } from "./path";

export interface Conflict {
  path: Path;
  base: unknown;
  mine: unknown;
  theirs: unknown;
}

export type Choice = "mine" | "theirs";

export interface MergeResult {
  /** fields only I changed, or that both sides changed to the same value */
  clean: Change[];
  /** fields both sides changed differently */
  conflicts: Conflict[];
  /** changes of the other side that come along because they touch nothing of mine */
  theirsChanges: Change[];
  /** Their text with my changes on top. A conflict takes mine unless the choice says theirs. */
  apply(choices?: Record<string, Choice>): string;
}

function get(js: unknown, path: Path): unknown {
  let cur: unknown = js;
  for (const seg of path) {
    if (cur === null || typeof cur !== "object") return undefined;
    cur = (cur as Record<string | number, unknown>)[seg];
  }
  return cur;
}

function applyChange(text: string, js: unknown, c: Change): string {
  if (c.kind === "removed") return removeAt(text, c.path);
  const last = c.path[c.path.length - 1];
  if (typeof last === "number") {
    const parent = get(js, c.path.slice(0, -1));
    if (!Array.isArray(parent) || last >= parent.length) return appendAt(text, c.path.slice(0, -1), c.after);
  }
  return setAt(text, c.path, c.after);
}

/**
 * Three way merge by path. `base` is the text I opened, `mine` is my edit of it, `theirs` is what is stored now.
 * Fields are compared as values, so comments and layout never conflict.
 */
export function threeWay(base: string, mine: string, theirs: string): MergeResult {
  const baseJs = toJS(base);
  const mineJs = toJS(mine);
  const theirsJs = toJS(theirs);
  const mineChanges = changedPaths(baseJs, mineJs);
  const theirsChanges = changedPaths(baseJs, theirsJs);
  const clean: Change[] = [];
  const conflicts: Conflict[] = [];
  for (const m of mineChanges) {
    const overlap = theirsChanges.some((t) => isPrefix(t.path, m.path) || isPrefix(m.path, t.path));
    if (!overlap) {
      clean.push(m);
      continue;
    }
    const theirValue = get(theirsJs, m.path);
    if (deepEqual(theirValue, m.after)) continue;
    conflicts.push({ path: m.path, base: m.before, mine: m.after, theirs: theirValue });
  }
  const conflictKeys = new Set(conflicts.map((c) => pathText(c.path)));
  return {
    clean,
    conflicts,
    theirsChanges: theirsChanges.filter((t) => !mineChanges.some((m) => isPrefix(t.path, m.path) || isPrefix(m.path, t.path))),
    apply(choices = {}) {
      let text = theirs;
      const wanted = mineChanges.filter((m) => {
        const k = pathText(m.path);
        if (!conflictKeys.has(k)) return clean.includes(m);
        return choices[k] !== "theirs";
      });
      // removals from the end of a list first, so earlier indexes stay valid
      const ordered = [...wanted].sort((a, b) => {
        const ar = a.kind === "removed" ? 0 : 1;
        const br = b.kind === "removed" ? 0 : 1;
        if (ar !== br) return ar - br;
        const al = a.path[a.path.length - 1];
        const bl = b.path[b.path.length - 1];
        return typeof al === "number" && typeof bl === "number" ? bl - al : 0;
      });
      for (const c of ordered) text = applyChange(text, toJS(text), c);
      return text;
    },
  };
}
