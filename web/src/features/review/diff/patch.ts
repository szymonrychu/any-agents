import { computeNewLineNumber, computeOldLineNumber, getChangeKey, isDelete, isInsert, isNormal, parseDiff } from "react-diff-view";
import type { ChangeData, HunkData } from "react-diff-view";
import type { DiffSide, LineRef } from "./types";

export type { ChangeData, HunkData };

/** Parses the unified diff of one file. A text with no hunks gives an empty list. */
export function parsePatch(text: string | null | undefined): HunkData[] {
  if (!text || text.trim() === "") return [];
  try {
    const files = parseDiff(text, { nearbySequences: "zip" });
    return files.flatMap((f) => f.hunks);
  } catch {
    return [];
  }
}

/** The line number of a change on one side, or null when the change is not on that side. */
export function lineOn(change: ChangeData, side: DiffSide): number | null {
  if (side === "old") return isInsert(change) ? null : computeOldLineNumber(change);
  return isDelete(change) ? null : computeNewLineNumber(change);
}

/** The side a change belongs to when there is one line number: removed lines are old, everything else new. */
export function sideOf(change: ChangeData): DiffSide {
  return isDelete(change) ? "old" : "new";
}

export function lineNumberOf(change: ChangeData): number {
  return isDelete(change) ? computeOldLineNumber(change) : computeNewLineNumber(change);
}

export function kindWord(change: ChangeData): "added" | "removed" | "unchanged" {
  return isInsert(change) ? "added" : isDelete(change) ? "removed" : "unchanged";
}

export function findChange(hunks: HunkData[], side: DiffSide, line: number): ChangeData | null {
  for (const h of hunks) {
    for (const c of h.changes) if (lineOn(c, side) === line) return c;
  }
  return null;
}

export function changeKeyOf(hunks: HunkData[], side: DiffSide, line: number): string | null {
  const c = findChange(hunks, side, line);
  return c ? getChangeKey(c) : null;
}

/** True when the line is in the visible hunks. */
export function hasLine(hunks: HunkData[], side: DiffSide, line: number): boolean {
  return findChange(hunks, side, line) !== null;
}

export function refKey(r: Pick<LineRef, "path" | "side" | "line">): string {
  return `${r.path}|${r.side}|${r.line}`;
}

/** Whether `change` lies inside the range of `ref` on its side. */
export function inRange(change: ChangeData, ref: LineRef): boolean {
  const n = lineOn(change, ref.side);
  if (n === null) return false;
  const from = ref.startLine ?? ref.line;
  return n >= Math.min(from, ref.line) && n <= Math.max(from, ref.line);
}

const squash = (s: string) => s.replace(/\s+/g, "");

/**
 * Turns removed and added lines that differ only in white space into unchanged lines. Within one block of
 * changes the removed and added lines are matched by their text without white space (longest common
 * subsequence), so line numbers and order stay right. Hunks left with no change are dropped.
 */
export function ignoreWhitespaceChanges(hunks: HunkData[]): HunkData[] {
  const out: HunkData[] = [];
  for (const hunk of hunks) {
    const changes: ChangeData[] = [];
    let i = 0;
    while (i < hunk.changes.length) {
      const c = hunk.changes[i]!;
      if (isNormal(c)) {
        changes.push(c);
        i++;
        continue;
      }
      const dels: ChangeData[] = [];
      const ins: ChangeData[] = [];
      while (i < hunk.changes.length && !isNormal(hunk.changes[i]!)) {
        const x = hunk.changes[i]!;
        if (isDelete(x)) dels.push(x);
        else ins.push(x);
        i++;
      }
      changes.push(...mergeBlock(dels, ins));
    }
    if (changes.some((c) => !isNormal(c))) out.push({ ...hunk, changes });
  }
  return out;
}

const MAX_BLOCK = 1500;

function mergeBlock(dels: ChangeData[], ins: ChangeData[]): ChangeData[] {
  if (dels.length === 0 || ins.length === 0 || dels.length > MAX_BLOCK || ins.length > MAX_BLOCK) return [...dels, ...ins];
  const a = dels.map((d) => squash(d.content));
  const b = ins.map((d) => squash(d.content));
  const n = a.length;
  const m = b.length;
  const dp: Uint32Array[] = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let x = n - 1; x >= 0; x--) {
    for (let y = m - 1; y >= 0; y--) {
      dp[x]![y] = a[x] === b[y] ? dp[x + 1]![y + 1]! + 1 : Math.max(dp[x + 1]![y]!, dp[x]![y + 1]!);
    }
  }
  const out: ChangeData[] = [];
  let x = 0;
  let y = 0;
  const pendingDel: ChangeData[] = [];
  const pendingIns: ChangeData[] = [];
  const flush = () => {
    out.push(...pendingDel, ...pendingIns);
    pendingDel.length = 0;
    pendingIns.length = 0;
  };
  while (x < n && y < m) {
    if (a[x] === b[y]) {
      flush();
      const d = dels[x] as ChangeData & { lineNumber: number };
      const i2 = ins[y] as ChangeData & { lineNumber: number };
      out.push({ type: "normal", isNormal: true, oldLineNumber: d.lineNumber, newLineNumber: i2.lineNumber, content: i2.content } as ChangeData);
      x++;
      y++;
    } else if (dp[x + 1]![y]! >= dp[x]![y + 1]!) {
      pendingDel.push(dels[x++]!);
    } else {
      pendingIns.push(ins[y++]!);
    }
  }
  while (x < n) pendingDel.push(dels[x++]!);
  while (y < m) pendingIns.push(ins[y++]!);
  flush();
  return out;
}

/** Number of lines the hunks show on the changed side, for deciding whether highlighting is affordable. */
export function changedLineCount(hunks: HunkData[]): number {
  let n = 0;
  for (const h of hunks) for (const c of h.changes) if (!isNormal(c)) n++;
  return n;
}
