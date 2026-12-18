import type { AttentionItem, ChangeSet, ChangedFile, NewReviewComment, Review, ReviewComment } from "@/api";
import { isRealTime } from "@/api";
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
  return { path: f.path, oldPath: f.oldPath, status: f.status, additions: f.additions, deletions: f.deletions, binary: f.binary, generated: f.generated, tooLarge: f.tooLarge, lfs: f.lfs, rev };
}

export function toDiffComment(c: ReviewComment): DiffComment {
  return { id: c.id, path: c.path, side: c.side, line: c.line, body: c.body, outdated: c.outdated, author: c.author };
}

export function toNewComment(c: ReviewComment): NewReviewComment {
  return { path: c.path, side: c.side, line: c.line, body: c.body, headSha: c.headSha };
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
  if (!isRealTime(iso)) return "";
  const s = Math.max(0, Math.round((nowMs - Date.parse(iso)) / 1000));
  if (s < 45) return "just now";
  const m = Math.round(s / 60);
  if (m < 60) return `${plural(m, "minute")} ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${plural(h, "hour")} ago`;
  return `${plural(Math.round(h / 24), "day")} ago`;
}

const DECIDED: Record<string, string> = {
  approved: "Approved",
  pushing: "Approved, pushing now",
  pushed: "Approved and pushed",
  rejected: "Sent back",
  superseded: "Replaced by a newer change",
  stale: "Out of date, the target branch moved on",
  failed: "Approved, but the push failed",
};

/** "Approved and pushed by helper session over MCP, 2 minutes ago" */
export function decidedSentence(cs: ChangeSet, nowMs: number, me?: string): string {
  const what = DECIDED[cs.state] ?? "Decided";
  const by = cs.decidedBy;
  if (!by) return `${what} elsewhere.`;
  const who = by.kind === "person" ? (!me || by.name === me ? "you" : by.name) : by.kind === "mcp" ? `${by.name} over MCP` : by.name;
  return [`${what} by ${who}`, ago(by.at, nowMs)].filter(Boolean).join(", ") + ".";
}

export interface NextDecision {
  label: string;
  to: string;
  params?: Record<string, string>;
}

/** The first open decision that is not this session's, in the dashboard order. */
export function nextDecision(items: readonly AttentionItem[], sessionId: string): NextDecision | null {
  const it = orderDecisions(items).find((a) => a.sessionId !== sessionId && a.kind !== "unknown");
  if (it?.kind === "approve_forge") return { label: `Next: approve for ${it.agent}`, to: "/approvals/$id", params: { id: it.approvalId } };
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

export function sameTarget(a: LineRef | null, b: LineRef | null): boolean {
  return !!a && !!b && a.path === b.path && a.side === b.side && a.line === b.line;
}

export function targetTitle(t: LineRef): string {
  const side = t.side === "old" ? "removed " : "";
  return `${side}line ${t.line}`;
}

/** Plain words for one place that is hidden from the diff. */
const SECRET_KIND: Record<string, string> = {
  github: "looks like a GitHub token",
  gitlab: "looks like a GitLab token",
  aws: "looks like an AWS key",
  anthropic: "looks like an Anthropic key",
  openai: "looks like an OpenAI key",
  slack: "looks like a Slack token",
  jwt: "looks like a login token (JWT)",
  authorization: "looks like a login header",
  "private-key": "looks like a private key",
};

export function hiddenPlaceText(p: { kind: string; path: string | null; line: number | null; size: number | null; characters?: number }): string {
  const where = p.path ? `${p.path}${p.line ? `, line ${p.line}` : ""}` : "a commit message";
  if (p.kind === "binary") return `${where}: a binary file${p.size ? `, ${p.size} bytes` : ""}`;
  if (p.kind === "not_scanned") return `${where}: not checked`;
  const what = SECRET_KIND[p.kind];
  const chars = p.characters ? `, ${p.characters} characters hidden` : "";
  return `${where}: ${what ?? "text that is not shown"}${what ? chars : ""}`;
}

const WARNING_WORDS: Record<string, string> = {
  force_push: "force pushes",
  ci: "changes to CI",
  bidi: "hidden direction marks",
  invisible: "invisible characters",
  secret: "secrets",
  only_in_commit: "texts only in a commit",
  submodule: "submodules",
  symlink: "symlinks",
  executable: "executable files",
  too_large: "files too large to check",
  not_scanned: "files not checked",
};

/** A kind of warning as a plain noun phrase, "other warnings" when the code is not known. */
export function warningWords(code: string): string {
  return WARNING_WORDS[code] ?? "other warnings";
}

export function acknowledgeLabel(count: number): string {
  return `I know ${plural(count, "part")} ${count === 1 ? "is" : "are"} hidden`;
}

/** A force push needs its own tick when it removes commits, or when the server did not say what it removes. */
export function needsLostTick(cs: ChangeSet): boolean {
  return cs.force && (cs.lost === null || cs.lost.count > 0);
}

export function lostLabel(cs: ChangeSet): string {
  return cs.lost ? `I know ${plural(cs.lost.count, "commit")} will be removed` : "I know commits will be removed";
}

/** What a force push does to the branch, in one sentence. */
export function lostHeadline(cs: ChangeSet): string {
  if (!cs.lost) return "This push overwrites the branch. Which commits it removes is not known.";
  if (cs.lost.count === 0) return "This push overwrites the branch, and no commit is lost.";
  return `This push overwrites the branch and removes ${plural(cs.lost.count, "commit")}.`;
}

export function foreignSentence(foreign: number): string {
  return `${foreign} of them ${foreign === 1 ? "is" : "are"} not from this agent.`;
}

/** Commits of somebody else first, the order of the server inside each group. */
export function lostOrdered<T extends { foreign: boolean }>(commits: T[]): T[] {
  return [...commits.filter((c) => c.foreign), ...commits.filter((c) => !c.foreign)];
}

/** A viewed file stays viewed on a new head only when both patches were read and are the same text. */
export function sameRead(before: string | null | undefined, after: string | null | undefined): boolean {
  return typeof before === "string" && typeof after === "string" && before === after;
}
