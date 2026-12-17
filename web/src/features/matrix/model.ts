import { isApiError } from "@/api";
import type { ChatResult, MatrixChat, MatrixRequest, RequestResult } from "@/api";

export interface ChatGroups {
  waiting: MatrixChat[];
  allowed: MatrixChat[];
  blocked: MatrixChat[];
}

const time = (c: MatrixChat): number => Date.parse(c.lastEventAt ?? "") || 0;

/** Chats that wait for you first (oldest first), then the allowed, then the blocked (newest first). */
export function groupChats(chats: readonly MatrixChat[]): ChatGroups {
  const waiting = chats.filter((c) => c.needsYou.length > 0).sort((a, b) => time(a) - time(b));
  const rest = chats.filter((c) => c.needsYou.length === 0).sort((a, b) => time(b) - time(a));
  return { waiting, allowed: rest.filter((c) => c.access.allowed), blocked: rest.filter((c) => !c.access.allowed) };
}

export const WAITING_STATES = ["PendingConfirmation", "Candidates"];

export function splitRequests(list: readonly MatrixRequest[]): { waiting: MatrixRequest[]; decided: MatrixRequest[] } {
  const waiting = list.filter((r) => WAITING_STATES.includes(r.state)).sort((a, b) => a.createdAt.localeCompare(b.createdAt));
  const decided = list.filter((r) => !WAITING_STATES.includes(r.state)).sort((a, b) => b.createdAt.localeCompare(a.createdAt));
  return { waiting, decided };
}

const NEEDS: Record<string, string> = {
  Invite: "invited you",
  MessageRequest: "sent a message request",
  WaitingPeople: "people wait for an answer",
};
export const needsWords = (needs: readonly string[]): string => needs.map((n) => NEEDS[n] ?? "waits for you").join(", ");

const ACTIONS: Record<string, string> = {
  Open: "to open a chat with",
  Invite: "to invite to a chat",
  Accept: "to accept the chat of",
};
export const actionWords = (action: string): string => ACTIONS[action] ?? "for something with";

/** What an answer of the connector means, in words. `rule` is the name of a rule object, not a stranger's text. */
export function chatResultWords(r: ChatResult): string {
  switch (r.result) {
    case "Allowed":
      return "Allowed. The agent answers in this chat.";
    case "AllowedAccepting":
      return "Allowed. The invite or message request is being accepted.";
    case "AllowedAgentNotReady":
      return "Allowed, but the agent is not ready. It answers when it is.";
    case "StillBlocked":
      return `The rule is stored, but a deny rule${r.chat.access.rule ? ` (${r.chat.access.rule})` : ""} still keeps this chat shut. Remove that rule to open it.`;
    case "Blocked":
      return "Blocked. Its messages are not answered.";
    default:
      return "Done.";
  }
}

export function requestResultWords(r: RequestResult): string {
  return r.result === "Approved" ? "Approved. The connector carries it out in the background." : r.result === "Rejected" ? "Rejected." : "Done.";
}

/** A failed action in words; a chat that changed meanwhile says so. */
export function failureWords(e: unknown): string {
  if (isApiError(e) && e.code === "conflict") return `${e.message} The list was read again; look and decide again.`;
  return e instanceof Error ? e.message : "The server did not answer.";
}

export const triggerWords = (t: string): string => (t === "Mention" ? "Only when mentioned" : "Every message");
