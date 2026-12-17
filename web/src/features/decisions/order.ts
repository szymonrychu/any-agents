import type { AttentionItem } from "@/api";

/** Holds an agent up or a login: first. Failures after them. Unknown kinds last. */
function rank(item: AttentionItem): number {
  switch (item.kind) {
    case "failed_run":
    case "failed_trigger":
    case "stop_not_confirmed":
    case "kagent_unavailable":
      return 1;
    case "unknown":
      return 2;
    default:
      return 0;
  }
}

/**
 * The one urgency order of decisions, used by the dashboard and by the review's "next" link:
 * push, tool, question and connector login first, then failed sessions and triggers, each group oldest first.
 */
export function orderDecisions(items: readonly AttentionItem[]): AttentionItem[] {
  return [...items].sort((a, b) => rank(a) - rank(b) || a.since.localeCompare(b.since));
}
