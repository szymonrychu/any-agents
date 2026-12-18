import type { ForgeApproval } from "@/api";
import { ago, plural } from "@/features/review/model";

/** Whether the agent's repeated call may pass is the agent's business: this page only says what the approval allows. */
export const FORGE_LINE_COMMENTS = true;

const isMerge = (a: Pick<ForgeApproval, "action">) => a.action === "merge";

/** "helper wants to merge #12 in example-org/app" */
export function forgeHeadline(a: ForgeApproval): string {
  const num = a.number ? ` #${a.number}` : "";
  return isMerge(a) ? `${a.agent} wants to merge${num} in ${a.repository}` : `${a.agent} wants to open a pull request in ${a.repository}`;
}

/** "feature into main", for an open call; for a merge the branch it goes into. */
export function forgeBranches(a: ForgeApproval): string | null {
  if (isMerge(a)) return a.base ? `Goes into ${a.base}` : null;
  if (a.head && a.base) return `${a.head} into ${a.base}`;
  return a.head ? a.head : a.base ? `into ${a.base}` : null;
}

export const approveLabel = (a: Pick<ForgeApproval, "action">): string => (isMerge(a) ? "Approve merge" : "Approve opening");

export function rejectLabel(comments: number, busy: boolean): string {
  if (busy) return "Rejecting";
  return comments > 0 ? `Reject (${plural(comments, "comment")})` : "Reject";
}

/** What approving lets happen, said before the buttons. */
export function forgeTarget(a: ForgeApproval, withLines = true): string {
  const what = isMerge(a) ? `merge${a.number ? ` #${a.number}` : ""} in ${a.repository}` : `open a pull request in ${a.repository}`;
  return `Lets ${a.agent} ${what} once.${FORGE_LINE_COMMENTS && withLines ? " Comments on lines go to the agent with Reject." : ""}`;
}

export function checksWords(checks: string): string {
  switch (checks) {
    case "passed":
      return "Checks passed";
    case "failed":
      return "Checks failed";
    case "running":
      return "Checks are still running";
    case "unknown":
      return "Checks are not known";
    default:
      return `Checks: ${checks}`;
  }
}

/** "3 h left", "12 min left", or null when it is far away or past. */
export function timeLeft(iso: string | null, now: number): string | null {
  if (!iso) return null;
  const ms = Date.parse(iso) - now;
  if (!Number.isFinite(ms) || ms <= 0) return null;
  const h = Math.round(ms / 3600_000);
  if (h >= 1) return `${h} h left`;
  return `${Math.max(1, Math.round(ms / 60_000))} min left`;
}

const clock = (iso: string): string => new Date(iso).toLocaleString([], { dateStyle: "short", timeStyle: "short" });

/** Why approving is off, or null. A merge without its changes is never approvable here, whatever the flag says. */
export function forgeOffReason(a: ForgeApproval, headOfChange: string | null): string | null {
  if (a.state !== "pending") return null;
  if (isMerge(a) && !a.changeId) return "The changes of this merge are not shown, so it cannot be approved here.";
  if (a.changeId && headOfChange !== null && a.headSha !== null && headOfChange !== a.headSha) return "The head of the pull request changed after this was prepared, so it cannot be approved. Reject it.";
  if (a.changeId && a.headSha === null) return "The head of the pull request is not known, so this cannot be approved.";
  if (!a.approvable) return "Approving is off. The note above says why.";
  return null;
}

/** The state of the approval in plain words, with no buttons behind it. Null while it waits. */
export function forgeStateSentence(a: ForgeApproval, now: number, me?: string): string | null {
  const who = a.decidedBy ? (a.decidedBy.kind === "person" ? (!me || a.decidedBy.name === me ? "you" : a.decidedBy.name) : a.decidedBy.name) : null;
  switch (a.state) {
    case "pending":
      return null;
    case "approved":
      if (a.usedAt) return `The agent used this approval ${ago(a.usedAt, now)}.`;
      return a.expiresAt ? `Approved${who ? ` by ${who}` : ""}. The agent can do it once, until ${clock(a.expiresAt)}.` : `Approved${who ? ` by ${who}` : ""}. The agent can do it once.`;
    case "rejected":
      return `Rejected${who ? ` by ${who}` : ""}${a.decidedAt ? `, ${ago(a.decidedAt, now)}` : ""}. The agent was told no.`;
    case "expired":
      return "This approval ran out. The agent has to ask again.";
    case "superseded":
      return "This approval was replaced by a newer one.";
    default:
      return `This approval is ${a.state}.`;
  }
}

/** Only https links are shown; the host is the text so the person sees where it goes. */
export function safeLink(link: string | null): { href: string; host: string } | null {
  if (!link) return null;
  try {
    const u = new URL(link);
    return u.protocol === "https:" ? { href: u.href, host: u.host } : null;
  } catch {
    return null;
  }
}
