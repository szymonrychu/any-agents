export type ListState = "loading" | "error" | "empty" | "items";

interface QueryLike {
  isSuccess: boolean;
  isError: boolean;
  data: readonly unknown[] | undefined;
  fetchStatus: "fetching" | "paused" | "idle";
}

/** Empty only after a successful answer with no items. A query that has no answer and is not asking (cancelled) is a failure, never an empty list. */
export function listState(q: QueryLike): ListState {
  if (q.isSuccess) return q.data && q.data.length > 0 ? "items" : "empty";
  if (q.isError || q.fetchStatus === "idle") return "error";
  return "loading";
}
