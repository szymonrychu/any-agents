import type { AttentionItem, ChangeSet, ChangedFile, NewReviewComment, Review, ReviewComment } from "@/api";
import { orderDecisions } from "@/features/decisions/order";
import { foldReason } from "./diff/fold";
import type { DiffComment, DiffFile, LineRef } from "./diff";

/** What the person is looking at. Approval carries this head commit and version, never a newer one. */
export interface Shown {
  headSha: string;
  version: number;
}

export const shownOf = (cs: ChangeSet): Shown => ({ headSha: cs.headSha, version: cs.version });

/** Commits the agent added since `shown` was put on screen. Zero when the head is the same. */
export function newCommits(shown: ChangeSet, live: ChangeSet): number {
  if (live.headSha === shown.headSha) return 0;
  const known = new Set(shown.commits.map((c) => c.sha));
  const added = live.commits.filter((c) => !known.has(c.sha)).length;
  return Math.max(1, added);
}

export function viewedPaths(review: Review | undefined, headSha: string): Set<string> {
  return new Set((review?.viewed ?? []).filter((v) => v.headSha === headSha).map((v) => v.path));
}

export function toDiffFile(f: ChangedFile, rev: string): DiffFile {
  return { path: f.path, oldPath: f.oldPath, status: f.status, additions: f.additions, deletions: f.deletions, binary: f.binary, generated: f.generated, tooLarge: f.tooLarge, rev };
}

export function toDiffComment(c: ReviewComment): DiffComment {
  return { id: c.id, path: c.path, side: c.side, line: c.line, startLine: c.startLine, body: c.body, outdated: c.outdated, author: "You" };
}

export function toNewComment(c: ReviewComment): NewReviewComment {
  return { path: c.path, side: c.side, line: c.line, ...(c.startLine ? { startLine: c.startLine } : {}), body: c.body, headSha: c.headSha };
}

/** A file's folded state: the person's own choice wins, then viewed, then the reason it is not worth reading. */
export function isFolded(file: ChangedFile, viewed: ReadonlySet<string>, override: Readonly<Record<string, boolean>>): boolean {
  return override[file.path] ?? (viewed.has(file.path) || foldReason(file) !== null);
}

export function progressText(viewed: number, total: number): string {
  return `${viewed} of ${total} viewed`;
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** "Pushes 2 commits to example-org/deploy, branch rotate-registry" */
export function targetWords(cs: ChangeSet): string {
  return `Pushes ${plural(cs.commits.length, "commit")} to ${cs.repository}, branch ${cs.branch}`;
}

export function sendBackLabel(comments: number, busy: boolean): string {
  if (busy) return "Sending back";
  return comments > 0 ? `Send back (${plural(comments, "comment")})` : "Send back";
}

/** Next file after `path` that is not viewed, else the next file at all, else null. */
export function nextAfter(files: readonly { path: string }[], path: string): string | null {
  const i = files.findIndex((f) => f.path === path);
  return i >= 0 && i + 1 < files.length ? files[i + 1]!.path : null;
}

export function ago(iso: string, nowMs: number): string {
  const s = Math.max(0, Math.round((nowMs - Date.parse(iso)) / 1000));
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${plural(m, "minute")} ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${plural(h, "hour")} ago`;
  return `${plural(Math.round(h / 24), "day")} ago`;
}

/** "Approved and pushed by helper session over MCP, 2 minutes ago" */
export function decidedSentence(cs: ChangeSet, nowMs: number): string {
  const what = cs.status === "pushed" ? "Approved and pushed" : cs.status === "sent_back" ? "Sent back" : "Decided";
  const by = cs.decidedBy;
  if (!by) return `${what} elsewhere.`;
  const who = by.kind === "person" ? "you, on another device" : by.kind === "mcp" ? `${by.name} over MCP` : by.name;
  return `${what} by ${who}, ${ago(by.at, nowMs)}.`;
}

export interface NextDecision {
  label: string;
  to: string;
  params?: Record<string, string>;
}

/** The first open decision that is not this session's, in the dashboard order. */
export function nextDecision(items: readonly AttentionItem[], sessionId: string): NextDecision | null {
  const it = orderDecisions(items).find((a) => a.sessionId !== sessionId && a.kind !== "unknown");
  if (!it || !it.sessionId) return null;
  const params = { sessionId: it.sessionId };
  switch (it.kind) {
    case "approve_push":
      return { label: `Next: review ${it.agent}`, to: "/agents/$sessionId/review", params };
    case "answer_question":
      return { label: `Next: answer ${it.agent}`, to: "/agents/$sessionId", params };
    case "approve_tool":
      return { label: `Next: approve for ${it.agent}`, to: "/agents/$sessionId", params };
    default:
      return { label: `Next: look at ${it.agent}`, to: "/agents/$sessionId", params };
  }
}

/** Range of lines for a second tap while a comment is open: same file and side makes a range. */
export function extendTarget(current: LineRef, tapped: LineRef): LineRef {
  if (current.path !== tapped.path || current.side !== tapped.side) return tapped;
  const from = current.startLine ?? current.line;
  const lo = Math.min(from, tapped.line);
  const hi = Math.max(current.line, tapped.line, from);
  // A third tap inside the range moves the end back to that line.
  if (tapped.line >= lo && tapped.line <= hi && current.startLine !== undefined && tapped.line < current.line) {
    return { ...current, startLine: lo, line: tapped.line };
  }
  return lo === hi ? { path: tapped.path, side: tapped.side, line: hi } : { path: tapped.path, side: tapped.side, startLine: lo, line: hi };
}

export function sameTarget(a: LineRef | null, b: LineRef | null): boolean {
  return !!a && !!b && a.path === b.path && a.side === b.side && a.line === b.line && a.startLine === b.startLine;
}

export function targetTitle(t: LineRef): string {
  const side = t.side === "old" ? "removed " : "";
  return t.startLine && t.startLine !== t.line ? `${side}lines ${t.startLine} to ${t.line}` : `${side}line ${t.line}`;
}
