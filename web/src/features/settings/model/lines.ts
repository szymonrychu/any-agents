export interface DiffLine {
  type: "same" | "add" | "del";
  text: string;
  /** 1-based line number in the old text, for same and del lines */
  oldNo?: number;
  /** 1-based line number in the new text, for same and add lines */
  newNo?: number;
}

const split = (t: string): string[] => (t === "" ? [] : t.replace(/\n$/, "").split("\n"));

/** Line diff by longest common subsequence, after trimming the common head and tail. */
export function lineDiff(before: string, after: string): DiffLine[] {
  const a = split(before);
  const b = split(after);
  let head = 0;
  while (head < a.length && head < b.length && a[head] === b[head]) head++;
  let tail = 0;
  while (tail < a.length - head && tail < b.length - head && a[a.length - 1 - tail] === b[b.length - 1 - tail]) tail++;
  const am = a.slice(head, a.length - tail);
  const bm = b.slice(head, b.length - tail);
  const out: DiffLine[] = [];
  for (let i = 0; i < head; i++) out.push({ type: "same", text: a[i] ?? "", oldNo: i + 1, newNo: i + 1 });
  const n = am.length;
  const m = bm.length;
  const dp: Uint32Array[] = Array.from({ length: n + 1 }, () => new Uint32Array(m + 1));
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      dp[i]![j] = am[i] === bm[j] ? dp[i + 1]![j + 1]! + 1 : Math.max(dp[i + 1]![j]!, dp[i]![j + 1]!);
    }
  }
  let i = 0;
  let j = 0;
  while (i < n || j < m) {
    if (i < n && j < m && am[i] === bm[j]) {
      out.push({ type: "same", text: am[i]!, oldNo: head + i + 1, newNo: head + j + 1 });
      i++;
      j++;
    } else if (i < n && (j === m || dp[i + 1]![j]! >= dp[i]![j + 1]!)) {
      out.push({ type: "del", text: am[i]!, oldNo: head + i + 1 });
      i++;
    } else {
      out.push({ type: "add", text: bm[j]!, newNo: head + j + 1 });
      j++;
    }
  }
  for (let k = 0; k < tail; k++) {
    const oi = a.length - tail + k;
    const ni = b.length - tail + k;
    out.push({ type: "same", text: a[oi] ?? "", oldNo: oi + 1, newNo: ni + 1 });
  }
  return out;
}

export function changedLineCount(before: string, after: string): { added: number; removed: number } {
  let added = 0;
  let removed = 0;
  for (const l of lineDiff(before, after)) {
    if (l.type === "add") added++;
    else if (l.type === "del") removed++;
  }
  return { added, removed };
}

export interface Hunk {
  lines: DiffLine[];
}

/** Groups a diff into hunks with `context` unchanged lines around each change. */
export function hunks(diff: DiffLine[], context = 3): Hunk[] {
  const keep = new Array<boolean>(diff.length).fill(false);
  diff.forEach((l, i) => {
    if (l.type === "same") return;
    for (let k = Math.max(0, i - context); k <= Math.min(diff.length - 1, i + context); k++) keep[k] = true;
  });
  const out: Hunk[] = [];
  let cur: DiffLine[] | null = null;
  diff.forEach((l, i) => {
    if (keep[i]) {
      if (!cur) {
        cur = [];
        out.push({ lines: cur });
      }
      cur.push(l);
    } else cur = null;
  });
  return out;
}

export interface UnifiedDiff {
  diff: string;
  additions: number;
  deletions: number;
}

/** Unified diff text of one file, the format <DiffView> reads. Empty when nothing differs. */
export function unifiedDiff(path: string, before: string, after: string, context = 3): UnifiedDiff {
  const all = lineDiff(before, after);
  const additions = all.filter((l) => l.type === "add").length;
  const deletions = all.filter((l) => l.type === "del").length;
  if (additions + deletions === 0) return { diff: "", additions, deletions };
  const out = [`--- a/${path}`, `+++ b/${path}`];
  for (const h of hunks(all, context)) {
    const olds = h.lines.filter((l) => l.type !== "add");
    const news = h.lines.filter((l) => l.type !== "del");
    const oldStart = olds[0]?.oldNo ?? (h.lines.find((l) => l.oldNo)?.oldNo ?? 1) - 1;
    const newStart = news[0]?.newNo ?? 0;
    out.push(`@@ -${olds.length ? oldStart : Math.max(0, oldStart)},${olds.length} +${news.length ? newStart : 0},${news.length} @@`);
    for (const l of h.lines) out.push((l.type === "add" ? "+" : l.type === "del" ? "-" : " ") + l.text);
  }
  return { diff: out.join("\n") + "\n", additions, deletions };
}
